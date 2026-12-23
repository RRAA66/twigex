// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

// lookupScene is an order with two lines that look their unit price up from
// the product each names, an amount worked out from it, and the order's
// rollups of both. No table has rules, so only the row formulas are stored.
type lookupScene struct {
	*realtimeScene
	productLink, unit, total, prices string
	widget, gizmo                    string
}

func lookupOf(tableID, link, source string) *model.FormulaSpec {
	return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: tableID}, {Type: "link", Value: link}, {Type: "source", Value: source}, {Type: "op", Value: "LOOKUP"},
	}}
}

func newLookupScene(t *testing.T) *lookupScene {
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

	l := &lookupScene{realtimeScene: s}
	s.order = s.field(s.lines, "link", s.orders, "Order", nil)
	s.qty = s.field(s.lines, "number", "", "Qty", nil)
	l.productLink = s.field(s.lines, "link", s.products, "Product", nil)
	l.unit = s.field(s.lines, "calculations", "", "Unit price", lookupOf(s.products, l.productLink, s.listPrice))
	s.amount = s.field(s.lines, "calculations", "", "Amount", &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "] * [" + l.unit + "]"})

	back := s.linkBack(s.orders, s.lines)
	l.total = s.field(s.orders, "calculations", "", "Total", rollupOver(s.lines, back, s.amount, "SUM"))
	l.prices = s.field(s.orders, "calculations", "", "Prices", rollupOver(s.lines, back, l.unit, "JOIN"))

	l.widget = s.task(s.products, "Widget")
	s.set(s.boss, s.products, l.widget, s.listPrice, "4.25")
	l.gizmo = s.task(s.products, "Gizmo")
	s.set(s.boss, s.products, l.gizmo, s.listPrice, "10.50")

	s.orderIDs = []string{s.task(s.orders, "ORD-1")}
	for i, product := range []string{l.widget, l.gizmo} {
		line := s.task(s.lines, fmt.Sprintf("Line %d", i+1))
		s.lineIDs = append(s.lineIDs, line)
		s.link(s.boss, line, s.orderIDs[0])
		s.set(s.boss, s.lines, line, s.qty, []string{"3", "12"}[i])
		l.pick(line, []string{product}, nil)
	}

	return l
}

func (l *lookupScene) pick(line string, add, remove []string) {
	l.t.Helper()

	if _, appErr := l.a.ChangeTaskLinks(context.Background(), l.ws, l.lines, line, l.productLink, add, remove, l.boss, false); appErr != nil {
		l.t.Fatalf("product of %s: %v", line, appErr)
	}
}

// bigLines names the lines whose amount a filter finds over 100.
func (l *lookupScene) bigLines(user model.User) []string {
	l.t.Helper()

	filters := model.FilterPayload{Limit: 500, FlatFilters: []model.Filter{{Field: l.amount, Operator: "greater_than", Value: "100"}}}
	table, appErr := l.a.GetFilteredTableData(context.Background(), l.ws, l.lines, "", filters, user, false)
	if appErr != nil {
		l.t.Fatalf("lines for %s: %v", user.Username, appErr)
	}

	names := []string{}
	for _, row := range table.DataBase {
		names = append(names, fmt.Sprint(row["name"]))
	}

	return sortedNames(names)
}

func (l *lookupScene) orderValue(field string) string {
	return fmt.Sprint(l.load(l.boss, l.orders)[l.orderIDs[0]][field])
}

func TestACalculationOverALookupIsStoredForFiltersAndRollups(t *testing.T) {
	l := newLookupScene(t)

	if got := l.bigLines(l.boss); !slices.Equal(got, []string{"Line 2"}) {
		t.Errorf("amount over 100: %v, want Line 2 (12 x 10.50)", got)
	}

	if got := l.orderValue(l.total); got != "138.75" {
		t.Errorf("the order's total is %s, want 138.75", got)
	}

	if got := l.orderValue(l.prices); got != "10.50, 4.25" {
		t.Errorf("the order's prices are %q, want the two lines' unit prices", got)
	}
}

