// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

// fieldOnlyRoles hides what the clerk role hides but keeps every row, so a
// rollup is held back only by the hidden field it reads.
type fieldOnlyRoles struct{ *limitedRoles }

type fieldOnlyAccess struct{ clerkAccess }

func (fieldOnlyAccess) RowScopes(string) []model.RowScope { return nil }

func (r fieldOnlyRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	access := r.limitedRoles.Resolve(in)
	if clerk, ok := access.(clerkAccess); ok {
		return fieldOnlyAccess{clerk}
	}

	return access
}

// newRollupGridScene makes four orders whose lines' prices add up to 5, 20,
// 35 and 50, the last over two lines.
func newRollupGridScene(t *testing.T) *realtimeScene {
	t.Helper()

	s := newRealtimeScene(t, 4, 1, true)
	for i, price := range []string{"5", "20", "35", "30"} {
		s.set(s.boss, s.lines, s.lineIDs[i], s.price, price)
	}

	extra := s.task(s.lines, "Line 4.2")
	s.link(s.boss, extra, s.orderIDs[3])
	s.set(s.boss, s.lines, extra, s.price, "20")

	s.a.WorkspaceRoles = fieldOnlyRoles{s.a.WorkspaceRoles.(*limitedRoles)}

	return s
}

func (s *realtimeScene) orderNames(user model.User, filters model.FilterPayload) []string {
	s.t.Helper()

	filters.Limit = 500
	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.orders, "", filters, user, false)
	if appErr != nil {
		s.t.Fatalf("grid for %s with %+v: %v", user.Username, filters, appErr)
	}

	names := make([]string, 0, len(table.DataBase))
	for _, row := range table.DataBase {
		names = append(names, fmt.Sprint(row["name"]))
	}

	return names
}

func sortedNames(names []string) []string {
	return slices.Sorted(slices.Values(names))
}

func TestARollupIsFilteredByEveryOperator(t *testing.T) {
	s := newRollupGridScene(t)

	shown := map[string]string{}
	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.orders, "", model.FilterPayload{Limit: 500}, s.boss, false)
	if appErr != nil {
		t.Fatal(appErr)
	}

	for _, row := range table.DataBase {
		shown[fmt.Sprint(row["name"])] = fmt.Sprint(row[s.priced])
	}

	endsWithZero := []string{}
	for name, value := range shown {
		if strings.HasSuffix(value, "0") {
			endsWithZero = append(endsWithZero, name)
		}
	}

	cases := []struct {
		filter model.Filter
		want   []string
	}{
		{model.Filter{Operator: "is", Value: "20"}, []string{"Order 2"}},
		{model.Filter{Operator: "is_not", Value: "20"}, []string{"Order 1", "Order 3", "Order 4"}},
		{model.Filter{Operator: "is_set"}, []string{"Order 1", "Order 2", "Order 3", "Order 4"}},
		{model.Filter{Operator: "is_not_set"}, []string{}},
		{model.Filter{Operator: "greater_than", Value: "20"}, []string{"Order 3", "Order 4"}},
		{model.Filter{Operator: "greater_or_equal", Value: "20"}, []string{"Order 2", "Order 3", "Order 4"}},
		{model.Filter{Operator: "less_than", Value: "20"}, []string{"Order 1"}},
		{model.Filter{Operator: "less_or_equal", Value: "20"}, []string{"Order 1", "Order 2"}},
		{model.Filter{Operator: "between", Value: "10", Value2: "35"}, []string{"Order 2", "Order 3"}},
		{model.Filter{Operator: "contains", Value: "5"}, []string{"Order 1", "Order 3", "Order 4"}},
		{model.Filter{Operator: "not_contains", Value: "5"}, []string{"Order 2"}},
		{model.Filter{Operator: "starts_with", Value: "3"}, []string{"Order 3"}},
		{model.Filter{Operator: "ends_with", Value: "0"}, sortedNames(endsWithZero)},
	}

	for _, c := range cases {
		c.filter.Field = s.priced
		got := sortedNames(s.orderNames(s.boss, model.FilterPayload{FlatFilters: []model.Filter{c.filter}}))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s %s: rows = %v, want %v (shown %v)", c.filter.Operator, c.filter.Value, c.filter.Value2, got, c.want, shown)
		}
	}
}

