// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

func seedAppSectionTable(t *testing.T) {
	t.Helper()
	requireDB(t)
	resetWorkspaceAppTables(t)
	cleanTables(t, "workspace_tables", "workspace_fields", "workspace_relationships")
	createDynamicTable(t, "zz_app_sec_tasks", createTaskTable)
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-sec', 'w1', 'zz_app_sec_tasks', 'Tasks', 0, 0, '', 0, '', '', 0)`)
}

func appWithFields(headerNames ...string) *model.WorkspaceApp {
	fields := make([]model.WorkspaceAppSectionField, len(headerNames))
	for i, name := range headerNames {
		fields[i] = model.WorkspaceAppSectionField{HeaderName: name, Label: name, Visible: true, SortOrder: i}
	}

	return &model.WorkspaceApp{
		ID:          "app-sec",
		WorkspaceID: "w1",
		Name:        "App",
		Sections: []model.WorkspaceAppSection{{
			WorkspaceID: "w1",
			TableID:     "t-sec",
			Name:        "Section",
			SectionType: "form",
			Fields:      fields,
		}},
	}
}

func TestGetAppListSectionRowsRefusesAColumnThatIsNotAName(t *testing.T) {
	seedAppSectionTable(t)
	mustExec(t, "INSERT INTO zz_app_sec_tasks (id, name, created_at, deleted_at) VALUES ('r1', 'Row', 1, 0)")

	w := &workspaceRepository{Db: testDB}
	rows, _, err := w.GetAppListSectionRows(context.Background(), "zz_app_sec_tasks", []string{"name`, (SELECT 'leak') AS `x"}, 1, 10, "", model.SQLFilter{})
	if err == nil {
		t.Errorf("a crafted column ran: %v", rows)
	}
}

func TestInsertAppRowRefusesAColumnThatIsNotAName(t *testing.T) {
	seedAppSectionTable(t)

	tx, err := testDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	row := model.AppRowWrite{ID: "r1", TableName: "zz_app_sec_tasks", CreatedAt: 1, Values: map[string]any{"name`, `status": "x"}}
	if err := (&workspaceRepository{Db: testDB}).insertAppRowTx(context.Background(), tx, row); err == nil {
		t.Error("a crafted column was written")
	}
}

func TestCreateAppRefusesAFieldThatIsNotAColumnOfItsTable(t *testing.T) {
	for _, name := range []string{"no_such_column", "name`, (SELECT 1) AS `x"} {
		seedAppSectionTable(t)

		w := &workspaceRepository{Db: testDB}
		if err := w.CreateApp(context.Background(), appWithFields("name", name)); err == nil {
			t.Errorf("field %q was saved", name)
		}

		if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_apps"); n != 0 {
			t.Errorf("field %q: the app row stayed after the refusal", name)
		}
	}
}

func TestUpdateAppRefusesAFieldThatIsNotAColumnOfItsTable(t *testing.T) {
	seedAppSectionTable(t)

	w := &workspaceRepository{Db: testDB}
	if err := w.CreateApp(context.Background(), appWithFields("name")); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	if err := w.UpdateApp(context.Background(), appWithFields("status", "no_such_column")); err == nil {
		t.Fatal("UpdateApp saved a field that is not a column")
	}

	app, err := w.GetApp(context.Background(), "app-sec", "w1")
	if err != nil || app == nil || len(app.Sections) != 1 {
		t.Fatalf("GetApp: %v, %+v", err, app)
	}

	if f := app.Sections[0].Fields[0]; f.HeaderName != "name" {
		t.Errorf("the refused update changed the saved fields: first is %q", f.HeaderName)
	}
}

