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

// newCountedOrdersScene makes three orders with 1, 3 and 2 lines. The clerk
// sees only the first order's line, so the orders' count of lines, and the
// calculation over it, give the clerk 10, 0 and 0 where everyone else sees
// 10, 30 and 20.
func newCountedOrdersScene(t *testing.T) *realtimeScene {
	t.Helper()

	s := newRealtimeScene(t, 3, 1, true)
	for i, extra := range []int{0, 2, 1} {
		for j := range extra {
			line := s.task(s.lines, fmt.Sprintf("Line %d.%d", i+1, j+2))
			s.link(s.boss, line, s.orderIDs[i])
		}
	}

	return s
}

// gridColumn gives the names of the rows a user's grid shows and the value of
// field in each, in the grid's order.
func (s *realtimeScene) gridColumn(user model.User, tableID, field string, filters model.FilterPayload) ([]string, []string) {
	s.t.Helper()

	filters.Limit = 500
	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, tableID, "", filters, user, false)
	if appErr != nil {
		s.t.Fatalf("grid of %s for %s: %v", tableID, user.Username, appErr)
	}

	var names, values []string
	for _, row := range table.DataBase {
		names = append(names, fmt.Sprint(row["name"]))
		values = append(values, fmt.Sprint(row[field]))
	}

	return names, values
}

func sortedBy(field, direction string) model.FilterPayload {
	return model.FilterPayload{Sort: []model.SortParam{{Field: field, Direction: direction}}}
}

func TestAMemberSortsByACalculationOverARollupByOnlyTheRowsTheySee(t *testing.T) {
	s := newCountedOrdersScene(t)

	names, values := s.gridColumn(s.boss, s.orders, s.tenfold, sortedBy(s.tenfold, "desc"))
	if !slices.Equal(names, []string{"Order 2", "Order 3", "Order 1"}) || !slices.Equal(values, []string{"30", "20", "10"}) {
		t.Errorf("the boss sorted by lines x 10: %v %v, want Order 2, 3, 1 with 30, 20, 10", names, values)
	}

	for _, direction := range []string{"desc", "asc"} {
		names, values = s.gridColumn(s.clerk, s.orders, s.tenfold, sortedBy(s.tenfold, direction))
		want := []string{"10", "0", "0"}
		if direction == "asc" {
			want = []string{"0", "0", "10"}
		}

		if !slices.Equal(values, want) {
			t.Errorf("the clerk sorted %s by lines x 10: %v %v, want the values %v", direction, names, values, want)
		}

		if hidden := slices.Index(names, "Order 2") < slices.Index(names, "Order 3"); direction == "desc" && hidden != (s.orderIDs[1] > s.orderIDs[2]) {
			t.Errorf("the clerk's tie between Order 2 and Order 3 follows the lines the clerk cannot see: %v", names)
		}
	}
}

func TestAMemberWithTooManyRowsCannotSortByACalculationOverARollup(t *testing.T) {
	s := newCountedOrdersScene(t)

	kept := maxRowsSortedHere
	maxRowsSortedHere = 2
	t.Cleanup(func() { maxRowsSortedHere = kept })

	unsorted, _ := s.gridColumn(s.clerk, s.orders, s.tenfold, model.FilterPayload{})
	for _, direction := range []string{"desc", "asc"} {
		names, _ := s.gridColumn(s.clerk, s.orders, s.tenfold, sortedBy(s.tenfold, direction))
		if !slices.Equal(names, unsorted) {
			t.Errorf("the clerk, with more rows than are sorted here, sorted %s by lines x 10: %v, want the grid's own order %v", direction, names, unsorted)
		}
	}

	names, _ := s.gridColumn(s.boss, s.orders, s.tenfold, sortedBy(s.tenfold, "desc"))
	if !slices.Equal(names, []string{"Order 2", "Order 3", "Order 1"}) {
		t.Errorf("the boss sorted by lines x 10: %v, want Order 2, 3, 1", names)
	}
}

// customersScene adds customers to the counted orders: the first order is
// the first customer's, the other two the second's, and each customer's
// spend is the sum of their orders' lines x 10.
type customersScene struct {
	*realtimeScene
	customers   string
	spend       string
	customerIDs []string
}

func newCustomersScene(t *testing.T) *customersScene {
	t.Helper()

	s := &customersScene{realtimeScene: newCountedOrdersScene(t)}
	s.customers = s.table("Customers")
	customer := s.field(s.orders, "link", s.customers, "Customer", nil)
	s.spend = s.field(s.customers, "calculations", "", "Spend", rollupOver(s.orders, s.linkBack(s.customers, s.orders), s.tenfold, "SUM"))
	s.customerIDs = []string{s.task(s.customers, "Customer 1"), s.task(s.customers, "Customer 2")}

	for i, order := range s.orderIDs {
		to := s.customerIDs[min(i, 1)]
		if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.orders, order, customer, []string{to}, nil, s.boss, false); appErr != nil {
			t.Fatalf("link %s to its customer: %v", order, appErr)
		}
	}

	return s
}

