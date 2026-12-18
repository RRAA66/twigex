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

// taxScene is the lookup scene with the orders' total with tax, worked out
// from their rollup of the lines' amounts, and a second order with one line.
type taxScene struct {
	*lookupScene
	tax string
}

func newTaxScene(t *testing.T) *taxScene {
	t.Helper()

	l := newLookupScene(t)
	s := &taxScene{lookupScene: l}
	s.tax = l.field(l.orders, "calculations", "", "Total with tax", &model.FormulaSpec{Type: "expression", Source: "ROUND([" + l.total + "] * 1.21, 2)"})

	l.orderIDs = append(l.orderIDs, l.task(l.orders, "ORD-2"))
	line := l.task(l.lines, "Line 3")
	l.lineIDs = append(l.lineIDs, line)
	l.link(l.boss, line, l.orderIDs[1])
	l.set(l.boss, l.lines, line, l.qty, "4")
	l.pick(line, []string{l.widget}, nil)

	return s
}

// storedTax is each order's total with tax as the database holds it.
func (s *taxScene) storedTax() []string {
	s.t.Helper()

	var table string
	if err := s.db.QueryRow("SELECT name FROM workspace_tables WHERE id = ?", s.orders).Scan(&table); err != nil {
		s.t.Fatal(err)
	}

	var got []string
	for _, id := range s.orderIDs {
		var v *string
		if err := s.db.QueryRow("SELECT `"+s.tax+"` FROM `"+table+"` WHERE id = ?", id).Scan(&v); err != nil {
			s.t.Fatal(err)
		}

		if v == nil {
			got = append(got, "NULL")
		} else {
			got = append(got, *v)
		}
	}

	return got
}

// orderNames names the orders a filter by the total with tax finds, in the
// order a sort by it gives.
func (s *taxScene) orderNames(user model.User, operator, value, direction string) []string {
	s.t.Helper()

	filters := model.FilterPayload{Limit: 500, Sort: []model.SortParam{{Field: s.tax, Direction: direction}}}
	if operator != "" {
		filters.FlatFilters = []model.Filter{{Field: s.tax, Operator: operator, Value: value}}
	}

	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.orders, "", filters, user, false)
	if appErr != nil {
		s.t.Fatalf("orders for %s: %v", user.Username, appErr)
	}

	names := []string{}
	for _, row := range table.DataBase {
		names = append(names, fmt.Sprint(row["name"]))
	}

	return names
}

func TestACalculationOverARollupIsStoredForFiltersAndSorts(t *testing.T) {
	s := newTaxScene(t)

	if got := s.storedTax(); !slices.Equal(got, []string{"167.89", "20.57"}) {
		t.Errorf("stored totals with tax %v, want 138.75 and 17 with 21%%", got)
	}

	if got := s.orderNames(s.boss, "greater_than", "100", "asc"); !slices.Equal(got, []string{"ORD-1"}) {
		t.Errorf("total with tax over 100: %v, want ORD-1", got)
	}

	if got := s.orderNames(s.boss, "", "", "asc"); !slices.Equal(got, []string{"ORD-2", "ORD-1"}) {
		t.Errorf("sorted by total with tax: %v, want ORD-2 then ORD-1", got)
	}
}

func TestAStoredCalculationOverARollupFollowsItsLinesTheirLinksAndDeletions(t *testing.T) {
	s := newTaxScene(t)

	s.set(s.boss, s.lines, s.lineIDs[2], s.qty, "8")
	if got := s.storedTax(); !slices.Equal(got, []string{"167.89", "41.14"}) {
		t.Errorf("after the line's quantity changed: %v, want ORD-2 at 34 with 21%%", got)
	}

	s.link(s.boss, s.lineIDs[1], s.orderIDs[1], s.orderIDs[0])
	if got := s.storedTax(); !slices.Equal(got, []string{"15.43", "193.6"}) {
		t.Errorf("after a line moved to ORD-2: %v, want 12.75 and 160 with 21%%", got)
	}

	if _, appErr := s.a.DeleteWorkspaceTask(context.Background(), s.ws, s.lines, s.lineIDs[0], s.boss); appErr != nil {
		t.Fatalf("delete a line: %v", appErr)
	}

	if got := s.storedTax(); !slices.Equal(got, []string{"0", "193.6"}) {
		t.Errorf("after ORD-1's last line went: %v, want 0 and 193.6", got)
	}

	if got := s.orderNames(s.boss, "greater_than", "100", "desc"); !slices.Equal(got, []string{"ORD-2"}) {
		t.Errorf("total with tax over 100: %v, want ORD-2", got)
	}
}

