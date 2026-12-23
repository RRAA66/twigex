// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

const (
	perfDefaultRows = 20000
	perfPageSize    = 100
	perfRuns        = 5
)

// perfBudgets are the targets of PERF-PLAN for a grid over 1M rows. A run is
// judged by its median, so one slow outlier does not fail it.
var perfBudgets = struct {
	page, sort, filter, search, footer, footerFiltered, picker, exportStart, exportEnd time.Duration
}{
	page:           300 * time.Millisecond,
	sort:           300 * time.Millisecond,
	filter:         300 * time.Millisecond,
	search:         300 * time.Millisecond,
	footer:         100 * time.Millisecond,
	footerFiltered: 300 * time.Millisecond,
	picker:         200 * time.Millisecond,
	exportStart:    time.Second,
	exportEnd:      30 * time.Second,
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
	a.Store.Jobs = sqlstore.NewJobsRepository(database)
	t.Chdir(t.TempDir())
	a.Server.License = &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{WorkspaceRoles: boolPtr(true)},
	}
	ctx := context.Background()

	s := &realtimeScene{t: t, a: a, db: database}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	s.clerk = createRealUser(t, a, "clerk", model.SystemUserRoleId)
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
	customer := s.field(invoices, "link", customers, "Customer", nil)
	doc := s.field(invoices, "file", "", "Doc", nil)
	backLink := s.linkBack(customers, invoices)
	spend := s.field(customers, "calculations", "", "Spend", rollupOver(invoices, backLink, amount, "SUM"))
	bought := s.field(customers, "calculations", "", "Invoices", rollupOver(invoices, backLink, "", "COUNT"))
	average := s.field(customers, "calculations", "", "Average", &model.FormulaSpec{Type: "expression", Source: "[" + spend + "] / [" + bought + "]"})
	credit := s.field(customers, "decimal", "", "Credit", nil)
	customerCredit := s.field(invoices, "calculations", "", "Customer credit", lookupOf(customers, customer, credit))

	started := time.Now()
	invoiceIDs := perfSeed(t, s, database, invoices, rows, []string{qty, price, status, amount})
	customerIDs := perfSeed(t, s, database, customers, max(rows/perfInvoicesPerCustomer, 100), nil)
	perfLink(t, s, database, invoices, customer, invoiceIDs, customerIDs)
	perfLookUp(t, s, database, invoices, customerCredit, customers, credit, invoiceIDs[0])
	assigned := perfAssign(t, s, database, invoices, rows, s.clerk.ID)
	perfAttach(t, s, database, invoices, doc, invoiceIDs)
	t.Logf("seeded %d invoices, %d customers and their links in %s; the clerk has %d invoices", rows, len(customerIDs), time.Since(started).Round(time.Second), assigned)

	s.a.WorkspaceRoles = perfClerkRoles{table: invoices}
	s.addMember(s.clerk, "clerk")
	if _, err := database.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, 'clerk', 'Clerk', '', '', 0, 0, 0)", model.NewID(), s.ws); err != nil {
		t.Fatalf("clerk role: %v", err)
	}

	if seen, appErr := a.GetFilteredTableCount(ctx, s.ws, invoices, "", model.FilterPayload{}, s.clerk); appErr != nil || seen != assigned {
		t.Fatalf("the clerk sees %d invoices (%v), want the %d assigned", seen, appErr, assigned)
	}

	clock, appErr := a.CreateProjectWorkspace(s.boss.ID, "Clock", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	shop := s.ws
	s.ws = clock.ID
	visits := s.table("Visits")
	fee := s.field(visits, "decimal", "", "Fee", nil)
	s.field(visits, "calculations", "", "This year", &model.FormulaSpec{Type: "expression", Source: "YEAR(TODAY()) * 0 + [" + fee + "]"})
	perfCopy(t, s, database, invoices, visits, price, fee)
	s.ws = shop

	started = time.Now()
	if err := a.storeRollups(ctx); err != nil {
		t.Fatalf("store the rollups: %v", err)
	}

	a.rollupsStored.Store(true)
	t.Logf("stored the rollups of %d customers over %d invoices in %s", len(customerIDs), rows, time.Since(started).Round(time.Millisecond))

	started = time.Now()
	a.keepClockCalculations(ctx, a.countTableRows(ctx), time.Now(), clockStoredFrom, clockReadBelow)
	a.keepTableTotalsOnce(ctx, time.Now())
	var kept int
	if err := database.QueryRow("SELECT COUNT(*) FROM workspace_table_stats WHERE totals_state = 'ready'").Scan(&kept); err != nil {
		t.Fatalf("kept totals: %v", err)
	}

	t.Logf("counted the rows, stored the clock calculations and built the kept totals of %d tables in %s", kept, time.Since(started).Round(time.Millisecond))

	view := func(filters model.FilterPayload) model.FilterPayload {
		filters.Limit = perfPageSize

		return filters
	}

	rowsFor := func(user model.User, workspaceID, table string, filters model.FilterPayload) func() error {
		return func() error {
			data, appErr := a.GetFilteredTableData(ctx, workspaceID, table, "", view(filters), user, false)
			if appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			if len(data.DataBase) == 0 {
				return fmt.Errorf("no rows came back, so the budget would prove nothing")
			}

			return nil
		}
	}

	rowsOf := func(table string, filters model.FilterPayload) func() error {
		return rowsFor(s.boss, s.ws, table, filters)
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

	footerFor := func(user model.User, workspaceID, table string, filters model.FilterPayload) func() error {
		return func() error {
			_, appErr := a.GetFilteredTableFooter(ctx, workspaceID, table, "", filters, user)
			if appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			return nil
		}
	}

	footerOf := func(filters model.FilterPayload) func() error {
		return footerFor(s.boss, s.ws, invoices, filters)
	}

	afterWrite := func(tableIDs []string, fn func() error) func() error {
		return func() error {
			a.footers.tableWritten(tableIDs...)

			return fn()
		}
	}

	var exportJobs []string
	startExport := func() error {
		jobID, appErr := a.StartTaskExport(ctx, []string{shop}, s.boss, model.FilterPayload{}, "UTC", "24h", nil)
		if appErr != nil {
			return fmt.Errorf("%s", appErr.ID)
		}

		if jobID == "" && rows > taskExportDirectRows {
			return fmt.Errorf("an export of %d rows queued no job", rows)
		}

		exportJobs = append(exportJobs, jobID)

		return nil
	}

	exportJob := func() error {
		if len(exportJobs) == 0 || exportJobs[0] == "" {
			return startExport()
		}

		job, err := a.Store.Jobs.Get(exportJobs[0])
		if err != nil {
			return err
		}

		exportJobs = exportJobs[1:]

		return taskExportJob{a}.Run(ctx, job)
	}

	edits := 0
	editThen := func(ids []string, field string, fn func() error) func() error {
		return func() error {
			edits++
			id := ids[edits*7919%len(ids)]
			if _, appErr := a.UpdateWorkspaceTask(ctx, s.ws, invoices, id, field, strconv.Itoa(1+edits%20), s.boss, "", false); appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			return fn()
		}
	}

	export := func(toTheEnd bool) func() error {
		return func() error {
			prepared, appErr := a.PrepareTaskExport(ctx, []string{shop}, s.boss, model.FilterPayload{}, "UTC", "24h", nil)
			if appErr != nil {
				return fmt.Errorf("%s", appErr.ID)
			}

			exportCtx, cancel := context.WithCancel(ctx)
			defer cancel()

			w := &firstByteWriter{stop: !toTheEnd, cancel: cancel}
			err := prepared.WriteCSV(exportCtx, w, func() {})
			if w.written == 0 {
				return fmt.Errorf("nothing was written: %v", err)
			}

			if toTheEnd && err != nil {
				return err
			}

			return nil
		}
	}

	paid := model.FilterPayload{FlatFilters: []model.Filter{{Field: status, Operator: "is", Value: "Paid", OperatorBetween: "AND"}}}
	large := model.FilterPayload{FlatFilters: []model.Filter{{Field: amount, Operator: "greater_than", Value: "5000", OperatorBetween: "AND"}}}
	searched := model.FilterPayload{FlatFilters: []model.Filter{{Field: "name", Operator: "contains", Value: "Row 0001", OperatorBetween: "AND"}}}
	sorted := func(field, direction string) model.FilterPayload {
		return model.FilterPayload{Sort: []model.SortParam{{Field: field, Direction: direction}}}
	}

	withFile := model.FilterPayload{FlatFilters: []model.Filter{{Field: doc, Operator: "is_set", OperatorBetween: "AND"}}}
	withoutFile := model.FilterPayload{FlatFilters: []model.Filter{{Field: doc, Operator: "is_not_set", OperatorBetween: "AND"}}}

	lastPage := model.FilterPayload{Page: (rows + perfPageSize - 1) / perfPageSize}

	checks := []struct {
		name   string
		budget time.Duration
		runs   int
		run    func() error
	}{
		{"first page", perfBudgets.page, perfRuns, rowsOf(invoices, model.FilterPayload{})},
		{"last page", perfBudgets.page, perfRuns, rowsOf(invoices, lastPage)},
		{"count", perfBudgets.page, perfRuns, countOf(model.FilterPayload{})},
		{"sort by a number", perfBudgets.sort, perfRuns, rowsOf(invoices, sorted(qty, "desc"))},
		{"sort by a calculation", perfBudgets.sort, perfRuns, rowsOf(invoices, sorted(amount, "desc"))},
		{"sort by name", perfBudgets.sort, perfRuns, rowsOf(invoices, sorted("name", "desc"))},
		{"filter by a status", perfBudgets.filter, perfRuns, rowsOf(invoices, paid)},
		{"filter by a calculation", perfBudgets.filter, perfRuns, rowsOf(invoices, large)},
		{"filter by a file", perfBudgets.filter, perfRuns, rowsOf(invoices, withFile)},
		{"filter by no file", perfBudgets.filter, perfRuns, rowsOf(invoices, withoutFile)},
		{"sort by a file", perfBudgets.sort, perfRuns, rowsOf(invoices, sorted(doc, "desc"))},
		{"search by name", perfBudgets.search, perfRuns, rowsOf(invoices, searched)},
		{"footer totals", perfBudgets.footer, perfRuns, footerOf(model.FilterPayload{})},
		{"footer totals filtered", perfBudgets.footerFiltered, perfRuns, afterWrite([]string{invoices}, footerOf(large))},
		{"footer after a write", perfBudgets.footer, perfRuns, afterWrite([]string{invoices}, footerOf(model.FilterPayload{}))},
		{"edit and footer", perfBudgets.footerFiltered, perfRuns, editThen(invoiceIDs, qty, footerOf(model.FilterPayload{}))},
		{"link picker search", perfBudgets.picker, perfRuns, rowsOf(customers, searched)},
		{"customers first page", perfBudgets.page, perfRuns, rowsOf(customers, model.FilterPayload{})},
		{"customers footer", perfBudgets.footerFiltered, perfRuns, afterWrite([]string{invoices, customers}, footerFor(s.boss, s.ws, customers, model.FilterPayload{}))},
		{"customers sort by a rollup", perfBudgets.sort, perfRuns, rowsOf(customers, sorted(spend, "desc"))},
		{"lookup sort", perfBudgets.sort, perfRuns, rowsOf(invoices, sorted(customerCredit, "desc"))},
		{"edit and customers footer", perfBudgets.footerFiltered, perfRuns, editThen(invoiceIDs, qty, footerFor(s.boss, s.ws, customers, model.FilterPayload{}))},
		{"member page", perfBudgets.page, perfRuns, rowsFor(s.clerk, s.ws, invoices, model.FilterPayload{})},
		{"member sort by a calculation", perfBudgets.sort, perfRuns, rowsFor(s.clerk, s.ws, invoices, sorted(amount, "desc"))},
		{"member footer", perfBudgets.footerFiltered, perfRuns, afterWrite([]string{invoices}, footerFor(s.clerk, s.ws, invoices, model.FilterPayload{}))},
		{"member sort over rollups", perfBudgets.sort, perfRuns, rowsFor(s.clerk, s.ws, customers, sorted(average, "desc"))},
		{"member customers footer", perfBudgets.footerFiltered, perfRuns, afterWrite([]string{invoices, customers}, footerFor(s.clerk, s.ws, customers, model.FilterPayload{}))},
		{"footer with TODAY()", perfBudgets.footerFiltered, perfRuns, footerFor(s.boss, clock.ID, visits, model.FilterPayload{})},
		{"export first byte", perfBudgets.exportStart, perfRuns, export(false)},
		{"export to the end", perfBudgets.exportEnd, 2, export(true)},
		{"export answer", perfBudgets.exportStart, perfRuns, startExport},
		{"export job to the end", perfBudgets.exportEnd, 2, exportJob},
	}

	for _, c := range checks {
		median, err := perfMedian(c.run, c.runs)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)

			continue
		}

		t.Logf("%-30s %8s (budget %s, %d rows)", c.name, median.Round(time.Millisecond), c.budget, rows)

		if median > c.budget {
			t.Errorf("%s took %s over %d rows, budget %s", c.name, median.Round(time.Millisecond), rows, c.budget)
		}
	}
}

