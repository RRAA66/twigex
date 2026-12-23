// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

// calcFirstScene makes every calculated column of the tax scene before a
// row exists, then adds the rows and links them as the grid does: one line
// from its own side, one from the order's.
type calcFirstScene struct {
	*taxScene
	cost string
}

func newCalcFirstScene(t *testing.T) *calcFirstScene {
	t.Helper()

	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Store.Workspace.SetDocumentRules(documentRules{a})

	s := &realtimeScene{t: t, a: a, db: database}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	s.orders = s.table("Orders")
	s.lines = s.table("Lines")
	s.products = s.table("Products")
	s.listPrice = s.field(s.products, "decimal", "", "Price", nil)
	cost := s.field(s.products, "decimal", "", "Cost", nil)

	l := &lookupScene{realtimeScene: s}
	s.order = s.field(s.lines, "link", s.orders, "Order", nil)
	s.qty = s.field(s.lines, "number", "", "Qty", nil)
	l.productLink = s.field(s.lines, "link", s.products, "Product", nil)
	l.unit = s.field(s.lines, "calculations", "", "Unit price", lookupOf(s.products, l.productLink, s.listPrice))
	s.amount = s.field(s.lines, "calculations", "", "Amount", &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "] * [" + l.unit + "]"})
	l.total = s.field(s.orders, "calculations", "", "Total", rollupOver(s.lines, s.order, s.amount, "SUM"))

	c := &calcFirstScene{taxScene: &taxScene{lookupScene: l}, cost: cost}
	c.tax = s.field(s.orders, "calculations", "", "Total with tax", &model.FormulaSpec{Type: "expression", Source: "ROUND([" + l.total + "] * 1.21, 2)"})

	l.widget = s.task(s.products, "Widget")
	s.set(s.boss, s.products, l.widget, s.listPrice, "4.25")
	s.set(s.boss, s.products, l.widget, cost, "2")
	l.gizmo = s.task(s.products, "Gizmo")
	s.set(s.boss, s.products, l.gizmo, s.listPrice, "10.50")
	s.set(s.boss, s.products, l.gizmo, cost, "6")

	s.orderIDs = []string{s.task(s.orders, "ORD-1")}
	back := c.backLink()

	first := s.task(s.lines, "Line 1")
	s.set(s.boss, s.lines, first, s.qty, "3")
	s.link(s.boss, first, s.orderIDs[0])
	l.pick(first, []string{l.widget}, nil)

	second := s.task(s.lines, "Line 2")
	s.set(s.boss, s.lines, second, s.qty, "12")
	l.pick(second, []string{l.gizmo}, nil)
	if _, appErr := a.ChangeTaskLinks(context.Background(), s.ws, s.orders, s.orderIDs[0], back, []string{second}, nil, s.boss, false); appErr != nil {
		t.Fatalf("link Line 2 from the order: %v", appErr)
	}

	s.lineIDs = []string{first, second}

	return c
}

// backLink is the order's own column that lists its lines.
func (c *calcFirstScene) backLink() string {
	c.t.Helper()

	table, appErr := c.a.GetFilteredTableData(context.Background(), c.ws, c.orders, "", model.FilterPayload{Limit: 1}, c.boss, false)
	if appErr != nil {
		c.t.Fatalf("order headers: %v", appErr)
	}

	for _, h := range table.Headers {
		if h.HeaderUsage == "link" && h.DisplayName == "Lines" {
			return h.Name
		}
	}

	c.t.Fatal("the orders have no link to their lines")

	return ""
}

// storedLines is each line's stored unit price and amount.
func (c *calcFirstScene) storedLines() []string {
	c.t.Helper()

	var table string
	if err := c.db.QueryRow("SELECT name FROM workspace_tables WHERE id = ?", c.lines).Scan(&table); err != nil {
		c.t.Fatal(err)
	}

	var got []string
	for _, id := range c.lineIDs {
		var unit, amount *string
		if err := c.db.QueryRow("SELECT `"+c.unit+"`, `"+c.amount+"` FROM `"+table+"` WHERE id = ?", id).Scan(&unit, &amount); err != nil {
			c.t.Fatal(err)
		}

		for _, v := range []*string{unit, amount} {
			if v == nil {
				got = append(got, "NULL")
			} else {
				got = append(got, *v)
			}
		}
	}

	return got
}

func TestCalculationsMadeBeforeTheRowsAreStoredForRowsLinkedFromEitherSide(t *testing.T) {
	c := newCalcFirstScene(t)

	if got := c.storedLines(); !slices.Equal(got, []string{"4.25", "12.75", "10.50", "126"}) {
		t.Errorf("stored unit prices and amounts %v, want 4.25 x 3 and 10.50 x 12", got)
	}

	if got := c.storedTax(); !slices.Equal(got, []string{"167.89"}) {
		t.Errorf("stored total with tax %v, want 138.75 with 21%%", got)
	}
}

func TestChangingALookupStoresWhatReadsItAgain(t *testing.T) {
	c := newCalcFirstScene(t)

	if appErr := c.a.UpdateCalculationsField(context.Background(), c.ws, c.lines, c.unit, lookupOf(c.products, c.productLink, c.cost), c.boss); appErr != nil {
		t.Fatalf("lookup the cost: %v", appErr)
	}

	if got := c.storedLines(); !slices.Equal(got, []string{"2.00", "6", "6.00", "72"}) {
		t.Errorf("stored after the lookup read the cost %v, want 2 x 3 and 6 x 12", got)
	}

	if got := c.storedTax(); !slices.Equal(got, []string{"94.38"}) {
		t.Errorf("stored total with tax %v, want 78 with 21%%", got)
	}
}

func TestChangingARollupStoresTheCalculationsOverItAgain(t *testing.T) {
	c := newCalcFirstScene(t)

	if appErr := c.a.UpdateCalculationsField(context.Background(), c.ws, c.orders, c.total, rollupOver(c.lines, c.order, c.amount, "MAX"), c.boss); appErr != nil {
		t.Fatalf("rollup the largest amount: %v", appErr)
	}

	if got := c.storedTax(); !slices.Equal(got, []string{"152.46"}) {
		t.Errorf("stored total with tax %v, want 126 with 21%%", got)
	}
}

// A calculated column made with no formula, as a bare API call makes it,
// is stored for the rows it already has once it is given one.
func TestAFormulaGivenToAnEmptyCalculatedColumnIsStoredForItsRows(t *testing.T) {
	c := newCalcFirstScene(t)

	price := c.field(c.lines, "calculations", "", "Price later", nil)
	if appErr := c.a.UpdateCalculationsField(context.Background(), c.ws, c.lines, price, lookupOf(c.products, c.productLink, c.listPrice), c.boss); appErr != nil {
		t.Fatalf("give the column a lookup: %v", appErr)
	}

	var table string
	if err := c.db.QueryRow("SELECT name FROM workspace_tables WHERE id = ?", c.lines).Scan(&table); err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, id := range c.lineIDs {
		var v *string
		if err := c.db.QueryRow("SELECT `"+price+"` FROM `"+table+"` WHERE id = ?", id).Scan(&v); err != nil {
			t.Fatal(err)
		}

		if v == nil {
			got = append(got, "NULL")
		} else {
			got = append(got, *v)
		}
	}

	if !slices.Equal(got, []string{"4.25", "10.50"}) {
		t.Errorf("stored prices %v, want 4.25 and 10.50", got)
	}
}