// The fill stores the calculations over rollups of rows saved before they
// were stored.
func TestTheFillStoresTheCalculationsOverRollupsOfRowsSavedBefore(t *testing.T) {
	s := newTaxScene(t)

	var table string
	if err := s.db.QueryRow("SELECT name FROM workspace_tables WHERE id = ?", s.orders).Scan(&table); err != nil {
		t.Fatal(err)
	}

	if _, err := s.db.Exec("UPDATE `" + table + "` SET `" + s.tax + "` = NULL"); err != nil {
		t.Fatal(err)
	}

	if err := s.a.storeRowFormulas(context.Background()); err != nil {
		t.Fatal(err)
	}

	if got := s.storedTax(); !slices.Equal(got, []string{"167.89", "20.57"}) {
		t.Errorf("stored after the fill %v, want 167.89 and 20.57", got)
	}
}

// A member the price is hidden from sees the total with tax, which reads the
// rollup of the amounts the price gives, as the boss does, and finds orders
// by it.
func TestACalculationOverARollupOfAHiddenFieldShowsItsValueOnceStored(t *testing.T) {
	s := newTaxScene(t)
	clerk := createRealUser(t, s.a, "clerk", model.SystemUserRoleId)

	roleID := model.NewID()
	_, err := s.db.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, 'clerk', 'Clerk', '', ?, 1, 0, 0)",
		roleID, s.ws, "update_task create_task delete_task")
	if err != nil {
		t.Fatalf("clerk role: %v", err)
	}

	err = s.a.Store.Workspace.UpdateFieldPermissionsForRole(context.Background(), roleID, s.ws, []model.FieldPermission{
		{ID: model.NewID(), RoleID: roleID, WorkspaceID: s.ws, TableID: s.products, FieldName: s.listPrice, Access: model.FieldAccessHidden},
	})
	if err != nil {
		t.Fatalf("clerk fields: %v", err)
	}

	s.a.WorkspaceRoles = fieldOnlyRoles{&limitedRoles{}}
	s.addMember(clerk, "clerk")

	boss := s.load(s.boss, s.orders)
	for id, row := range s.load(clerk, s.orders) {
		if got, want := fmt.Sprint(row[s.tax]), fmt.Sprint(boss[id][s.tax]); got != want || want == "<nil>" {
			t.Errorf("the clerk sees the total with tax %s of %v, the boss %s", got, row["name"], want)
		}
	}

	if got := s.orderNames(clerk, "greater_than", "100", "asc"); !slices.Equal(got, []string{"ORD-1"}) {
		t.Errorf("the clerk found %v by the total with tax, want ORD-1", got)
	}
}

// The clerk sees only the first order's lines, so a calculation over the
// orders' count of lines shows the clerk 0 for the second order; a filter by
// it must not find that order by the lines the clerk cannot see.
func TestAMemberWhoseRowRuleLimitsARollupCannotFilterByWhatReadsIt(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	line := s.task(s.lines, "Line 2.3")
	s.link(s.boss, line, s.orderIDs[1])

	names := func(user model.User) []string {
		filters := model.FilterPayload{Limit: 500, FlatFilters: []model.Filter{{Field: s.tenfold, Operator: "greater_than", Value: "25"}}}
		table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.orders, "", filters, user, false)
		if appErr != nil {
			t.Fatalf("orders for %s: %v", user.Username, appErr)
		}

		got := []string{}
		for _, row := range table.DataBase {
			got = append(got, fmt.Sprint(row["name"]))
		}

		return got
	}

	if got := names(s.boss); !slices.Equal(got, []string{"Order 2"}) {
		t.Errorf("the boss finds %v with over 2 lines, want Order 2", got)
	}

	if got := names(s.clerk); slices.Equal(got, []string{"Order 2"}) {
		t.Errorf("the clerk found Order 2 by the lines the clerk cannot see")
	}
}
