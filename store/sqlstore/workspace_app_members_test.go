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
