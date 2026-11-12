// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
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
	rows, _, err := w.GetAppListSectionRows(context.Background(), "zz_app_sec_tasks", []string{"name`, (SELECT 'leak') AS `x"}, 1, 10, "")
	if err == nil {
		t.Errorf("a crafted column ran: %v", rows)
	}
}

func TestCreateAppSectionRowRefusesAColumnThatIsNotAName(t *testing.T) {
	seedAppSectionTable(t)

	w := &workspaceRepository{Db: testDB}
	if _, err := w.CreateAppSectionRow(context.Background(), "zz_app_sec_tasks", map[string]interface{}{"name`, `status": "x"}); err == nil {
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