func seedReusedLinkField(t *testing.T, name string) {
	t.Helper()
	mustExec(t, "ALTER TABLE zz_app_sec_tasks ADD COLUMN `"+name+"` TEXT")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, updated_at, deleted_at)
		VALUES (?, 'w1', 't-sec', ?, ?, 'link', 1, 0, 1)`, "f-old-"+name, name, name)
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, updated_at, deleted_at)
		VALUES (?, 'w1', 't-sec', ?, ?, 'link', 2, 0, 0)`, "f-new-"+name, name, name)
	for _, tb := range []struct{ id, parent string }{{"t-old-" + name, "t-gone"}, {"t-new-" + name, "t-target"}} {
		mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
			VALUES (?, 'w1', ?, '', 1, 0, ?, 0, '', '', 0)`, tb.id, "zz_"+tb.id, tb.parent)
	}
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, updated_at, deleted_at)
		VALUES (?, 'w1', 't-sec', ?, ?, 1, 0, 0)`, "r-old-"+name, "t-old-"+name, name)
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, updated_at, deleted_at)
		VALUES (?, 'w1', 't-sec', ?, ?, 2, 0, 0)`, "r-new-"+name, "t-new-"+name, name)
}

func TestGetAppReadsAReusedLinkFieldNameOnce(t *testing.T) {
	seedAppSectionTable(t)
	seedReusedLinkField(t, "project")
	seedReusedLinkField(t, "client")

	w := &workspaceRepository{Db: testDB}
	if err := w.CreateApp(context.Background(), appWithFields("name", "project")); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	app, err := w.GetApp(context.Background(), "app-sec", "w1")
	if err != nil || app == nil {
		t.Fatalf("GetApp: %v, %+v", err, app)
	}

	seen := map[string]int{}
	for _, f := range app.Sections[0].Fields {
		seen[f.HeaderName]++
		if f.HeaderName == "project" || f.HeaderName == "client" {
			if f.LinkedID != "t-new-"+f.HeaderName || f.ParentTableID != "t-target" {
				t.Errorf("%s links to %s (parent %s), want the newer relationship", f.HeaderName, f.LinkedID, f.ParentTableID)
			}
		}
	}

	for name, n := range seen {
		if n != 1 {
			t.Errorf("field %s read %d times", name, n)
		}
	}

	if seen["project"] != 1 || seen["client"] != 1 {
		t.Errorf("want the saved and the newly added link field, got %v", seen)
	}
}

func TestGetAppNamesEachFieldAfterItsTableField(t *testing.T) {
	seedAppSectionTable(t)
	mustExec(t, "ALTER TABLE zz_app_sec_tasks ADD COLUMN `c_notes` TEXT")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, updated_at, deleted_at)
		VALUES ('f-notes', 'w1', 't-sec', 'c_notes', 'Notes', 'text', 1, 0, 0)`)

	app := appWithFields("name", "c_notes")
	app.Sections[0].Fields[1].Label = ""

	w := &workspaceRepository{Db: testDB}
	if err := w.CreateApp(context.Background(), app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	got, err := w.GetApp(context.Background(), "app-sec", "w1")
	if err != nil || got == nil {
		t.Fatalf("GetApp: %v, %+v", err, got)
	}

	notes := got.Sections[0].Fields[1]
	if notes.HeaderName != "c_notes" || notes.Label != "" || notes.DisplayName != "Notes" {
		t.Errorf("notes = %q label %q display %q, want an empty label and the table field's name", notes.HeaderName, notes.Label, notes.DisplayName)
	}
}

func TestAppSubmissionTablesAreIndexedBySection(t *testing.T) {
	requireDB(t)

	for _, table := range []string{"workspace_app_submissions", "workspace_app_submission_links"} {
		if got := tableIndexes(t, table); !strings.Contains(got, "(section_id)") {
			t.Errorf("%s indexes = %s, want one on section_id", table, got)
		}
	}
}