// perfInvoicesPerCustomer is how many invoices link to each customer.
const perfInvoicesPerCustomer = 500

// perfClerkRows is about how many invoices are assigned to the clerk, whose
// role shows only those.
const perfClerkRows = 2000

type perfClerkRoles struct{ table string }

func (r perfClerkRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if !slices.ContainsFunc(in.Roles, func(role model.ProjectWorkspaceRole) bool { return role.Name == "clerk" }) {
		return openAccess{}
	}

	return perfClerkAccess{table: r.table}
}

type perfClerkAccess struct {
	openAccess
	table string
}

func (a perfClerkAccess) RowScopes(tableID string) []model.RowScope {
	if tableID != a.table {
		return nil
	}

	return []model.RowScope{{OwnerColumn: "assignee"}}
}

// firstByteWriter takes what an export writes; with stop it cancels the
// export once the first bytes are written.
type firstByteWriter struct {
	written int
	stop    bool
	cancel  func()
}

func (w *firstByteWriter) Write(p []byte) (int, error) {
	w.written += len(p)
	if w.stop {
		w.cancel()
	}

	return len(p), nil
}

// perfMedian runs fn once to warm the caches, then runs times, and returns
// the middle time.
func perfMedian(fn func() error, runs int) (time.Duration, error) {
	if err := fn(); err != nil {
		return 0, err
	}

	times := make([]time.Duration, runs)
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
func perfSeed(t *testing.T, s *realtimeScene, database *sql.DB, tableID string, rows int, valueColumns []string) []string {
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

	ids := make([]string, 0, rows)
	const batch = 1000
	for from := 1; from <= rows; from += batch {
		to := min(from+batch-1, rows)
		var args []any
		var values []string
		for n := from; n <= to; n++ {
			id := model.NewID()
			ids = append(ids, id)
			args = append(args, id, fmt.Sprintf("Row %06d", n), now-int64(rows-n), now, s.boss.ID)
			if len(valueColumns) > 0 {
				q, p := 1+n*7%20, 5+float64(n*131%49500)/100
				args = append(args, strconv.Itoa(q), strconv.FormatFloat(p, 'f', 2, 64), statuses[n%len(statuses)], jsNumber(roundDecimals(float64(q)*p, 2, math.Round)))
			}

			values = append(values, marks)
		}

		if _, err := database.Exec(prefix+strings.Join(values, ","), args...); err != nil {
			t.Fatalf("seed rows %d-%d: %v", from, to, err)
		}
	}

	return ids
}

// perfAttachEvery is how many invoices there are to each one with a file.
const perfAttachEvery = 100

// perfAttach gives every perfAttachEvery-th row of tableID a file in field,
// by SQL, as an upload would record it.
func perfAttach(t *testing.T, s *realtimeScene, database *sql.DB, tableID, field string, ids []string) {
	t.Helper()

	var fieldID string
	if err := database.QueryRow("SELECT id FROM workspace_fields WHERE table_id = ? AND field_name = ?", tableID, field).Scan(&fieldID); err != nil {
		t.Fatalf("file field: %v", err)
	}

	const batch = 1000
	var args []any
	var values []string
	flush := func() {
		if len(values) == 0 {
			return
		}

		if _, err := database.Exec("INSERT INTO workspace_attachments (id, workspace_id, table_id, field_id, task_id, user_id, name, size, mime_type, width, height, created_at, updated_at, deleted_at) VALUES "+
			strings.Join(values, ","), args...); err != nil {
			t.Fatalf("attachments: %v", err)
		}

		args, values = nil, nil
	}

	for n := 0; n < len(ids); n += perfAttachEvery {
		args = append(args, model.NewID(), s.ws, tableID, fieldID, ids[n], s.boss.ID, fmt.Sprintf("file %06d.pdf", n), 1, "application/pdf", 0, 0, 1, 1, 0)
		values = append(values, "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
		if len(values) == batch {
			flush()
		}
	}

	flush()
}

// perfLink links each row of tableID through field to one of parents in
// turn, both ways, by SQL. It copies how the app writes a link from one it
// makes itself.
func perfLink(t *testing.T, s *realtimeScene, database *sql.DB, tableID, field string, ids, parents []string) {
	t.Helper()

	if _, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, tableID, ids[0], field, []string{parents[0]}, nil, s.boss, false); appErr != nil {
		t.Fatalf("first link: %v", appErr)
	}

	var junctions []string
	rows, err := database.Query("SELECT name FROM workspace_tables WHERE workspace_id = ? AND linked = 1 AND single_select = 0", s.ws)
	if err != nil {
		t.Fatalf("link tables: %v", err)
	}

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("link table: %v", err)
		}

		junctions = append(junctions, name)
	}

	rows.Close()

	for _, junction := range junctions {
		var tableCol, parentCol string
		forward := true
		err := database.QueryRow("SELECT table_id, parent_table_id FROM `"+junction+"` WHERE table_item_id = ?", ids[0]).Scan(&tableCol, &parentCol)
		if err == sql.ErrNoRows {
			forward = false
			err = database.QueryRow("SELECT table_id, parent_table_id FROM `"+junction+"` WHERE table_item_id = ?", parents[0]).Scan(&tableCol, &parentCol)
		}

		if err != nil {
			t.Fatalf("link of %s: %v", junction, err)
		}

		if _, err := database.Exec("DELETE FROM `" + junction + "`"); err != nil {
			t.Fatalf("clear %s: %v", junction, err)
		}

		const batch = 1000
		for from := 0; from < len(ids); from += batch {
			var args []any
			var values []string
			for i := from; i < min(from+batch, len(ids)); i++ {
				child, parent := ids[i], parents[i%len(parents)]
				if !forward {
					child, parent = parent, child
				}

				args = append(args, model.NewID(), tableCol, child, parentCol, parent)
				values = append(values, "(?,?,?,?,?)")
			}

			if _, err := database.Exec("INSERT INTO `"+junction+"` (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES "+strings.Join(values, ","), args...); err != nil {
				t.Fatalf("links of %s: %v", junction, err)
			}
		}
	}
}

