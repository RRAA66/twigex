// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

const (
	perfDefaultRows = 20000
	perfPageSize    = 100
	perfRuns        = 5
)

// perfBudgets are the targets of PERF-PLAN for a grid over 1M rows. A run is
// judged by its median, so one slow outlier does not fail it.
var perfBudgets = struct {
	page, sort, filter, search, footer, footerFiltered, picker time.Duration
}{
	page:           300 * time.Millisecond,
	sort:           300 * time.Millisecond,
	filter:         300 * time.Millisecond,
	search:         300 * time.Millisecond,
	footer:         100 * time.Millisecond,
	footerFiltered: 300 * time.Millisecond,
	picker:         200 * time.Millisecond,
}

// A grid's key reads must stay within their budget over a table of many rows.
// It is skipped unless TWIGEX_PERF=1, and TWIGEX_PERF_ROWS sets the rows of the
// table (default 20000). Run it with:
//
//	TWIGEX_PERF=1 TWIGEX_PERF_ROWS=1000000 TEST_MYSQL_DSN=... go test ./app/ -run TestAGridStaysWithinItsSpeedBudget -v -timeout 2h
func TestAGridStaysWithinItsSpeedBudget(t *testing.T) {
	if os.Getenv("TWIGEX_PERF") != "1" {
		t.Skip("TWIGEX_PERF=1 is not set")
	}

	rows := perfDefaultRows
	if text := os.Getenv("TWIGEX_PERF_ROWS"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1000 {
			t.Fatalf("TWIGEX_PERF_ROWS must be a number of at least 1000, got %q", text)
		}

		rows = n
	}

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
	customers := s.table("Customers")
	invoices := s.table("Invoices")
	qty := s.field(invoices, "number", "", "Qty", nil)
	price := s.field(invoices, "decimal", "", "Price", nil)
	status := s.field(invoices, "text", "", "Status", nil)
	amount := s.field(invoices, "calculations", "", "Amount", &model.FormulaSpec{Type: "expression", Source: "[" + qty + "] * [" + price + "]"})

	started := time.Now()
	perfSeed(t, s, database, invoices, rows, []string{qty, price, status, amount})
	perfSeed(t, s, database, customers, max(rows/10, 100), nil)
	t.Logf("seeded %d invoices in %s", rows, time.Since(started).Round(time.Second))

	view := func(filters model.FilterPayload) model.FilterPayload {
		filters.Limit = perfPageSize

		return filters
	}

	rowsOf := func(table string, filters model.FilterPayload) func() error {
		return func() error {
			data, appErr := a.GetFilteredTableData(ctx, s.ws, table, "", view(filters), s.boss, false)
			if appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			if len(data.DataBase) == 0 {
				return fmt.Errorf("no rows came back, so the budget would prove nothing")
			}

			return nil
		}
	}

	countOf := func(filters model.FilterPayload) func() error {
		return func() error {
			_, appErr := a.GetFilteredTableCount(ctx, s.ws, invoices, "", view(filters), s.boss)
			if appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			return nil
		}
	}

	footerOf := func(filters model.FilterPayload) func() error {
		return func() error {
			_, appErr := a.GetFilteredTableFooter(ctx, s.ws, invoices, "", filters, s.boss)
			if appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			return nil
		}
	}

	footerAfterWrite := func() error {
		a.footers.tableWritten(invoices)

		return footerOf(model.FilterPayload{})()
	}

	paid := model.FilterPayload{FlatFilters: []model.Filter{{Field: status, Operator: "is", Value: "Paid", OperatorBetween: "AND"}}}
	large := model.FilterPayload{FlatFilters: []model.Filter{{Field: amount, Operator: "greater_than", Value: "5000", OperatorBetween: "AND"}}}
	searched := model.FilterPayload{FlatFilters: []model.Filter{{Field: "name", Operator: "contains", Value: "Row 0001", OperatorBetween: "AND"}}}
	sorted := func(field, direction string) model.FilterPayload {
		return model.FilterPayload{Sort: []model.SortParam{{Field: field, Direction: direction}}}
	}

	lastPage := model.FilterPayload{Page: (rows + perfPageSize - 1) / perfPageSize}

	checks := []struct {
		name   string
		budget time.Duration
		run    func() error
	}{
		{"first page", perfBudgets.page, rowsOf(invoices, model.FilterPayload{})},
		{"last page", perfBudgets.page, rowsOf(invoices, lastPage)},
		{"count", perfBudgets.page, countOf(model.FilterPayload{})},
		{"sort by a number", perfBudgets.sort, rowsOf(invoices, sorted(qty, "desc"))},
		{"sort by a calculation", perfBudgets.sort, rowsOf(invoices, sorted(amount, "desc"))},
		{"filter by a status", perfBudgets.filter, rowsOf(invoices, paid)},
		{"filter by a calculation", perfBudgets.filter, rowsOf(invoices, large)},
		{"search by name", perfBudgets.search, rowsOf(invoices, searched)},
		{"footer totals", perfBudgets.footer, footerOf(model.FilterPayload{})},
		{"footer totals filtered", perfBudgets.footerFiltered, footerOf(large)},
		{"footer after a write", perfBudgets.footer, footerAfterWrite},
		{"link picker search", perfBudgets.picker, rowsOf(customers, searched)},
	}

	for _, c := range checks {
		median, err := perfMedian(c.run)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)

			continue
		}

		t.Logf("%-24s %8s (budget %s, %d rows)", c.name, median.Round(time.Millisecond), c.budget, rows)

		if median > c.budget {
			t.Errorf("%s took %s over %d rows, budget %s", c.name, median.Round(time.Millisecond), rows, c.budget)
		}
	}
}