func TestUpdateAppRoundTripsSectionsAndFields(t *testing.T) {
	seedAppSectionTable(t)
	createDynamicTable(t, "zz_app_sec_lines", createTaskTable)
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-lines', 'w1', 'zz_app_sec_lines', 'Lines', 0, 0, '', 0, '', '', 0)`)

	w := &workspaceRepository{Db: testDB}
	ctx := context.Background()
	app := appWithFields("name", "status")
	app.Sections = append(app.Sections, model.WorkspaceAppSection{ID: "sec-gone", WorkspaceID: "w1", TableID: "t-lines", Name: "Gone", SectionType: "repeating", SortOrder: 1})
	if err := w.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	first := app.Sections[0]
	first.Fields[0].Required = true
	first.Fields[0].ColumnWidth = 120
	first.Fields[1].VisibilityRule = &model.AppVisibilityRule{TriggerField: "name", Operator: "equals", Value: "x"}
	lines := model.WorkspaceAppSection{ID: "sec-lines", WorkspaceID: "w1", TableID: "t-lines", Name: "Lines", SectionType: "repeating", SortOrder: 2,
		Fields: []model.WorkspaceAppSectionField{{HeaderName: "due_date", Label: "Due", Visible: true}}}
	app.Sections = []model.WorkspaceAppSection{first, lines}
	if err := w.UpdateApp(ctx, app); err != nil {
		t.Fatalf("UpdateApp: %v", err)
	}

	got, err := w.GetApp(ctx, "app-sec", "w1")
	if err != nil || got == nil {
		t.Fatalf("GetApp: %v, %+v", err, got)
	}
	if len(got.Sections) != 2 || got.Sections[0].ID != first.ID || got.Sections[1].ID != "sec-lines" {
		t.Fatalf("sections = %+v, want the first kept and sec-lines added", got.Sections)
	}

	saved := got.Sections[0]
	if f := saved.Fields[0]; f.HeaderName != "name" || f.ID != first.Fields[0].ID || !f.Required || f.ColumnWidth != 120 {
		t.Errorf("first field = %+v", f)
	}
	if f := saved.Fields[1]; f.HeaderName != "status" || f.VisibilityRule == nil || f.VisibilityRule.Value != "x" {
		t.Errorf("second field = %+v", f)
	}

	wantMissing := []string{"assignee", "start_date", "due_date", "description"}
	if len(saved.Fields) != 2+len(wantMissing) {
		t.Fatalf("fields = %d, want the 2 saved and %d the table adds", len(saved.Fields), len(wantMissing))
	}
	for i, name := range wantMissing {
		if f := saved.Fields[2+i]; f.HeaderName != name || f.ID != "" || f.SortOrder != 2+i || f.SectionID != first.ID {
			t.Errorf("added field %d = %+v, want unsaved %s at %d", i, f, name, 2+i)
		}
	}

	if f := got.Sections[1].Fields[0]; f.HeaderName != "due_date" || f.ID == "" {
		t.Errorf("second section's first field = %+v", f)
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_app_section_fields"); n != 3 {
		t.Errorf("section field rows = %d, want 3 after the re-save", n)
	}
}

func TestGetAppSessionsClampsLimitAndOffset(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_app_sessions")
	for i := 1; i <= 3; i++ {
		mustExec(t, "INSERT INTO workspace_app_sessions (id, app_id, submitted_by, submitted_at) VALUES (?, 'app-s', 'u1', ?)", "s"+strconv.Itoa(i), i)
	}

	w := &workspaceRepository{Db: testDB}
	for _, tc := range []struct {
		limit, offset, want int
	}{
		{-1, 0, 1},
		{0, 0, 1},
		{10, -5, 3},
		{500, 0, 3},
	} {
		sessions, total, err := w.GetAppSessions(context.Background(), "app-s", tc.limit, tc.offset, 0, 0, nil)
		if err != nil {
			t.Errorf("limit %d offset %d: %v", tc.limit, tc.offset, err)
			continue
		}
		if len(sessions) != tc.want || total != 3 {
			t.Errorf("limit %d offset %d: %d sessions (total %d), want %d", tc.limit, tc.offset, len(sessions), total, tc.want)
		}
	}
}