func TestARollupFilterAndSortWorkWithPlainFilters(t *testing.T) {
	s := newRollupGridScene(t)

	both := model.FilterPayload{FlatFilters: []model.Filter{
		{Field: "name", Operator: "not_contains", Value: "3"},
		{Field: s.priced, Operator: "greater_or_equal", Value: "20", OperatorBetween: "AND"},
	}}
	if got, want := sortedNames(s.orderNames(s.boss, both)), []string{"Order 2", "Order 4"}; !slices.Equal(got, want) {
		t.Errorf("plain and rollup filters: rows = %v, want %v", got, want)
	}

	sorted := model.FilterPayload{
		FlatFilters: []model.Filter{{Field: "name", Operator: "not_contains", Value: "1"}},
		Sort:        []model.SortParam{{Field: s.priced, Direction: "desc"}},
	}
	if got, want := s.orderNames(s.boss, sorted), []string{"Order 4", "Order 3", "Order 2"}; !slices.Equal(got, want) {
		t.Errorf("rollup sort under a plain filter: rows = %v, want %v", got, want)
	}

	counted := model.FilterPayload{
		FlatFilters: []model.Filter{{Field: s.count, Operator: "between", Value: "2", Value2: "5"}},
		Sort:        []model.SortParam{{Field: "name", Direction: "asc"}},
	}
	if got, want := s.orderNames(s.boss, counted), []string{"Order 4"}; !slices.Equal(got, want) {
		t.Errorf("count between under a plain sort: rows = %v, want %v", got, want)
	}
}

func TestAMemberCannotSortOrFilterByARollupOfAFieldHiddenFromThem(t *testing.T) {
	s := newRollupGridScene(t)
	all := []string{"Order 1", "Order 2", "Order 3", "Order 4"}

	filtered := model.FilterPayload{FlatFilters: []model.Filter{{Field: s.priced, Operator: "greater_than", Value: "20"}}}
	if got := sortedNames(s.orderNames(s.clerk, filtered)); !slices.Equal(got, all) {
		t.Errorf("clerk filtered by the hidden prices: rows = %v, want every order", got)
	}

	if got, want := sortedNames(s.orderNames(s.boss, filtered)), []string{"Order 3", "Order 4"}; !slices.Equal(got, want) {
		t.Errorf("boss filtered by prices: rows = %v, want %v", got, want)
	}

	unsorted := s.orderNames(s.clerk, model.FilterPayload{})
	for _, dir := range []string{"asc", "desc"} {
		sorted := model.FilterPayload{Sort: []model.SortParam{{Field: s.priced, Direction: dir}}}
		if got := s.orderNames(s.clerk, sorted); !slices.Equal(got, unsorted) {
			t.Errorf("clerk sorted %s by the hidden prices: rows = %v, want the unsorted %v", dir, got, unsorted)
		}
	}

	counted := model.FilterPayload{FlatFilters: []model.Filter{{Field: s.count, Operator: "greater_than", Value: "1"}}}
	if got, want := s.orderNames(s.clerk, counted), []string{"Order 4"}; !slices.Equal(got, want) {
		t.Errorf("clerk filtered by the count, which reads nothing hidden: rows = %v, want %v", got, want)
	}
}

func TestADateRollupIsFilteredByDay(t *testing.T) {
	s := newRollupGridScene(t)

	due := s.field(s.lines, "date", "", "Due", nil)
	for i, day := range []string{"2026-01-05", "2026-02-10", "2026-03-15", "2026-04-20"} {
		s.set(s.boss, s.lines, s.lineIDs[i], due, day)
	}

	latest := s.field(s.orders, "calculations", "", "Latest due", rollupOver(s.lines, s.linkBack(s.orders, s.lines), due, "MAX"))

	for _, c := range []struct {
		filter model.Filter
		want   []string
	}{
		{model.Filter{Operator: "before", Value: "2026-02-10"}, []string{"Order 1"}},
		{model.Filter{Operator: "on_or_before", Value: "2026-02-10"}, []string{"Order 1", "Order 2"}},
		{model.Filter{Operator: "after", Value: "2026-02-10"}, []string{"Order 3", "Order 4"}},
		{model.Filter{Operator: "on_or_after", Value: "2026-03-15"}, []string{"Order 3", "Order 4"}},
		{model.Filter{Operator: "between", Value: "2026-02-01", Value2: "2026-03-31"}, []string{"Order 2", "Order 3"}},
		{model.Filter{Operator: "is", Value: "2026-03-15"}, []string{"Order 3"}},
	} {
		c.filter.Field = latest
		got := sortedNames(s.orderNames(s.boss, model.FilterPayload{FlatFilters: []model.Filter{c.filter}}))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s %s: rows = %v, want %v", c.filter.Operator, c.filter.Value, c.filter.Value2, got, c.want)
		}
	}
}