func TestARollupOfACalculationOverARollupCountsOnlyTheRowsTheMemberSees(t *testing.T) {
	s := newCustomersScene(t)

	names, values := s.gridColumn(s.boss, s.customers, s.spend, sortedBy(s.spend, "desc"))
	if !slices.Equal(names, []string{"Customer 2", "Customer 1"}) || !slices.Equal(values, []string{"50", "10"}) {
		t.Errorf("the boss sees the customers' spend as %v %v, want Customer 2 with 50, Customer 1 with 10", names, values)
	}

	names, values = s.gridColumn(s.clerk, s.customers, s.spend, sortedBy(s.spend, "desc"))
	if !slices.Equal(names, []string{"Customer 1", "Customer 2"}) || !slices.Equal(values, []string{"10", "0"}) {
		t.Errorf("the clerk sees the customers' spend as %v %v, want Customer 1 with 10, Customer 2 with 0: only the lines the clerk sees", names, values)
	}

	names, _ = s.gridColumn(s.clerk, s.customers, s.spend, model.FilterPayload{FlatFilters: []model.Filter{{Field: s.spend, Operator: "greater_than", Value: "20"}}})
	if slices.Equal(names, []string{"Customer 2"}) {
		t.Errorf("the clerk found Customer 2 by a spend over the lines the clerk cannot see: %v", names)
	}
}

func TestAFooterOfARollupOfACalculationOverARollupIsKeptForEachMemberApart(t *testing.T) {
	s := newCustomersScene(t)

	footer := func(user model.User) any {
		totals, appErr := s.a.GetFilteredTableFooter(context.Background(), s.ws, s.customers, "", model.FilterPayload{}, user)
		if appErr != nil {
			t.Fatalf("footer for %s: %v", user.Username, appErr)
		}

		return totals[s.spend]
	}

	for range 2 {
		if got := fmt.Sprint(footer(s.boss)); got != "60" {
			t.Errorf("the boss's footer of the spend = %s, want 60", got)
		}

		if got := fmt.Sprint(footer(s.clerk)); got != "10" {
			t.Errorf("the clerk's footer of the spend = %s, want 10: only the lines the clerk sees", got)
		}
	}
}

func TestARollupWorkedOutHereGivesWhatItsSQLGives(t *testing.T) {
	values := []any{"10", nil, "", "2.5", "abc", "10"}
	for _, c := range []struct {
		op      string
		numeric bool
		want    string
		ok      bool
	}{
		{"COUNT", true, "6", true},
		{"COUNTA", true, "4", true},
		{"COUNT_DISTINCT", true, "3", true},
		{"SUM", true, "22.5", true},
		{"AVERAGE", true, "5.625", true},
		{"MIN", true, "0", true},
		{"MAX", true, "10", true},
		{"JOIN", false, "10, 10, 2.5, abc", true},
		{"LOOKUP", false, "10, 10, 2.5, abc", true},
	} {
		got, ok := aggregateRollup(c.op, values, c.numeric)
		if got != c.want || ok != c.ok {
			t.Errorf("%s = %q, %v; want %q, %v", c.op, got, ok, c.want, c.ok)
		}
	}

	if got, ok := aggregateRollup("LOOKUP", []any{"abc"}, false); got != "abc" || !ok {
		t.Errorf("LOOKUP of one row = %q, %v; want its value", got, ok)
	}

	if got, ok := aggregateRollup("SUM", []any{nil, ""}, true); ok {
		t.Errorf("SUM of nothing = %q, want NULL", got)
	}
}

func TestAMembersJumpToARowNamesThePageTheirSortShowsItOn(t *testing.T) {
	s := newCountedOrdersScene(t)

	for _, direction := range []string{"desc", "asc"} {
		names, _ := s.gridColumn(s.clerk, s.orders, s.tenfold, sortedBy(s.tenfold, direction))
		for i, name := range names {
			id := s.orderIDs[slices.Index([]string{"Order 1", "Order 2", "Order 3"}, name)]

			page, appErr := s.a.GetTaskPageNumber(context.Background(), s.ws, s.orders, id, 1, sortedBy(s.tenfold, direction), s.clerk)
			if appErr != nil {
				t.Fatalf("page of %s: %v", name, appErr)
			}

			if page != i+1 {
				t.Errorf("sorted %s, %s is on page %d of the clerk's grid %v, but the jump names page %d", direction, name, i+1, names, page)
			}
		}
	}
}