func TestGetAppSessionsPageReadsOnePageOfTheDateRange(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_app_sessions")
	for i := 1; i <= 5; i++ {
		mustExec(t, "INSERT INTO workspace_app_sessions (id, app_id, submitted_by, submitted_at) VALUES (?, 'app-s', 'u1', ?)", "s"+strconv.Itoa(i), i*10)
	}
	// Sent in the same second as s3.
	mustExec(t, "INSERT INTO workspace_app_sessions (id, app_id, submitted_by, submitted_at) VALUES ('s3b', 'app-s', 'u1', 30)")

	w := &workspaceRepository{Db: testDB}
	for _, tc := range []struct {
		from, to int64
		limit    int
		after    string
		want     string
	}{
		{0, 0, 2, "", "s5,s4"},
		{0, 0, 2, "s4", "s3b,s3"},
		{0, 0, 2, "s3b", "s3,s2"},
		{0, 0, 2, "s2", "s1"},
		{0, 0, 2, "s1", ""},
		{20, 40, 10, "", "s4,s3b,s3,s2"},
		{20, 40, 2, "s3b", "s3,s2"},
	} {
		var after *model.WorkspaceAppSession
		if tc.after != "" {
			after = &model.WorkspaceAppSession{ID: tc.after}
			if err := testDB.QueryRow("SELECT submitted_at FROM workspace_app_sessions WHERE id = ?", tc.after).Scan(&after.SubmittedAt); err != nil {
				t.Fatal(err)
			}
		}

		sessions, err := w.GetAppSessionsPage(context.Background(), "app-s", tc.from, tc.to, tc.limit, after)
		if err != nil {
			t.Fatalf("GetAppSessionsPage: %v", err)
		}

		var got []string
		for _, s := range sessions {
			got = append(got, s.ID)
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%d-%d limit %d after %q: got %v, want %s", tc.from, tc.to, tc.limit, tc.after, got, tc.want)
		}
	}
}

func TestGetAppSessionsKeepsTheSessionsWithARowTheViewerSees(t *testing.T) {
	seedAppSectionTable(t)
	cleanTables(t, "workspace_app_sessions", "workspace_app_submissions", "workspace_app_submission_links")
	mustExec(t, `INSERT INTO zz_app_sec_tasks (id, name, assignee, created_at, deleted_at) VALUES
		('r-mine', 'Mine', 'u1', 1, 0), ('r-other', 'Other', 'u2', 1, 0), ('r-gone', 'Gone', 'u1', 1, 5)`)
	for i, id := range []string{"s-mine", "s-other", "s-gone", "s-picked", "s-empty"} {
		mustExec(t, "INSERT INTO workspace_app_sessions (id, app_id, submitted_by, submitted_at) VALUES (?, 'app-s', 'u9', ?)", id, i+1)
	}
	for _, sub := range [][2]string{{"s-mine", "r-mine"}, {"s-other", "r-other"}, {"s-gone", "r-gone"}} {
		mustExec(t, "INSERT INTO workspace_app_submissions (id, session_id, app_id, section_id, task_id) VALUES (?, ?, 'app-s', 'sec-form', ?)", "sub-"+sub[0], sub[0], sub[1])
	}
	mustExec(t, "INSERT INTO workspace_app_submission_links (id, session_id, app_id, section_id, record_id) VALUES ('l1', 's-picked', 'app-s', 'sec-list', 'r-mine')")

	mine := model.SQLFilter{SQL: "`assignee` = ?", Args: []any{"u1"}}
	w := &workspaceRepository{Db: testDB}
	for _, tc := range []struct {
		name    string
		visible []model.AppSessionScope
		want    []string
	}{
		{"every session", nil, []string{"s-empty", "s-picked", "s-gone", "s-other", "s-mine"}},
		{"no section", []model.AppSessionScope{}, nil},
		{"every live row of the form", []model.AppSessionScope{{SectionID: "sec-form", TableName: "zz_app_sec_tasks"}}, []string{"s-other", "s-mine"}},
		{"only the viewer's rows", []model.AppSessionScope{{SectionID: "sec-form", TableName: "zz_app_sec_tasks", Rows: mine}}, []string{"s-mine"}},
		{"a picked record", []model.AppSessionScope{{SectionID: "sec-list", TableName: "zz_app_sec_tasks", Rows: mine, Picked: true}}, []string{"s-picked"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessions, total, err := w.GetAppSessions(context.Background(), "app-s", 50, 0, 0, 0, tc.visible)
			if err != nil {
				t.Fatalf("GetAppSessions: %v", err)
			}

			var got []string
			for _, s := range sessions {
				got = append(got, s.ID)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") || total != len(tc.want) {
				t.Errorf("got %v (total %d), want %v", got, total, tc.want)
			}

			// A page past the last still counts them all.
			past, total, err := w.GetAppSessions(context.Background(), "app-s", 50, 50, 0, 0, tc.visible)
			if err != nil || len(past) != 0 || total != len(tc.want) {
				t.Errorf("past the last page: %v (total %d, %v), want none of %d", past, total, err, len(tc.want))
			}
		})
	}
}