// perfMedian runs fn once to warm the caches, then perfRuns times, and returns
// the middle time.
func perfMedian(fn func() error) (time.Duration, error) {
	if err := fn(); err != nil {
		return 0, err
	}

	times := make([]time.Duration, perfRuns)
	for i := range times {
		start := time.Now()
		if err := fn(); err != nil {
			return 0, err
		}

		times[i] = time.Since(start)
	}

	slices.Sort(times)

	return times[len(times)/2], nil
}

// perfSeed fills a table with rows by SQL in batches, as an import would, since
// creating a million rows through the app would take hours. With valueColumns
// a row also gets, in that order, a quantity, a price, a status and the amount
// the first two make.
func perfSeed(t *testing.T, s *realtimeScene, database *sql.DB, tableID string, rows int, valueColumns []string) {
	t.Helper()

	table, err := s.a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	columns := []string{"id", "name", "created_at", "updated_at", "created_by"}
	columns = append(columns, valueColumns...)
	prefix := "INSERT INTO `" + table + "` (`" + strings.Join(columns, "`,`") + "`) VALUES "
	marks := "(" + strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",") + ")"
	statuses := []string{"Open", "Paid", "Late", "Cancelled"}
	now := time.Now().Unix()

	const batch = 1000
	for from := 1; from <= rows; from += batch {
		to := min(from+batch-1, rows)
		var args []any
		var values []string
		for n := from; n <= to; n++ {
			args = append(args, model.NewID(), fmt.Sprintf("Row %06d", n), now-int64(rows-n), now, s.boss.ID)
			if len(valueColumns) > 0 {
				q, p := 1+n*7%20, 5+float64(n*131%49500)/100
				args = append(args, strconv.Itoa(q), strconv.FormatFloat(p, 'f', 2, 64), statuses[n%len(statuses)], strconv.FormatFloat(float64(q)*p, 'f', -1, 64))
			}

			values = append(values, marks)
		}

		if _, err := database.Exec(prefix+strings.Join(values, ","), args...); err != nil {
			t.Fatalf("seed rows %d-%d: %v", from, to, err)
		}
	}
}
