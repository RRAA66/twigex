// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/twigex/twigex/model"
)

// setupInvoiceLines builds invoices p1..p2 and items l1..l4, with an
// "invoice" field on items linking both ways to an "items" field on
// invoices. mark makes items the lines of invoices.
func setupInvoiceLines(t *testing.T, mark bool) *workspaceRepository {
	t.Helper()
	requireDB(t)
	cleanTables(t, append(slices.Clone(appSubmitTables), "workspace_tables", "workspace_relationships", "workspace_table_rules", "workspace_line_positions")...)

	createDynamicTable(t, "zz_inv", createTaskTable)
	createDynamicTable(t, "zz_items", createTaskTable)
	mustExec(t, "ALTER TABLE zz_inv ADD COLUMN net TEXT NULL")
	mustExec(t, "ALTER TABLE zz_items ADD COLUMN amount DECIMAL(20,2) NULL, ADD COLUMN number TEXT NULL")
	for _, name := range []string{"zz_items_inv", "zz_inv_items"} {
		createDynamicTable(t, name, func(w *workspaceRepository, name string) error {
			tx, err := w.Db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if err := w.createLinkTableDDLTx(tx, name); err != nil {
				return err
			}

			return tx.Commit()
		})
	}

	for _, tbl := range []struct {
		id, name, parent, second string
		linked                   bool
	}{
		{"t-inv", "zz_inv", "", "", false},
		{"t-items", "zz_items", "", "", false},
		{"l-items-inv", "zz_items_inv", "t-inv", "l-inv-items", true},
		{"l-inv-items", "zz_inv_items", "t-items", "l-items-inv", true},
	} {
		mustExec(t, `INSERT INTO workspace_tables
			(id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
			VALUES (?, 'ws', ?, '', ?, 0, ?, ?, ?, '', 0)`,
			tbl.id, tbl.name, tbl.linked, tbl.parent, tbl.linked, tbl.second)
	}
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, deleted_at)
		VALUES ('r1', 'ws', 't-items', 'l-items-inv', 'invoice', 1, 0), ('r2', 'ws', 't-inv', 'l-inv-items', 'items', 1, 0)`)

	for _, id := range []string{"p1", "p2"} {
		mustExec(t, "INSERT INTO zz_inv (id, name, created_at, deleted_at) VALUES (?, ?, 1, 0)", id, "Invoice "+id)
	}

	for i := 1; i <= 4; i++ {
		mustExec(t, "INSERT INTO zz_items (id, name, amount, created_at, deleted_at) VALUES (?, ?, ?, ?, 0)", fmt.Sprintf("l%d", i), fmt.Sprintf("Item %d", i), i*10, i)
	}

	w := &workspaceRepository{Db: testDB}
	if mark {
		markItems(t, w)
	}

	return w
}

func markItems(t *testing.T, w *workspaceRepository) {
	t.Helper()
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice"})
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
}

func linkLine(w *workspaceRepository, line string, add, remove []string) error {
	_, err := w.ChangeTaskLinks(context.Background(), "ws", "t-items", line, "invoice", add, remove, "")
	return err
}

// placesOf lists a parent's lines in their places, as "line@position".
func placesOf(t *testing.T, parent string) []string {
	t.Helper()
	rows, err := testDB.Query("SELECT row_id, position FROM workspace_line_positions WHERE parent_id = ? ORDER BY position", parent)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var got []string
	for rows.Next() {
		var id string
		var pos int
		if err := rows.Scan(&id, &pos); err != nil {
			t.Fatal(err)
		}

		got = append(got, fmt.Sprintf("%s@%d", id, pos))
	}

	return got
}

func TestALineLinkedToItsParentTakesTheNextPlace(t *testing.T) {
	w := setupInvoiceLines(t, true)

	for _, line := range []string{"l3", "l1", "l2"} {
		if err := linkLine(w, line, []string{"p1"}, nil); err != nil {
			t.Fatalf("link %s: %v", line, err)
		}
	}

	if got, want := placesOf(t, "p1"), []string{"l3@1", "l1@2", "l2@3"}; !slices.Equal(got, want) {
		t.Errorf("places %v, want %v", got, want)
	}
}

func TestALineAddedFromItsParentsSideIsPlacedToo(t *testing.T) {
	w := setupInvoiceLines(t, true)

	if _, err := w.ChangeTaskLinks(context.Background(), "ws", "t-inv", "p1", "items", []string{"l2", "l4"}, nil, ""); err != nil {
		t.Fatalf("link from the parent: %v", err)
	}

	if got, want := placesOf(t, "p1"), []string{"l2@1", "l4@2"}; !slices.Equal(got, want) {
		t.Errorf("places %v, want %v", got, want)
	}
}

func TestALineCannotMoveToAnotherParentOrLeaveItsOwn(t *testing.T) {
	w := setupInvoiceLines(t, true)
	if err := linkLine(w, "l1", []string{"p1"}, nil); err != nil {
		t.Fatalf("link: %v", err)
	}

	for name, change := range map[string]func() error{
		"moved from the line": func() error { return linkLine(w, "l1", []string{"p2"}, []string{"p1"}) },
		"second parent":       func() error { return linkLine(w, "l1", []string{"p2"}, nil) },
		"unlinked":            func() error { return linkLine(w, "l1", nil, []string{"p1"}) },
		"taken by other parent": func() error {
			_, err := w.ChangeTaskLinks(context.Background(), "ws", "t-inv", "p2", "items", []string{"l1"}, nil, "")
			return err
		},
		"dropped by its parent": func() error {
			_, err := w.ChangeTaskLinks(context.Background(), "ws", "t-inv", "p1", "items", nil, []string{"l1"}, "")
			return err
		},
	} {
		if err := change(); !errors.Is(err, model.ErrLineParentFixed) {
			t.Errorf("%s: err %v, want ErrLineParentFixed", name, err)
		}
	}

	if got := linksOfLine(t, "l1"); !slices.Equal(got, []string{"p1"}) {
		t.Errorf("l1 links %v, want only p1", got)
	}

	if err := linkLine(w, "l2", []string{"p1", "p2"}, nil); !errors.Is(err, model.ErrLineParentFixed) {
		t.Errorf("a new line given two parents: err %v, want ErrLineParentFixed", err)
	}
}

func TestAnUnmarkedTableLinksAsBefore(t *testing.T) {
	w := setupInvoiceLines(t, false)

	if err := linkLine(w, "l1", []string{"p1"}, nil); err != nil {
		t.Fatalf("link: %v", err)
	}

	if err := linkLine(w, "l1", []string{"p2"}, []string{"p1"}); err != nil {
		t.Fatalf("move: %v", err)
	}

	if got := linksOfLine(t, "l1"); !slices.Equal(got, []string{"p2"}) {
		t.Errorf("l1 links %v, want p2", got)
	}

	var places int
	mustScan(t, "SELECT COUNT(*) FROM workspace_line_positions", &places)
	if places != 0 {
		t.Errorf("%d places written for a table that holds no lines", places)
	}
}

func linksOfLine(t *testing.T, line string) []string {
	t.Helper()
	ids, err := (&workspaceRepository{Db: testDB}).queryIDs(context.Background(), "SELECT parent_table_item_id FROM zz_items_inv WHERE table_item_id = ? ORDER BY parent_table_item_id", line)
	if err != nil {
		t.Fatal(err)
	}

	return ids
}

func mustScan(t *testing.T, query string, dest ...any) {
	t.Helper()
	if err := testDB.QueryRow(query).Scan(dest...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func TestAnAppSubmissionPlacesItsLinesInTheOrderSent(t *testing.T) {
	w := setupInvoiceLines(t, true)
	session := model.WorkspaceAppSession{ID: "s1", AppID: "app", SubmittedBy: "u1", SubmittedAt: 100}
	write := model.AppSessionWrite{
		Session: session,
		Rows:    []model.AppRowWrite{{ID: "p9", WorkspaceID: "ws", TableID: "t-inv", TableName: "zz_inv", CreatedAt: 100, Values: map[string]any{"name": "New"}}},
	}

	for _, id := range []string{"n3", "n1", "n2"} {
		write.Rows = append(write.Rows, model.AppRowWrite{
			ID: id, WorkspaceID: "ws", TableID: "t-items", TableName: "zz_items", CreatedAt: 100,
			Values: map[string]any{"name": id}, Links: map[string][]string{"invoice": {"p9"}},
		})
		write.Submissions = append(write.Submissions, model.WorkspaceAppSubmission{ID: "sub-" + id, SessionID: "s1", AppID: "app", SectionID: "lines", TaskID: id, ParentTaskID: "p9", SubmittedAt: 100})
	}

	if err := w.CreateAppSession(context.Background(), write); err != nil {
		t.Fatalf("CreateAppSession: %v", err)
	}

	if got, want := placesOf(t, "p9"), []string{"n3@1", "n1@2", "n2@3"}; !slices.Equal(got, want) {
		t.Errorf("places %v, want %v", got, want)
	}

	subs, err := w.GetAppSessionsSubmissions(context.Background(), "app", []string{"s1"})
	if err != nil {
		t.Fatalf("GetAppSessionsSubmissions: %v", err)
	}

	var order []string
	for _, s := range subs {
		order = append(order, s.TaskID)
	}

	if want := []string{"n3", "n1", "n2"}; !slices.Equal(order, want) {
		t.Errorf("submissions read %v, want the lines in their places %v", order, want)
	}
}

func TestAParentShowsItsLinesInTheirPlaces(t *testing.T) {
	w := setupInvoiceLines(t, true)
	for _, line := range []string{"l4", "l2", "l3"} {
		if err := linkLine(w, line, []string{"p1"}, nil); err != nil {
			t.Fatalf("link %s: %v", line, err)
		}
	}

	links, err := w.GetLinkedIDsBatch(context.Background(), "l-inv-items", []string{"p1"})
	if err != nil {
		t.Fatalf("GetLinkedIDsBatch: %v", err)
	}

	var got []string
	for _, item := range links["p1"] {
		got = append(got, item.ID)
	}

	if want := []string{"l4", "l2", "l3"}; !slices.Equal(got, want) {
		t.Errorf("p1 shows %v, want %v", got, want)
	}
}

func TestDeletingAParentDeletesItsLines(t *testing.T) {
	w := setupInvoiceLines(t, true)
	for _, line := range []string{"l1", "l2"} {
		if err := linkLine(w, line, []string{"p1"}, nil); err != nil {
			t.Fatalf("link: %v", err)
		}
	}

	if err := linkLine(w, "l3", []string{"p2"}, nil); err != nil {
		t.Fatalf("link: %v", err)
	}

	lines, err := w.GetLinesOf(context.Background(), "t-inv", []string{"p1"})
	if err != nil {
		t.Fatalf("GetLinesOf: %v", err)
	}

	if len(lines) != 1 || lines[0].TableName != "zz_items" || !slices.Equal(lines[0].TaskIDs, []string{"l1", "l2"}) {
		t.Fatalf("lines of p1 %+v, want zz_items l1, l2", lines)
	}

	if _, err := w.DeleteTaskTx(context.Background(), "t-inv", "zz_inv", "", false, []string{"p1"}, nil, lines...); err != nil {
		t.Fatalf("DeleteTaskTx: %v", err)
	}

	var live []string
	live, err = w.queryIDs(context.Background(), "SELECT id FROM zz_items WHERE deleted_at IS NULL OR deleted_at = 0 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"l3", "l4"}; !slices.Equal(live, want) {
		t.Errorf("live items %v, want %v", live, want)
	}
}

func TestGetSubtasksOfGivesTheLiveSubtasksAtEveryDepth(t *testing.T) {
	w := setupInvoiceLines(t, true)
	mustExec(t, "UPDATE zz_items SET parent_task_id = 'l1' WHERE id = 'l2'")
	mustExec(t, "UPDATE zz_items SET parent_task_id = 'l2' WHERE id = 'l3'")
	mustExec(t, "UPDATE zz_items SET parent_task_id = 'l1', deleted_at = 5 WHERE id = 'l4'")

	got, err := w.GetSubtasksOf(context.Background(), "zz_items", []string{"l1"})
	if err != nil {
		t.Fatalf("GetSubtasksOf: %v", err)
	}

	slices.Sort(got)
	if want := []string{"l2", "l3"}; !slices.Equal(got, want) {
		t.Errorf("subtasks of l1 %v, want %v", got, want)
	}
}

func TestGetBackLinkFieldGivesTheOtherTablesFieldOfALinkBothWays(t *testing.T) {
	w := setupInvoiceLines(t, false)

	field, err := w.GetBackLinkField(context.Background(), "ws", "l-items-inv")
	if err != nil || field != "items" {
		t.Errorf("back-link of items' invoice = %q, %v; want invoices' items", field, err)
	}
}

func TestDeletingAParentDeletesItsLinesWhenAnotherLinesTableHasNone(t *testing.T) {
	w := setupInvoiceLines(t, true)
	createDynamicTable(t, "zz_pay", createTaskTable)
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-a-pay', 'ws', 'zz_pay', '', 0, 0, '', 0, '', '', 0)`)
	mustExec(t, `INSERT INTO workspace_table_rules (table_id, workspace_id, lines_of_table_id) VALUES ('t-a-pay', 'ws', 't-inv')`)

	for _, line := range []string{"l1", "l2"} {
		if err := linkLine(w, line, []string{"p1"}, nil); err != nil {
			t.Fatalf("link: %v", err)
		}
	}

	lines, err := w.GetLinesOf(context.Background(), "t-inv", []string{"p1"})
	if err != nil {
		t.Fatalf("GetLinesOf: %v", err)
	}

	if len(lines) != 1 || lines[0].TableName != "zz_items" || !slices.Equal(lines[0].TaskIDs, []string{"l1", "l2"}) {
		t.Fatalf("lines of p1 %+v, want zz_items l1, l2", lines)
	}

	if _, err := w.DeleteTaskTx(context.Background(), "t-inv", "zz_inv", "", false, []string{"p1"}, nil, lines...); err != nil {
		t.Fatalf("DeleteTaskTx: %v", err)
	}

	live, err := w.queryIDs(context.Background(), "SELECT id FROM zz_items WHERE deleted_at IS NULL OR deleted_at = 0 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"l3", "l4"}; !slices.Equal(live, want) {
		t.Errorf("live items %v, want %v", live, want)
	}
}