// My submissions lists the user's sessions whose main row is still there, the
// count of the limit left to the live ones however many were deleted, and
// opening a session of a deleted row finds nobody who sent it.
func TestGetAppSessionsBySubmitterSkipsADeletedMainRow(t *testing.T) {
	seedAppSectionTable(t)
	cleanTables(t, "workspace_app_sessions", "workspace_app_submissions", "workspace_app_submission_links")
	mustExec(t, `INSERT INTO zz_app_sec_tasks (id, name, assignee, created_at, deleted_at) VALUES
		('r-live', 'Live', 'u1', 1, 0), ('r-null', 'Null', 'u1', 1, NULL), ('r-gone', 'Gone', 'u1', 1, 5)`)
	sessions := []struct{ id, row string }{{"s-live", "r-live"}, {"s-null", "r-null"}}
	for i := 0; i < 5; i++ {
		sessions = append(sessions, struct{ id, row string }{fmt.Sprintf("s-gone%d", i), "r-gone"})
	}
	sessions = append(sessions, struct{ id, row string }{"s-hard", "r-hard"})
	for i, s := range sessions {
		mustExec(t, "INSERT INTO workspace_app_sessions (id, app_id, submitted_by, submitted_at) VALUES (?, 'app-s', 'u9', ?)", s.id, 10-i)
		mustExec(t, "INSERT INTO workspace_app_submissions (id, session_id, app_id, section_id, task_id) VALUES (?, ?, 'app-s', 'sec-form', ?)", "sub-"+s.id, s.id, s.row)
	}

	w := &workspaceRepository{Db: testDB}
	main := []model.AppSessionScope{{SectionID: "sec-form", TableName: "zz_app_sec_tasks"}}
	got, err := w.GetAppSessionsBySubmitter(context.Background(), "app-s", "u9", 2, main)
	if err != nil {
		t.Fatalf("GetAppSessionsBySubmitter: %v", err)
	}

	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "s-live,s-null" {
		t.Errorf("listed %v with a limit of 2, want the two live ones", ids)
	}

	all, err := w.GetAppSessionsBySubmitter(context.Background(), "app-s", "u9", 50, nil)
	if err != nil || len(all) != len(sessions) {
		t.Errorf("without a scope: %d sessions (%v), want all %d", len(all), err, len(sessions))
	}

	for id, want := range map[string]string{"s-live": "u9", "s-gone0": "", "s-hard": "", "s-none": ""} {
		if got, err := w.GetAppSessionSubmitter(context.Background(), id, "app-s", main); err != nil || got != want {
			t.Errorf("submitter of %s = %q (%v), want %q", id, got, err, want)
		}
	}

	for id, want := range map[string]bool{"s-live": true, "s-null": true, "s-gone0": false, "s-hard": false, "s-none": false} {
		if got, err := w.IsAppSessionVisible(context.Background(), id, "app-s", main); err != nil || got != want {
			t.Errorf("%s visible = %v (%v), want %v", id, got, err, want)
		}
	}

	if got, err := w.IsAppSessionVisible(context.Background(), "s-live", "app-other", nil); err != nil || got {
		t.Errorf("a session of another app: visible = %v (%v), want false", got, err)
	}
}

