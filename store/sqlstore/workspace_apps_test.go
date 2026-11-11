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
	if err := w.DeleteApp(context.Background(), "app-b", "ws-a"); err != nil {
		t.Fatalf("DeleteApp: %v", err)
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
	if err := w.DeleteApp(context.Background(), "app-a", "ws-a"); err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}

	for _, table := range []string{"workspace_apps", "workspace_app_sections", "workspace_app_section_fields", "workspace_app_sequences"} {
		if n := countRows(t, db, "SELECT COUNT(*) FROM "+table); n != 1 {
			t.Errorf("%s: want only app-b's row left, got %d", table, n)
		}
	}
}
