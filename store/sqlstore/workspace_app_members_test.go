// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"testing"
)

func TestRemoveUserFromWorkspaceAppsKeepsOtherWorkspacesAndUsers(t *testing.T) {
	db := requireDB(t)
	cleanTables(t, "workspace_app_members", "workspace_apps")

	mustExec(t, "INSERT INTO workspace_apps (id, workspace_id) VALUES ('app-a', 'ws-a'), ('app-b', 'ws-b')")
	mustExec(t, `INSERT INTO workspace_app_members (id, app_id, user_id) VALUES
		('m1', 'app-a', 'gone'), ('m2', 'app-b', 'gone'), ('m3', 'app-a', 'stays')`)

	w := &workspaceRepository{Db: db}
	if err := w.RemoveUserFromWorkspaceApps(context.Background(), "ws-a", "gone"); err != nil {
		t.Fatalf("RemoveUserFromWorkspaceApps: %v", err)
	}

	if n := countRows(t, db, "SELECT COUNT(*) FROM workspace_app_members WHERE id IN ('m2', 'm3')"); n != 2 {
		t.Errorf("want the other workspace's and the other user's rows kept, got %d of 2", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM workspace_app_members WHERE id = 'm1'"); n != 0 {
		t.Errorf("want the removed member's row gone, got %d", n)
	}
}

func TestDeleteAppRemovesItsSessionsSubmissionsAndMembers(t *testing.T) {
	db := requireDB(t)
	tables := []string{"workspace_app_submission_links", "workspace_app_submissions", "workspace_app_sessions", "workspace_app_members"}
	cleanTables(t, append(tables, "workspace_apps")...)

	mustExec(t, "INSERT INTO workspace_apps (id, workspace_id) VALUES ('app-a', 'ws-a'), ('app-b', 'ws-b')")
	for _, app := range []string{"app-a", "app-b"} {
		mustExec(t, "INSERT INTO workspace_app_sessions (id, app_id) VALUES (?, ?)", "s-"+app, app)
		mustExec(t, "INSERT INTO workspace_app_submissions (id, session_id, app_id, section_id) VALUES (?, ?, ?, 'sec')", "sub-"+app, "s-"+app, app)
		mustExec(t, "INSERT INTO workspace_app_submission_links (id, session_id, app_id) VALUES (?, ?, ?)", "l-"+app, "s-"+app, app)
		mustExec(t, "INSERT INTO workspace_app_members (id, app_id, user_id) VALUES (?, ?, 'u1')", "m-"+app, app)
	}

	w := &workspaceRepository{Db: db}
	if _, err := w.DeleteApp(context.Background(), "app-a", "ws-a"); err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}

	for _, table := range tables {
		if n := countRows(t, db, "SELECT COUNT(*) FROM "+table+" WHERE app_id = 'app-a'"); n != 0 {
			t.Errorf("%s: want the deleted app's rows gone, got %d", table, n)
		}
		if n := countRows(t, db, "SELECT COUNT(*) FROM "+table+" WHERE app_id = 'app-b'"); n != 1 {
			t.Errorf("%s: want the other app's row kept, got %d", table, n)
		}
	}
}

func TestGetTableFieldsForAppOnlyInTheNamedWorkspace(t *testing.T) {
	w := setupTaskLinks(t)
	cleanTables(t, "workspace_fields")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at)
		VALUES ('f1', 'ws', 't-a', 'price', 'Price', 'number', 1, 0)`)

	for workspaceID, want := range map[string]int{"ws": 1, "ws-other": 0} {
		fields, err := w.GetTableFieldsForApp(context.Background(), workspaceID, "t-a")
		if err != nil {
			t.Fatalf("GetTableFieldsForApp: %v", err)
		}

		if len(fields) != want {
			t.Errorf("through %s: got %d fields, want %d", workspaceID, len(fields), want)
		}
	}
}

func TestGetDataTableIDResolvesALinkTableToItsParent(t *testing.T) {
	w := setupTaskLinks(t)

	for _, tc := range []struct{ workspaceID, tableID, want string }{
		{"ws", "t-a", "t-a"},
		{"ws", "l-ab", "t-b"},
		{"ws-other", "l-ab", ""},
		{"ws", "t-missing", ""},
	} {
		got, err := w.GetDataTableID(context.Background(), tc.workspaceID, tc.tableID)
		if err != nil {
			t.Fatalf("GetDataTableID: %v", err)
		}

		if got != tc.want {
			t.Errorf("%s in %s: got %q, want %q", tc.tableID, tc.workspaceID, got, tc.want)
		}
	}
}