// Each session's rows come in the order they were sent, the same second's in
// the order of their ids, as reading one session gave them.
func TestGetAppSessionsSubmissionsAndLinksReadManySessions(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_app_submissions", "workspace_app_submission_links")
	for _, sub := range [][4]any{
		{"sub-b", "s1", "r2", 5}, {"sub-a", "s1", "r1", 5}, {"sub-c", "s1", "r0", 3},
		{"sub-d", "s2", "r9", 1}, {"sub-e", "s3", "r8", 1}, {"sub-f", "s1", "r7", 1},
	} {
		app := "app-s"
		if sub[0] == "sub-f" {
			app = "app-other"
		}
		mustExec(t, "INSERT INTO workspace_app_submissions (id, session_id, app_id, section_id, task_id, submitted_at) VALUES (?, ?, ?, 'sec', ?, ?)", sub[0], sub[1], app, sub[2], sub[3])
	}
	mustExec(t, `INSERT INTO workspace_app_submission_links (id, session_id, app_id, section_id, record_id, created_at) VALUES
		('l-b', 's1', 'app-s', 'sec-list', 'c2', 4), ('l-a', 's1', 'app-s', 'sec-list', 'c1', 4), ('l-c', 's3', 'app-s', 'sec-list', 'c3', 1)`)

	w := &workspaceRepository{Db: testDB}
	subs, err := w.GetAppSessionsSubmissions(context.Background(), "app-s", []string{"s1", "s2"})
	if err != nil {
		t.Fatalf("GetAppSessionsSubmissions: %v", err)
	}
	var got []string
	for _, s := range subs {
		got = append(got, s.SessionID+":"+s.TaskID)
	}
	if want := "s2:r9,s1:r0,s1:r1,s1:r2"; strings.Join(got, ",") != want {
		t.Errorf("submissions = %v, want %s", got, want)
	}

	links, err := w.GetAppSessionsLinkedItems(context.Background(), "app-s", []string{"s1", "s2"})
	if err != nil {
		t.Fatalf("GetAppSessionsLinkedItems: %v", err)
	}
	got = nil
	for _, l := range links {
		got = append(got, l.SessionID+":"+l.RecordID)
	}
	if want := "s1:c1,s1:c2"; strings.Join(got, ",") != want {
		t.Errorf("links = %v, want %s", got, want)
	}
}

func TestGetAppSectionRowsReadsRowsAsGetAppSectionRow(t *testing.T) {
	seedAppSectionTable(t)
	mustExec(t, `INSERT INTO zz_app_sec_tasks (id, name, assignee, created_at, deleted_at) VALUES
		('r1', 'One', 'u1', 1, 0), ('r2', 'Two', NULL, 1, 5), ('r3', 'Three', 'u2', 1, 0)`)

	w := &workspaceRepository{Db: testDB}
	rows, err := w.GetAppSectionRows(context.Background(), "zz_app_sec_tasks", []string{"r1", "r2", "missing"})
	if err != nil {
		t.Fatalf("GetAppSectionRows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %v, want r1 and r2", rows)
	}
	for _, id := range []string{"r1", "r2"} {
		one, err := w.GetAppSectionRow(context.Background(), "zz_app_sec_tasks", id)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(one) != fmt.Sprint(rows[id]) {
			t.Errorf("%s = %v, want %v", id, rows[id], one)
		}
	}
}

func TestAppFieldKeepsItsDefault(t *testing.T) {
	seedAppSectionTable(t)

	app := appWithFields("name", "due_date")
	app.Sections[0].Fields[1].DefaultValue = model.AppFieldDefaultToday

	w := &workspaceRepository{Db: testDB}
	if err := w.CreateApp(context.Background(), app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	got, err := w.GetApp(context.Background(), app.ID, "w1")
	if err != nil || got == nil {
		t.Fatalf("GetApp: %v", err)
	}

	defaults := map[string]string{}
	for _, f := range got.Sections[0].Fields {
		defaults[f.HeaderName] = f.DefaultValue
	}
	if defaults["due_date"] != model.AppFieldDefaultToday || defaults["name"] != "" {
		t.Errorf("defaults = %v, want today on due_date only", defaults)
	}
}