// perfLookUp has each row of tableID store, in its lookup field, the source
// field of the row its link picks, as a save would, and gives the linked
// rows of parentTableID a credit first.
func perfLookUp(t *testing.T, s *realtimeScene, database *sql.DB, tableID, field, parentTableID, source, firstID string) {
	t.Helper()

	table, err := s.a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	parent, err := s.a.Store.Workspace.GetTableName(parentTableID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	if _, err := database.Exec("UPDATE `" + parent + "` SET `" + source + "` = (CRC32(id) % 100000) / 100"); err != nil {
		t.Fatalf("credits: %v", err)
	}

	rows, err := database.Query("SELECT name FROM workspace_tables WHERE workspace_id = ? AND linked = 1 AND single_select = 0", s.ws)
	if err != nil {
		t.Fatalf("link tables: %v", err)
	}

	var junctions []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("link table: %v", err)
		}

		junctions = append(junctions, name)
	}

	rows.Close()

	for _, junction := range junctions {
		var n int
		if err := database.QueryRow("SELECT COUNT(*) FROM `"+junction+"` WHERE table_item_id = ?", firstID).Scan(&n); err != nil {
			t.Fatalf("links of %s: %v", junction, err)
		}

		if n == 0 {
			continue
		}

		if _, err := database.Exec("UPDATE `" + table + "` m JOIN `" + junction + "` j ON j.table_item_id = m.id JOIN `" + parent +
			"` p ON p.id = j.parent_table_item_id SET m.`" + field + "` = CAST(p.`" + source + "` AS CHAR)"); err != nil {
			t.Fatalf("lookups: %v", err)
		}

		return
	}

	t.Fatalf("no link of %s", firstID)
}

