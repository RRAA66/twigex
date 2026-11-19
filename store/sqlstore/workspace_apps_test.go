// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"testing"
)

func resetWorkspaceAppTables(t *testing.T) {
	cleanTables(t,
		"workspace_app_sequences",
		"workspace_app_section_fields",
		"workspace_app_sections",
		"workspace_apps",
	)
}

func seedWorkspaceApp(t *testing.T, appID, workspaceID string) {
	t.Helper()
	sectionID := "sec-" + appID
	mustExec(t, "INSERT INTO workspace_apps (id, workspace_id) VALUES (?, ?)", appID, workspaceID)
	mustExec(t, "INSERT INTO workspace_app_sections (id, app_id, table_id, workspace_id) VALUES (?, ?, 't1', ?)", sectionID, appID, workspaceID)
	mustExec(t, "INSERT INTO workspace_app_section_fields (id, section_id) VALUES (?, ?)", "fld-"+appID, sectionID)
	mustExec(t, "INSERT INTO workspace_app_sequences (section_id, current_val) VALUES (?, 5)", sectionID)
}

func TestDeleteAppLeavesAnotherWorkspacesAppIntact(t *testing.T) {
	db := requireDB(t)
	resetWorkspaceAppTables(t)
	seedWorkspaceApp(t, "app-b", "ws-b")

	w := &workspaceRepository{Db: db}
	deleted, err := w.DeleteApp(context.Background(), "app-b", "ws-a")
	if err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}

	if deleted {
		t.Error("reported another workspace's app deleted")
	}

	for _, table := range []string{"workspace_apps", "workspace_app_sections", "workspace_app_section_fields", "workspace_app_sequences"} {
		if n := countRows(t, db, "SELECT COUNT(*) FROM "+table); n != 1 {
			t.Errorf("%s: want 1 row left, got %d", table, n)
		}
	}
}

func TestDeleteAppRemovesItsSectionsFieldsAndSequences(t *testing.T) {
	db := requireDB(t)
	resetWorkspaceAppTables(t)
	seedWorkspaceApp(t, "app-a", "ws-a")
	seedWorkspaceApp(t, "app-b", "ws-b")

	w := &workspaceRepository{Db: db}
	deleted, err := w.DeleteApp(context.Background(), "app-a", "ws-a")
	if err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}

	if !deleted {
		t.Error("did not report the app deleted")
	}

	for _, table := range []string{"workspace_apps", "workspace_app_sections", "workspace_app_section_fields", "workspace_app_sequences"} {
		if n := countRows(t, db, "SELECT COUNT(*) FROM "+table); n != 1 {
			t.Errorf("%s: want only app-b's row left, got %d", table, n)
		}
	}
}

func TestNextAutoNumberStartsAtOneAndCounts(t *testing.T) {
	db := requireDB(t)
	resetWorkspaceAppTables(t)

	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.SetMaxOpenConns(0) })

	if _, err := db.Exec("SELECT LAST_INSERT_ID(37)"); err != nil {
		t.Fatalf("prime LAST_INSERT_ID: %v", err)
	}

	w := &workspaceRepository{Db: db}
	for want := int64(1); want <= 3; want++ {
		got, err := w.NextAutoNumber(context.Background(), "sec-1")
		if err != nil {
			t.Fatalf("NextAutoNumber: %v", err)
		}

		if got != want {
			t.Errorf("want %d, got %d", want, got)
		}
	}
}

func TestDataTableBelongsToWorkspaceOnlyForALiveDataTable(t *testing.T) {
	db := requireDB(t)
	cleanTables(t, "workspace_tables")

	for _, tbl := range []struct {
		id                   string
		linked, singleSelect int
		deletedAt            int64
	}{
		{"t-data", 0, 0, 0},
		{"t-link", 1, 0, 0},
		{"t-options", 0, 1, 0},
		{"t-deleted", 0, 0, 1700000000},
	} {
		mustExec(t, `INSERT INTO workspace_tables
			(id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
			VALUES (?, 'ws', ?, '', ?, ?, '', 0, '', '', ?)`,
			tbl.id, "zz_"+tbl.id, tbl.linked, tbl.singleSelect, tbl.deletedAt)
	}

	w := &workspaceRepository{Db: db}
	for tableID, want := range map[string]bool{"t-data": true, "t-link": false, "t-options": false, "t-deleted": false} {
		got, err := w.DataTableBelongsToWorkspace(context.Background(), tableID, "ws")
		if err != nil {
			t.Fatalf("DataTableBelongsToWorkspace: %v", err)
		}

		if got != want {
			t.Errorf("%s: got %v, want %v", tableID, got, want)
		}
	}

	if got, _ := w.DataTableBelongsToWorkspace(context.Background(), "t-data", "ws-other"); got {
		t.Error("t-data counted in another workspace")
	}
}

func TestDeleteAppUnlocksTheFieldsItsSubmissionsLocked(t *testing.T) {
	db := requireDB(t)
	resetWorkspaceAppTables(t)
	cleanTables(t, "workspace_app_submissions", "workspace_row_locks")
	seedWorkspaceApp(t, "app-a", "ws-a")
	mustExec(t, "UPDATE workspace_app_section_fields SET header_name = 'price' WHERE section_id = 'sec-app-a'")
	mustExec(t, "INSERT INTO workspace_app_section_fields (id, section_id, header_name, visible) VALUES ('fld-desc', 'sec-app-a', 'description', 0)")
	mustExec(t, `INSERT INTO workspace_app_submissions (id, session_id, app_id, section_id, task_id)
		VALUES ('sub-1', 'ses-1', 'app-a', 'sec-app-a', 'row-1')`)

	w := &workspaceRepository{Db: db}
	ctx := context.Background()
	if err := w.LockRowFields(ctx, "ws-a", "t1", "row-1", []string{"price", "notes", "description"}); err != nil {
		t.Fatalf("LockRowFields: %v", err)
	}
	if err := w.LockRowFields(ctx, "ws-a", "t1", "row-2", []string{"price"}); err != nil {
		t.Fatalf("LockRowFields: %v", err)
	}

	if _, err := w.DeleteApp(ctx, "app-a", "ws-a"); err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}

	for _, tc := range []struct {
		row, field string
		want       int
	}{
		{"row-1", "price", 0},
		{"row-1", "notes", 1},
		{"row-1", "description", 1},
		{"row-2", "price", 1},
	} {
		if n := countRows(t, db, "SELECT COUNT(*) FROM workspace_row_locks WHERE row_id = '"+tc.row+"' AND field_name = '"+tc.field+"'"); n != tc.want {
			t.Errorf("%s.%s locks = %d, want %d", tc.row, tc.field, n, tc.want)
		}
	}
}