func TestAConversionPlacesLinksAndTotalsAndIsSafeToRunAgain(t *testing.T) {
	w := setupInvoiceLines(t, false)
	mustExec(t, "INSERT INTO zz_items_inv (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES ('j1', 't-items', 'l1', 'l-items-inv', 'p1')")

	q := model.LinesQuery{
		TableID: "t-items", TableName: "zz_items", ParentTableID: "t-inv", ParentTableName: "zz_inv",
		LinkTableID: "l-items-inv", LinkTableName: "zz_items_inv", SourceFields: []string{"amount"}, TargetFields: []string{"net"},
	}

	snap, err := w.ReadLinesSnapshot(context.Background(), q)
	if err != nil {
		t.Fatalf("ReadLinesSnapshot: %v", err)
	}

	if len(snap.Lines) != 4 || snap.Lines[0].Values["amount"] != "10.00" || !slices.Equal(snap.Linked["l1"], []string{"p1"}) || len(snap.Parents) != 2 {
		t.Fatalf("snapshot %+v", snap)
	}

	write := model.LinesConversionWrite{
		Query:     q,
		Positions: []model.LinePosition{{RowID: "l1", TableID: "t-items", ParentID: "p1", Position: 1}, {RowID: "l2", TableID: "t-items", ParentID: "p1", Position: 2}},
		NewLinks:  map[string]string{"l2": "p1"},
		Totals:    map[string]map[string]string{"p1": {"net": "30"}},
		Rules:     []model.WorkspaceTableRules{{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice"}},
	}

	for range 2 {
		if err := w.ApplyLinesConversion(context.Background(), write); err != nil {
			t.Fatalf("ApplyLinesConversion: %v", err)
		}
	}

	if got, want := placesOf(t, "p1"), []string{"l1@1", "l2@2"}; !slices.Equal(got, want) {
		t.Errorf("places %v, want %v", got, want)
	}

	if got := linksOfLine(t, "l2"); !slices.Equal(got, []string{"p1"}) {
		t.Errorf("l2 links %v, want p1", got)
	}

	var undated int
	mustScan(t, "SELECT COUNT(*) FROM workspace_line_positions WHERE parent_created_at IS NULL", &undated)
	if undated != 0 {
		t.Errorf("%d converted places have no date of their parent", undated)
	}

	var back, net string
	mustScan(t, "SELECT COUNT(*) FROM zz_inv_items WHERE table_item_id = 'p1' AND parent_table_item_id = 'l2'", &back)
	mustScan(t, "SELECT net FROM zz_inv WHERE id = 'p1'", &net)
	if back != "1" || net != "30" {
		t.Errorf("reverse links %s, net %q; want 1 and 30", back, net)
	}

	rules, err := w.GetTableRules(context.Background(), []string{"t-inv"})
	if err != nil || len(rules) != 1 || rules[0].LinesOfTableID != "t-inv" {
		t.Errorf("rules %+v, %v; want items marked as lines of invoices", rules, err)
	}
}

func TestAConversionLeavesSubmittedAndCancelledDocumentsAsTheyAre(t *testing.T) {
	w := setupInvoiceLines(t, false)
	cleanTables(t, "workspace_document_states")
	t.Cleanup(func() { cleanTables(t, "workspace_document_states") })
	createDynamicTable(t, "zz_pay", createTaskTable)
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-a-pay', 'ws', 'zz_pay', '', 0, 0, '', 0, '', '', 0)`)
	mustExec(t, `INSERT INTO workspace_table_rules (table_id, workspace_id, lines_of_table_id) VALUES ('t-a-pay', 'ws', 't-inv')`)
	mustExec(t, "INSERT INTO zz_inv (id, name, created_at, deleted_at) VALUES ('p3', 'Invoice p3', 1, 0)")
	mustExec(t, `INSERT INTO workspace_document_states (row_id, table_id, state, changed_by, changed_at)
		VALUES ('p1', 't-inv', 'submitted', 'u1', 1), ('p3', 't-inv', 'cancelled', 'u1', 1)`)

	q := model.LinesQuery{
		TableID: "t-items", TableName: "zz_items", ParentTableID: "t-inv", ParentTableName: "zz_inv",
		LinkTableID: "l-items-inv", LinkTableName: "zz_items_inv", SourceFields: []string{"amount"}, TargetFields: []string{"net"},
	}

	write := model.LinesConversionWrite{
		Query: q,
		Positions: []model.LinePosition{
			{RowID: "l1", TableID: "t-items", ParentID: "p1", Position: 1},
			{RowID: "l2", TableID: "t-items", ParentID: "p2", Position: 1},
			{RowID: "l3", TableID: "t-items", ParentID: "p3", Position: 1},
		},
		NewLinks: map[string]string{"l1": "p1", "l2": "p2", "l3": "p3"},
		Totals:   map[string]map[string]string{"p1": {"net": "10"}, "p2": {"net": "20"}, "p3": {"net": "30"}},
		Rules:    []model.WorkspaceTableRules{{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice"}},
	}

	if err := w.ApplyLinesConversion(context.Background(), write); err != nil {
		t.Fatalf("ApplyLinesConversion: %v", err)
	}

	for _, closed := range []string{"p1", "p3"} {
		var net sql.NullString
		mustScan(t, "SELECT net FROM zz_inv WHERE id = '"+closed+"'", &net)
		if net.Valid || len(placesOf(t, closed)) > 0 {
			t.Errorf("closed document %s got net %q and lines %v, want neither", closed, net.String, placesOf(t, closed))
		}
	}

	if got := linksOfLine(t, "l1"); len(got) > 0 {
		t.Errorf("l1 links %v, want none to a submitted document", got)
	}

	var net string
	mustScan(t, "SELECT net FROM zz_inv WHERE id = 'p2'", &net)
	if got := placesOf(t, "p2"); net != "20" || !slices.Equal(got, []string{"l2@1"}) {
		t.Errorf("draft p2 net %q places %v, want 20 and l2@1", net, got)
	}
}

func TestEnsureAutoNumberIndexIndexesTheColumnOnce(t *testing.T) {
	w := setupInvoiceLines(t, false)

	for range 2 {
		if err := w.EnsureAutoNumberIndex(context.Background(), "zz_items", "number"); err != nil {
			t.Fatalf("EnsureAutoNumberIndex: %v", err)
		}
	}

	var indexes int
	mustScan(t, "SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'zz_items' AND COLUMN_NAME = 'number'", &indexes)
	if indexes != 1 {
		t.Errorf("%d indexes on the numbered column, want 1", indexes)
	}
}

// Numbering a table while a long read holds it gives up after the wait
// rather than queue every later query on the table behind the index, and the
// connection goes back to the pool with the server's own wait.
func TestEnsureAutoNumberIndexGivesUpBehindALongRead(t *testing.T) {
	setupInvoiceLines(t, false)
	ctx := context.Background()

	cfg, err := mysql.ParseDSN(os.Getenv("TEST_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}

	cfg.DBName = testDBName
	one, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}

	defer one.Close()
	one.SetMaxOpenConns(1)

	reader, err := testDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer reader.Rollback()
	if _, err := reader.ExecContext(ctx, "SELECT COUNT(*) FROM zz_items"); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	err = (&workspaceRepository{Db: one}).EnsureAutoNumberIndex(ctx, "zz_items", "number")

	var my *mysql.MySQLError
	if !errors.As(err, &my) || my.Number != 1205 {
		t.Fatalf("got %v, want a lock wait timeout", err)
	}

	if waited := time.Since(start); waited > 3*ddlWait*time.Second {
		t.Errorf("waited %v, want about %d s", waited, ddlWait)
	}

	var reset bool
	if err := one.QueryRowContext(ctx, "SELECT @@SESSION.lock_wait_timeout = @@GLOBAL.lock_wait_timeout").Scan(&reset); err != nil || !reset {
		t.Errorf("the pooled connection kept the short wait: %v, %v", reset, err)
	}
}

func TestGetAppLinePairsListsRepeatingTablesWithTheirFormsTable(t *testing.T) {
	requireDB(t)
	resetWorkspaceAppTables(t)
	w := &workspaceRepository{Db: testDB}

	mustExec(t, "INSERT INTO workspace_apps (id, workspace_id) VALUES ('a1', 'ws'), ('a2', 'ws'), ('a3', 'ws'), ('a4', 'ws')")
	mustExec(t, `INSERT INTO workspace_app_sections (id, app_id, table_id, workspace_id, section_type) VALUES
		('s1', 'a1', 't-inv', 'ws', 'form'), ('s2', 'a1', 't-items', 'ws', 'repeating'),
		('s3', 'a2', 't-items', '', 'list'), ('s4', 'a2', 't-other', 'ws2', 'form'), ('s5', 'a2', 't-rows', 'ws', 'repeating'),
		('s6', 'a3', 't-customers', 'ws', 'form'), ('s7', 'a3', 't-orders', 'ws', 'repeating'), ('s8', 'a4', 't-orders', 'ws', 'form')`)

	pairs, err := w.GetAppLinePairs(context.Background(), "")
	if err != nil {
		t.Fatalf("GetAppLinePairs: %v", err)
	}

	want := []model.AppLinePair{
		{AppID: "a1", WorkspaceID: "ws", TableID: "t-items", ParentTableID: "t-inv"},
		{AppID: "a3", WorkspaceID: "ws", TableID: "t-orders", ParentTableID: "t-customers", FilledAsForm: true},
	}
	if !slices.Equal(pairs, want) {
		t.Errorf("pairs %+v, want %+v", pairs, want)
	}
}

func TestSavingRulesKeepsTheRecordOfTheLastConversion(t *testing.T) {
	w := setupInvoiceLines(t, false)
	ctx := context.Background()

	converted := model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice",
		ConvertedAt: 50, Conversion: &model.LinesConvertPreview{NoParentCount: 3}}
	if err := w.SaveTableRules(ctx, converted); err != nil {
		t.Fatal(err)
	}

	if err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws"}); err != nil {
		t.Fatal(err)
	}

	rules, err := w.GetTableRules(ctx, []string{"t-items"})
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules %+v, %v", rules, err)
	}

	if r := rules[0]; r.LinesOfTableID != "" || r.ConvertedAt != 50 || r.Conversion == nil || r.Conversion.NoParentCount != 3 {
		t.Errorf("after unmarking %+v, want the conversion record kept", r)
	}
}

func TestASaveOfRulesReadBeforeAnUnmarkKeepsTheTableUnmarked(t *testing.T) {
	w := setupInvoiceLines(t, false)
	ctx := context.Background()

	marked := model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice"}
	if err := w.SaveTableRules(ctx, marked); err != nil {
		t.Fatal(err)
	}

	if err := w.UnmarkLines(ctx, marked); err != nil {
		t.Fatal(err)
	}

	stale := marked
	stale.Rules = model.TableRules{NameFrom: &model.TableNameFrom{Field: "name"}}
	if err := w.SaveTableRuleSet(ctx, stale); err != nil {
		t.Fatal(err)
	}

	rules, err := w.GetTableRules(ctx, []string{"t-items"})
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules %+v, %v", rules, err)
	}

	if r := rules[0]; r.LinesOfTableID != "" || r.LinesLinkField != "" || r.Rules.NameFrom == nil {
		t.Errorf("after a stale save %+v, want the rules saved and the table still unmarked", r)
	}
}

func TestAGridOfLinesShowsTheNewestParentsLinesFirstInTheirPlaces(t *testing.T) {
	w := setupInvoiceLines(t, true)
	ctx := context.Background()
	mustExec(t, "UPDATE zz_inv SET created_at = 2 WHERE id = 'p2'")

	for _, step := range []struct{ line, parent string }{{"l1", "p1"}, {"l4", "p2"}, {"l2", "p1"}, {"l3", "p2"}} {
		if err := linkLine(w, step.line, []string{step.parent}, nil); err != nil {
			t.Fatalf("link %s: %v", step.line, err)
		}
	}

	mustExec(t, "INSERT INTO zz_items (id, name, created_at, deleted_at) VALUES ('l5', 'Loose', 9, 0)")

	order, err := w.LinesOrderSQL(ctx, "t-items")
	if err != nil {
		t.Fatalf("LinesOrderSQL: %v", err)
	}

	rows, _, _, err := w.GetRootTasksPagedWithSubtasks(ctx, "zz_items", model.SQLFilter{}, model.SQLFilter{}, order, 100, 0, false)
	if err != nil {
		t.Fatalf("page: %v", err)
	}

	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprint(r["id"]))
	}

	if want := []string{"l4", "l3", "l1", "l2", "l5"}; !slices.Equal(got, want) {
		t.Errorf("grid order %v, want %v", got, want)
	}

	// With a view's filter and a limit on the user's rows the same order holds,
	// and a row's place in it is found the same way. A filter names the
	// table's columns without an alias.
	filter := model.SQLFilter{SQL: "(status IS NULL OR status <> ?) AND name <> ?", Args: []any{"done", "Item 3"}}
	access := model.SQLFilter{SQL: "main.name <> ?", Args: []any{"Item 1"}}
	rows, _, _, err = w.GetRootTasksPagedWithSubtasks(ctx, "zz_items", access, filter, order, 100, 0, false)
	if err != nil {
		t.Fatalf("filtered page: %v", err)
	}

	got = nil
	for _, r := range rows {
		got = append(got, fmt.Sprint(r["id"]))
	}

	if want := []string{"l4", "l2", "l5"}; !slices.Equal(got, want) {
		t.Errorf("filtered order %v, want %v", got, want)
	}

	if pos, err := w.GetBranchPosition(ctx, "zz_items", "l2", model.SQLFilter{}, model.SQLFilter{}, order); err != nil || pos != 4 {
		t.Errorf("l2 is at %d (%v), want 4", pos, err)
	}
}