func TestAStoredLookupFollowsThePriceItReadsAndItsLink(t *testing.T) {
	l := newLookupScene(t)

	l.set(l.boss, l.products, l.gizmo, l.listPrice, "5")
	if got := l.bigLines(l.boss); len(got) != 0 {
		t.Errorf("amount over 100 after the price fell: %v, want none", got)
	}

	if got := l.orderValue(l.total); got != "72.75" {
		t.Errorf("the total after the price fell is %s, want 72.75", got)
	}

	l.pick(l.lineIDs[1], []string{l.widget}, []string{l.gizmo})
	if got := l.orderValue(l.total); got != "63.75" {
		t.Errorf("the total after the line moved to the widget is %s, want 63.75", got)
	}

	if _, appErr := l.a.DeleteWorkspaceTask(context.Background(), l.ws, l.products, l.widget, l.boss); appErr != nil {
		t.Fatalf("delete the widget: %v", appErr)
	}

	if got := l.orderValue(l.total); got != "0" {
		t.Errorf("the total after the product went is %s, want 0", got)
	}
}

// The #66 fill stores the lookups of rows saved before they were stored.
func TestTheFillStoresTheLookupsOfRowsSavedBefore(t *testing.T) {
	l := newLookupScene(t)

	var table string
	if err := l.db.QueryRow("SELECT name FROM workspace_tables WHERE id = ?", l.lines).Scan(&table); err != nil {
		t.Fatal(err)
	}

	if _, err := l.db.Exec("UPDATE `" + table + "` SET `" + l.unit + "` = NULL, `" + l.amount + "` = NULL"); err != nil {
		t.Fatal(err)
	}

	if got := l.orderValue(l.total); got != "0" {
		t.Fatalf("the total with nothing stored is %s, want 0", got)
	}

	if err := l.a.storeRowFormulas(context.Background()); err != nil {
		t.Fatal(err)
	}

	if got := l.orderValue(l.total); got != "138.75" {
		t.Errorf("the total after the fill is %s, want 138.75", got)
	}
}

// A member the price is hidden from sees what reads it, as the boss does, and
// finds the lines by it, but never the price itself.
func TestALookupOfAHiddenFieldShowsItsValueOnceStored(t *testing.T) {
	l := newLookupScene(t)
	clerk := createRealUser(t, l.a, "clerk", model.SystemUserRoleId)

	roleID := model.NewID()
	_, err := l.db.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, 'clerk', 'Clerk', '', ?, 1, 0, 0)",
		roleID, l.ws, "update_task create_task delete_task")
	if err != nil {
		t.Fatalf("clerk role: %v", err)
	}

	err = l.a.Store.Workspace.UpdateFieldPermissionsForRole(context.Background(), roleID, l.ws, []model.FieldPermission{
		{ID: model.NewID(), RoleID: roleID, WorkspaceID: l.ws, TableID: l.products, FieldName: l.listPrice, Access: model.FieldAccessHidden},
	})
	if err != nil {
		t.Fatalf("clerk fields: %v", err)
	}

	l.a.WorkspaceRoles = fieldOnlyRoles{&limitedRoles{}}
	l.addMember(clerk, "clerk")

	boss := l.load(l.boss, l.lines)
	for id, row := range l.load(clerk, l.lines) {
		for _, field := range []string{l.unit, l.amount} {
			if got, want := fmt.Sprint(row[field]), fmt.Sprint(boss[id][field]); got != want || want == "<nil>" {
				t.Errorf("the clerk sees %s = %s of %v, the boss %s", field, got, row["name"], want)
			}
		}
	}

	if _, sent := l.load(clerk, l.products)[l.widget][l.listPrice]; sent {
		t.Errorf("the clerk was sent the hidden price")
	}

	if got := l.bigLines(clerk); !slices.Equal(got, []string{"Line 2"}) {
		t.Errorf("the clerk found %v by the amount, want Line 2", got)
	}

	if got := fmt.Sprint(l.load(clerk, l.orders)[l.orderIDs[0]][l.total]); got != "138.75" {
		t.Errorf("the clerk sees the order's total %s, want 138.75", got)
	}
}
