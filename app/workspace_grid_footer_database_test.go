// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/twigex/twigex/model"
)

// The footer totals in the database the columns whose values are stored. Its
// totals must be those of working every row out here, as it did before, on
// rows that hold blanks, text, negatives and numbers with many decimals.
func TestAFooterTotalledInTheDatabaseMatchesWorkingEveryRowOut(t *testing.T) {
	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Store.Workspace.SetDocumentRules(documentRules{a})
	ctx := context.Background()

	s := &realtimeScene{t: t, a: a, db: database}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	table := s.table("Invoices")
	qty := s.field(table, "text", "", "Qty", nil)
	price := s.field(table, "decimal", "", "Price", nil)
	formula := func(source string) *model.FormulaSpec {
		return &model.FormulaSpec{Type: "expression", Source: source}
	}
	customers := s.table("Customers")
	city := s.field(customers, "text", "", "City", nil)
	customer := s.field(table, "link", customers, "Customer", nil)
	cities := []string{"Riga", "12", "Aaa3", "", "-4.5"}
	var customerIDs []string
	for i, name := range cities {
		id := s.task(customers, fmt.Sprintf("Customer %d", i))
		s.set(s.boss, customers, id, city, name)
		customerIDs = append(customerIDs, id)
	}

	fields := []model.FormulaArg{{Type: "field", Value: qty}, {Type: "field", Value: price}}

	amount := s.field(table, "calculations", "", "Amount", formula("["+qty+"] * ["+price+"]"))
	calcs := map[string]string{
		"amount":  amount,
		"net":     s.field(table, "calculations", "", "Net", formula("["+qty+"] - 0.005")),
		"label":   s.field(table, "calculations", "", "Label", formula(`IF([`+qty+`] > 100, "big", [`+price+`])`)),
		"sum":     s.field(table, "calculations", "", "Sum", &model.FormulaSpec{Name: "SUM", Args: fields}),
		"max":     s.field(table, "calculations", "", "Max", &model.FormulaSpec{Name: "MAX", Args: fields}),
		"typed":   s.field(table, "calculations", "", "Typed", &model.FormulaSpec{Name: "SUM"}),
		"ratio":   s.field(table, "calculations", "", "Ratio", &model.FormulaSpec{Name: "DIVIDE", Args: fields}),
		"joined":  s.field(table, "calculations", "", "Joined", formula(`CONCATENATE([`+qty+`], " / ", [`+price+`])`)),
		"chained": s.field(table, "calculations", "", "Chained", formula("["+amount+"] * 2")),
		"city": s.field(table, "calculations", "", "City", &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
			{Type: "table", Value: customers}, {Type: "link", Value: customer}, {Type: "source", Value: city}, {Type: "op", Value: "LOOKUP"},
		}}),
		"dated": s.field(table, "calculations", "", "Dated", formula("YEAR(TODAY()) * 0 + ["+price+"]")),
	}

	values := []struct{ qty, price, typed string }{
		{"2", "10.50", "12"},
		{"-3", "4.25", "-0.125"},
		{"", "7", ""},
		{"abc", "1", "abc12"},
		{"1.005", "3.333", "1e3"},
		{"1,5", "-2", " 7 "},
		{"150", "0.01", "99999999999999.5"},
		{"0", "", "-0"},
	}

	for i, v := range values {
		task := s.task(table, fmt.Sprintf("Row %d", i))
		s.set(s.boss, table, task, qty, v.qty)
		s.set(s.boss, table, task, price, v.price)
		s.set(s.boss, table, task, calcs["typed"], v.typed)
		if _, appErr := a.ChangeTaskLinks(ctx, s.ws, table, task, customer, customerIDs[i%len(customerIDs):][:1], nil, s.boss, false); appErr != nil {
			t.Fatalf("customer link: %v", appErr)
		}
	}

	got, appErr := a.GetFilteredTableFooter(ctx, s.ws, table, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("footer: %v", appErr)
	}

	q, appErr := a.prepareGridQuery(ctx, s.ws, table, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("grid query: %v", appErr)
	}

	engine := a.tableCalculationsOf(a.withRollupViewer(ctx, s.boss, s.ws), table)
	cols, columns, dates := footerColumns(q, engine)
	stream := func(fn func(map[string]any) error) error {
		return a.Store.Workspace.StreamBranchRows(ctx, q.tableName, q.access, q.filter, columns, model.OddRows{}, fn)
	}

	want, err := footerTotals(stream, cols, engine, dates)
	if err != nil {
		t.Fatal(err)
	}

	planned, _, _ := footerColumns(q, engine)
	inSQL := map[string]bool{}
	for _, c := range planFooterSQL(q, engine, planned) {
		inSQL[c.name] = true
	}

	for _, name := range []string{"amount", "net", "sum", "max", "typed", "chained", "city"} {
		if !inSQL[calcs[name]] {
			t.Errorf("%s is not totalled in the database", name)
		}
	}

	if inSQL[calcs["dated"]] {
		t.Error("dated reads the clock and is totalled in the database")
	}

	if len(got) != len(want) {
		t.Errorf("totals %v, want %v", got, want)
	}

	for name, column := range calcs {
		g, w := got[column], want[column]
		gn, gNumber := g.(float64)
		wn, wNumber := w.(float64)
		if gNumber && wNumber {
			if math.Abs(gn-wn) > 1e-9*math.Max(1, math.Abs(wn)) {
				t.Errorf("%s total = %v, want %v", name, g, w)
			}

			continue
		}

		if g != w {
			t.Errorf("%s total = %#v, want %#v", name, g, w)
		}
	}
}
