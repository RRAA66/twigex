// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

// seedFieldDeleteTables makes invoices (inv) linked to customers (cust)
// through the junction j-cust, lines (line) of the invoices, and another
// table (other) with fields of the same names.
func seedFieldDeleteTables(t *testing.T) *workspaceRepository {
	t.Helper()
	db := requireDB(t)
	resetWorkspaceAppTables(t)
	cleanTables(t, "workspace_tables", "workspace_fields", "workspace_relationships", "workspace_table_rules", "workspace_form_fields", "workspace_forms")
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('inv', 'w1', 'zz_fd_inv', 'Invoices', 0, 0, '', 0, '', '', 0),
		       ('cust', 'w1', 'zz_fd_cust', 'Customers', 0, 0, '', 0, '', '', 0),
		       ('line', 'w1', 'zz_fd_line', 'Lines', 0, 0, '', 0, '', '', 0),
		       ('other', 'w1', 'zz_fd_other', 'Other', 0, 0, '', 0, '', '', 0),
		       ('j-cust', 'w1', 'zz_fd_j_cust', '', 1, 0, 'cust', 0, '', '', 0),
		       ('j-inv', 'w1', 'zz_fd_j_inv', '', 1, 0, 'inv', 0, '', '', 0)`)
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at)
		VALUES ('f-customer', 'w1', 'inv', 'customer', 'Customer', 'link', 1, 0),
		       ('f-note', 'w1', 'inv', 'note', 'Note', 'text', 1, 0),
		       ('f-amount', 'w1', 'inv', 'amount', 'Amount', 'number', 1, 0),
		       ('f-num', 'w1', 'inv', 'num', 'Number', 'text', 1, 0),
		       ('f-cmail', 'w1', 'inv', 'cmail', 'Customer email', 'text', 1, 0),
		       ('f-days', 'w1', 'inv', 'days', 'Days', 'number', 1, 0),
		       ('f-email', 'w1', 'cust', 'email', 'Email', 'text', 1, 0),
		       ('f-inv', 'w1', 'line', 'inv', 'Invoice', 'link', 1, 0),
		       ('f-qty', 'w1', 'line', 'qty', 'Qty', 'number', 1, 0),
		       ('f-other-note', 'w1', 'other', 'note', 'Note', 'text', 1, 0),
		       ('f-other-email', 'w1', 'other', 'email', 'Email', 'text', 1, 0)`)
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at)
		VALUES ('r-customer', 'w1', 'inv', 'j-cust', 'customer', 1),
		       ('r-inv', 'w1', 'line', 'j-inv', 'inv', 1)`)

	return &workspaceRepository{Db: db}
}

func seedFieldDeleteApp(t *testing.T) {
	t.Helper()
	watch := `{"conditions":[{"trigger_field":"note","operator":"is_not_empty"},{"trigger_field":"name","operator":"is_not_empty"}],"combinator":"and"}`
	mustExec(t, "INSERT INTO workspace_apps (id, workspace_id) VALUES ('app-1', 'w1')")
	mustExec(t, `INSERT INTO workspace_app_sections (id, app_id, table_id, workspace_id, section_type, auto_number_enabled, auto_number_field, name_fill_section_id, name_fill_field, aggregation_rules)
		VALUES ('s-inv', 'app-1', 'inv', 'w1', 'form', 1, 'note', '', '', '[{"target_field":"amount","source_section_id":"s-line","source_field":"qty","op":"SUM"}]'),
		       ('s-line', 'app-1', 'line', 'w1', 'repeating', 0, '', 's-inv', 'note', NULL),
		       ('s-other', 'app-1', 'other', 'w1', 'form', 1, 'note', '', '', NULL)`)
	mustExec(t, `INSERT INTO workspace_app_section_fields (id, section_id, header_name, sort_order, fetch_from_field, fetch_from_col, visibility_rule)
		VALUES ('sf-name', 's-inv', 'name', 0, '', '', NULL),
		       ('sf-note', 's-inv', 'note', 1, '', '', NULL),
		       ('sf-amount', 's-inv', 'amount', 2, '', '', ?),
		       ('sf-cmail', 's-inv', 'cmail', 3, 'customer', 'email', NULL),
		       ('sf-customer', 's-inv', 'customer', 4, '', '', '{"trigger_field":"amount","operator":"is_not_empty"}'),
		       ('sf-qty', 's-line', 'qty', 0, '', '', NULL),
		       ('sf-other-note', 's-other', 'note', 0, '', '', NULL),
		       ('sf-other-email', 's-other', 'email', 1, 'x', 'email', '{"trigger_field":"note","operator":"is_not_empty"}')`, watch)
}

type sectionFieldRow struct {
	fetchField, fetchCol string
	visibility           sql.NullString
}

func sectionFieldRows(t *testing.T) map[string]sectionFieldRow {
	t.Helper()
	rows, err := testDB.Query("SELECT id, fetch_from_field, fetch_from_col, visibility_rule FROM workspace_app_section_fields")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	got := map[string]sectionFieldRow{}
	for rows.Next() {
		var id string
		var r sectionFieldRow
		if err := rows.Scan(&id, &r.fetchField, &r.fetchCol, &r.visibility); err != nil {
			t.Fatal(err)
		}
		got[id] = r
	}

	return got
}

func TestDeleteTableFieldTakesTheColumnOutOfApps(t *testing.T) {
	w := seedFieldDeleteTables(t)
	seedFieldDeleteApp(t)

	if err := w.DeleteTableField("w1", "inv", "f-note", ""); err != nil {
		t.Fatalf("DeleteTableField note: %v", err)
	}

	fields := sectionFieldRows(t)
	if _, kept := fields["sf-note"]; kept {
		t.Error("the section field of the deleted column stayed")
	}
	if _, kept := fields["sf-other-note"]; !kept {
		t.Error("another table's field of the same name was deleted")
	}
	if fields["sf-amount"].visibility.Valid {
		t.Errorf("a rule watching the deleted column stayed: %v", fields["sf-amount"].visibility.String)
	}
	if !fields["sf-customer"].visibility.Valid || !fields["sf-other-email"].visibility.Valid {
		t.Error("a rule watching another column was dropped")
	}

	var enabled bool
	var autoField string
	if err := testDB.QueryRow("SELECT auto_number_enabled, auto_number_field FROM workspace_app_sections WHERE id = 's-inv'").Scan(&enabled, &autoField); err != nil {
		t.Fatal(err)
	}
	if enabled || autoField != "" {
		t.Errorf("numbering of the deleted column kept: %v %q", enabled, autoField)
	}
	if err := testDB.QueryRow("SELECT auto_number_enabled, auto_number_field FROM workspace_app_sections WHERE id = 's-other'").Scan(&enabled, &autoField); err != nil {
		t.Fatal(err)
	}
	if !enabled || autoField != "note" {
		t.Errorf("another table's numbering changed: %v %q", enabled, autoField)
	}
	var nameFill string
	if err := testDB.QueryRow("SELECT name_fill_field FROM workspace_app_sections WHERE id = 's-line'").Scan(&nameFill); err != nil {
		t.Fatal(err)
	}
	if nameFill != "" {
		t.Errorf("name fill from the deleted column kept: %q", nameFill)
	}

	if err := w.DeleteTableField("w1", "cust", "f-email", ""); err != nil {
		t.Fatalf("DeleteTableField email: %v", err)
	}
	fields = sectionFieldRows(t)
	if f := fields["sf-cmail"]; f.fetchField != "" || f.fetchCol != "" {
		t.Errorf("a fetch from the deleted column stayed: %+v", f)
	}
	if f := fields["sf-other-email"]; f.fetchCol != "email" {
		t.Errorf("a fetch through another link was cleared: %+v", f)
	}

	if err := w.DeleteTableField("w1", "line", "f-qty", ""); err != nil {
		t.Fatalf("DeleteTableField qty: %v", err)
	}
	var agg string
	if err := testDB.QueryRow("SELECT aggregation_rules FROM workspace_app_sections WHERE id = 's-inv'").Scan(&agg); err != nil {
		t.Fatal(err)
	}
	var rules []model.AggregationRule
	if err := json.Unmarshal([]byte(agg), &rules); err != nil || len(rules) != 0 {
		t.Errorf("a total over the deleted column stayed: %s", agg)
	}
}

func TestDeleteTableFieldRefusesAColumnATableRuleUses(t *testing.T) {
	w := seedFieldDeleteTables(t)
	ctx := context.Background()
	if err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "inv", WorkspaceID: "w1", Rules: model.TableRules{
		Totals:     []model.TableTotalRule{{TargetField: "amount", LinesTableID: "line", SourceField: "qty", Op: "SUM"}},
		AutoNumber: &model.TableAutoNumber{Field: "num", Prefix: "INV-", Padding: 4},
		FetchFrom:  []model.TableFetchRule{{Field: "cmail", LinkField: "customer", Col: "email"}},
		SetFields:  []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: "[start_date] + [days]"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "line", WorkspaceID: "w1", LinesOfTableID: "inv", LinesLinkField: "inv"}); err != nil {
		t.Fatal(err)
	}

	for _, f := range []struct{ table, id string }{
		{"inv", "f-amount"}, {"line", "f-qty"}, {"inv", "f-num"}, {"inv", "f-cmail"}, {"inv", "f-customer"},
		{"cust", "f-email"}, {"inv", "f-days"}, {"line", "f-inv"},
	} {
		if err := w.DeleteTableField("w1", f.table, f.id, ""); !errors.Is(err, model.ErrFieldUsedByRules) {
			t.Errorf("%s: err %v, want ErrFieldUsedByRules", f.id, err)
		}
	}

	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_fields WHERE deleted_at <> 0"); n != 0 {
		t.Errorf("%d refused fields were deleted", n)
	}

	for _, id := range []string{"f-note", "f-other-email"} {
		table := map[string]string{"f-note": "inv", "f-other-email": "other"}[id]
		if err := w.DeleteTableField("w1", table, id, ""); err != nil {
			t.Errorf("%s no rule uses: %v", id, err)
		}
	}
}

func TestDeleteTableFieldChecksTheLinkedFieldItTakes(t *testing.T) {
	w := seedFieldDeleteTables(t)
	if err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "line", WorkspaceID: "w1", LinesOfTableID: "inv", LinesLinkField: "inv"}); err != nil {
		t.Fatal(err)
	}

	if err := w.DeleteTableField("w1", "inv", "f-note", "f-inv"); !errors.Is(err, model.ErrFieldUsedByRules) {
		t.Errorf("err %v, want ErrFieldUsedByRules for the lines link deleted with it", err)
	}
}

func TestAppSkipsAndCleansFieldsOfDeletedColumns(t *testing.T) {
	seedAppSectionTable(t)
	w := &workspaceRepository{Db: testDB}
	ctx := context.Background()
	if err := w.CreateApp(ctx, appWithFields("name")); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at)
		VALUES ('f-gone', 'w1', 't-sec', 'gone', 'Gone', 'text', 1, 5), ('f-live', 'w1', 't-sec', 'live', 'Live', 'text', 1, 0)`)
	mustExec(t, `INSERT INTO workspace_app_section_fields (id, section_id, header_name, sort_order)
		SELECT 'sf-gone', id, 'gone', 5 FROM workspace_app_sections WHERE app_id = 'app-sec'`)
	mustExec(t, `INSERT INTO workspace_app_section_fields (id, section_id, header_name, sort_order)
		SELECT 'sf-live', id, 'live', 6 FROM workspace_app_sections WHERE app_id = 'app-sec'`)

	names := func() []string {
		app, err := w.GetApp(ctx, "app-sec", "w1")
		if err != nil || app == nil {
			t.Fatalf("GetApp: %v", err)
		}
		var got []string
		for _, f := range app.Sections[0].Fields {
			got = append(got, f.HeaderName)
		}
		return got
	}
	if got := names(); slices.Contains(got, "gone") || !slices.Contains(got, "live") || !slices.Contains(got, "name") {
		t.Errorf("app fields %v, want the deleted column left out", got)
	}

	if err := w.DeleteSectionFieldsOfDeletedColumns(ctx); err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, err := testDB.Query("SELECT header_name FROM workspace_app_section_fields ORDER BY header_name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		left = append(left, n)
	}
	if !slices.Equal(left, []string{"live", "name"}) {
		t.Errorf("section fields left %v, want live and name", left)
	}
}