// perfAssign assigns about perfClerkRows rows of tableID to userID, spread
// over the table, and says how many.
func perfAssign(t *testing.T, s *realtimeScene, database *sql.DB, tableID string, rows int, userID string) int {
	t.Helper()

	table, err := s.a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	result, err := database.Exec("UPDATE `"+table+"` SET assignee = ? WHERE MOD(created_at, ?) = 0", userID, max(rows/perfClerkRows, 1))
	if err != nil {
		t.Fatalf("assign: %v", err)
	}

	n, _ := result.RowsAffected()

	return int(n)
}

// perfCopy fills toID with a row for each row of fromID, its from column
// copied into its to column.
func perfCopy(t *testing.T, s *realtimeScene, database *sql.DB, fromID, toID, from, to string) {
	t.Helper()

	source, err := s.a.Store.Workspace.GetTableName(fromID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	target, err := s.a.Store.Workspace.GetTableName(toID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	query := fmt.Sprintf("INSERT INTO `%s` (id, name, created_at, updated_at, created_by, `%s`) SELECT UUID(), name, created_at, updated_at, created_by, `%s` FROM `%s`", target, to, from, source)
	if _, err := database.Exec(query); err != nil {
		t.Fatalf("copy rows: %v", err)
	}
}

// The startup jobs that give a table made before them its typed columns and
// grid indexes must not stop its writes. It times them over a table of
// TWIGEX_PERF_ROWS rows whose new columns and indexes are dropped first, and
// the slowest write made while they run.
func TestTheStartupJobsCostOnALargeTable(t *testing.T) {
	if os.Getenv("TWIGEX_PERF") != "1" {
		t.Skip("TWIGEX_PERF=1 is not set")
	}

	rows := perfDefaultRows
	if n, err := strconv.Atoi(os.Getenv("TWIGEX_PERF_ROWS")); err == nil && n >= 1000 {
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
	customer := s.field(invoices, "link", customers, "Customer", nil)
	invoiceIDs := perfSeed(t, s, database, invoices, rows, []string{qty, price, status, amount})
	perfLink(t, s, database, invoices, customer, invoiceIDs, perfSeed(t, s, database, customers, max(rows/perfInvoicesPerCustomer, 100), nil))

	table, err := a.Store.Workspace.GetTableName(invoices)
	if err != nil {
		t.Fatal(err)
	}

	tasks, links, err := a.Store.Workspace.GetGridTables(ctx)
	if err != nil {
		t.Fatal(err)
	}

	drop := func(tableName, where string) {
		t.Helper()

		rows, err := database.Query("SELECT DISTINCT INDEX_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND "+where, tableName)
		if err != nil {
			t.Fatal(err)
		}

		var names []string
		for rows.Next() {
			var name string
			_ = rows.Scan(&name)
			names = append(names, name)
		}

		rows.Close()
		for _, name := range names {
			if _, err := database.Exec("ALTER TABLE `" + tableName + "` DROP INDEX `" + name + "`"); err != nil {
				t.Fatalf("drop %s: %v", name, err)
			}
		}
	}

	drop(table, "SEQ_IN_INDEX = 2 AND COLUMN_NAME = 'id'")
	drop(table, "COLUMN_NAME = '"+amount+"__n'")
	if _, err := database.Exec("ALTER TABLE `" + table + "` DROP COLUMN `" + amount + "__n`, DROP COLUMN `" + amount + "__p`"); err != nil {
		t.Fatal(err)
	}

	for _, link := range links {
		drop(link, "SEQ_IN_INDEX = 1 AND COLUMN_NAME = 'parent_table_item_id'")
	}

	jobs := []struct {
		name string
		run  func() error
	}{
		{"typed columns of the invoices", func() error { return a.ensureTypedColumns(ctx, invoices) }},
		{"grid indexes of the task tables", func() error {
			for _, name := range tasks {
				if err := a.Store.Workspace.EnsureGridIndexes(ctx, name, false); err != nil {
					return err
				}
			}

			return nil
		}},
		{"grid indexes of the link tables", func() error {
			for _, name := range links {
				if err := a.Store.Workspace.EnsureGridIndexes(ctx, name, true); err != nil {
					return err
				}
			}

			return nil
		}},
	}

	for _, job := range jobs {
		done := make(chan struct{})
		slowest := make(chan time.Duration)
		go func() {
			var worst time.Duration
			for i := 0; ; i++ {
				select {
				case <-done:
					slowest <- worst
					return
				case <-time.After(100 * time.Millisecond):
				}

				started := time.Now()
				if _, err := database.Exec("UPDATE `"+table+"` SET `"+qty+"` = ? WHERE id = ?", i%20, invoiceIDs[i%len(invoiceIDs)]); err != nil {
					t.Errorf("a write during %s: %v", job.name, err)
				}

				worst = max(worst, time.Since(started))
			}
		}()

		started := time.Now()
		err := job.run()
		took := time.Since(started)
		close(done)
		worst := <-slowest
		if err != nil {
			t.Errorf("%s: %v", job.name, err)
		}

		t.Logf("%-32s %8s over %d rows; slowest write meanwhile %s", job.name, took.Round(time.Millisecond), rows, worst.Round(time.Millisecond))
	}
}