func TestATableThatIsNotLinesKeepsNoLinesOrder(t *testing.T) {
	w := setupInvoiceLines(t, false)

	if order, err := w.LinesOrderSQL(context.Background(), "t-items"); err != nil || order != "" {
		t.Errorf("order %q, err %v, want none", order, err)
	}
}

func TestCountLinesGivesTheLinesAndThoseWithoutAParentAsTheyAreNow(t *testing.T) {
	w := setupInvoiceLines(t, true)
	for _, line := range []string{"l1", "l2"} {
		if err := linkLine(w, line, []string{"p1"}, nil); err != nil {
			t.Fatalf("link %s: %v", line, err)
		}
	}

	mustExec(t, "UPDATE zz_items SET deleted_at = 5 WHERE id = 'l4'")

	got, err := w.CountLines(context.Background(), "t-items")
	if err != nil {
		t.Fatalf("CountLines: %v", err)
	}

	if want := (model.LinesNow{Lines: 3, NoParent: 1}); got != want {
		t.Errorf("counted %+v, want %+v", got, want)
	}
}

func linesPageIDs(t *testing.T, w *workspaceRepository, order string, limit, offset int) []string {
	t.Helper()
	rows, _, _, err := w.GetRootTasksPagedWithSubtasks(context.Background(), "zz_items", model.SQLFilter{}, model.SQLFilter{}, order, limit, offset, false)
	if err != nil {
		t.Fatalf("page %d at %d: %v", limit, offset, err)
	}

	var ids []string
	for _, r := range rows {
		ids = append(ids, fmt.Sprint(r["id"]))
	}

	return ids
}

func TestAPageOfLinesReadFromThePlacesIsTheSameAsTheGeneralOrder(t *testing.T) {
	w := setupInvoiceLines(t, true)
	ctx := context.Background()
	mustExec(t, "UPDATE zz_inv SET created_at = 2 WHERE id = 'p2'")

	for _, step := range []struct{ line, parent string }{{"l1", "p1"}, {"l4", "p2"}, {"l2", "p1"}, {"l3", "p2"}} {
		if err := linkLine(w, step.line, []string{step.parent}, nil); err != nil {
			t.Fatalf("link %s: %v", step.line, err)
		}
	}

	mustExec(t, "INSERT INTO zz_items (id, name, created_at, deleted_at) VALUES ('l5', 'Loose', 9, 0), ('l6', 'Older loose', 8, 0)")
	mustExec(t, "UPDATE zz_items SET deleted_at = 5 WHERE id = 'l1'")

	var dated int
	mustScan(t, "SELECT COUNT(*) FROM workspace_line_positions WHERE parent_created_at IS NOT NULL", &dated)
	if dated != 4 {
		t.Fatalf("%d places carry their parent's date, want 4", dated)
	}

	order, err := w.LinesOrderSQL(ctx, "t-items")
	if err != nil {
		t.Fatal(err)
	}

	tableID, collation, ok := linesFast(order)
	if !ok {
		t.Fatal("the lines order carries no index read")
	}

	want := []string{"l4", "l3", "l2", "l5", "l6"}
	for _, size := range []int{1, 2, 3, 10} {
		var got []string
		for offset := 0; offset < 8; offset += size {
			got = append(got, linesPageIDs(t, w, order, size, offset)...)
		}

		if !slices.Equal(got, want) {
			t.Errorf("pages of %d give %v, want %v", size, got, want)
		}
	}

	if _, paged, err := w.linesPage(ctx, "zz_items", tableID, collation, 10, 0); err != nil || !paged {
		t.Errorf("read from the places: paged %v, %v", paged, err)
	}

	// While a place has no date yet the general query gives the same order,
	// and the backfill dates it.
	mustExec(t, "UPDATE workspace_line_positions SET parent_created_at = NULL WHERE row_id IN ('l4', 'l2')")

	if _, paged, err := w.linesPage(ctx, "zz_items", tableID, collation, 10, 0); err != nil || paged {
		t.Errorf("with undated places paged %v, %v, want the general query", paged, err)
	}

	if got := linesPageIDs(t, w, order, 10, 0); !slices.Equal(got, want) {
		t.Errorf("undated places give %v, want %v", got, want)
	}

	if err := w.BackfillLinePositionDates(ctx); err != nil {
		t.Fatalf("backfill: %v", err)
	}

	var p2, p1 int64
	mustScan(t, "SELECT parent_created_at FROM workspace_line_positions WHERE row_id = 'l4'", &p2)
	mustScan(t, "SELECT parent_created_at FROM workspace_line_positions WHERE row_id = 'l2'", &p1)
	if p2 != 2 || p1 != 1 {
		t.Errorf("backfilled dates %d and %d, want 2 and 1", p2, p1)
	}

	if got := linesPageIDs(t, w, order, 10, 0); !slices.Equal(got, want) {
		t.Errorf("after the backfill %v, want %v", got, want)
	}
}
