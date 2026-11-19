// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/twigex/twigex/db"
)

func runMigrationFile(t *testing.T, name string) {
	t.Helper()
	body, err := db.FS.ReadFile("mysql/" + name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}

	for _, stmt := range strings.Split(string(body), ";") {
		if strings.TrimSpace(stmt) != "" {
			mustExec(t, stmt)
		}
	}
}

func TestBackfillAdminEditLockedFieldsCoversEveryAdminRole(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_roles")

	for _, r := range []struct {
		id, name    string
		permissions sql.NullString
	}{
		{"r-spaced", "admin", sql.NullString{String: "views_grid update_task", Valid: true}},
		{"r-null", "admin", sql.NullString{}},
		{"r-empty", "admin", sql.NullString{String: "", Valid: true}},
		{"r-has", "admin", sql.NullString{String: "edit_locked_fields views_grid", Valid: true}},
		{"r-user", "user", sql.NullString{String: "views_grid", Valid: true}},
	} {
		mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES (?, 'w1', ?, ?)`, r.id, r.name, r.permissions)
	}

	runMigrationFile(t, "129_backfill_admin_edit_locked_fields.up.sql")

	for id, want := range map[string]string{
		"r-spaced": "views_grid update_task edit_locked_fields",
		"r-null":   "edit_locked_fields",
		"r-empty":  "edit_locked_fields",
		"r-has":    "edit_locked_fields views_grid",
		"r-user":   "views_grid",
	} {
		var got sql.NullString
		if err := testDB.QueryRow("SELECT permissions FROM workspace_roles WHERE id = ?", id).Scan(&got); err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		if got.String != want {
			t.Errorf("%s permissions = %q, want %q", id, got.String, want)
		}
	}
}

func TestBackfillAdminAppPermissionsCoversEveryAdminRole(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_roles")

	for _, r := range []struct {
		id, name    string
		permissions sql.NullString
	}{
		{"r-spaced", "admin", sql.NullString{String: "views_grid update_task", Valid: true}},
		{"r-null", "admin", sql.NullString{}},
		{"r-empty", "admin", sql.NullString{String: "", Valid: true}},
		{"r-some", "admin", sql.NullString{String: "update_app views_grid", Valid: true}},
		{"r-user", "user", sql.NullString{String: "views_grid", Valid: true}},
	} {
		mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES (?, 'w1', ?, ?)`, r.id, r.name, r.permissions)
	}

	runMigrationFile(t, "136_add_app_permissions_to_admin.up.sql")

	for id, want := range map[string]string{
		"r-spaced": "views_grid update_task create_app update_app delete_app",
		"r-null":   "create_app update_app delete_app",
		"r-empty":  "create_app update_app delete_app",
		"r-some":   "update_app views_grid create_app delete_app",
		"r-user":   "views_grid",
	} {
		var got sql.NullString
		if err := testDB.QueryRow("SELECT permissions FROM workspace_roles WHERE id = ?", id).Scan(&got); err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		if got.String != want {
			t.Errorf("%s permissions = %q, want %q", id, got.String, want)
		}
	}
}

func TestAppPermissionsMigrationMarksRolesWithAppEntriesCustom(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_app_permissions", "workspace_roles", "workspace_apps")

	// Run 131 again as on a database that applied it before the column existed.
	mustExec(t, `ALTER TABLE workspace_roles DROP COLUMN apps_custom`)
	t.Cleanup(func() {
		_, _ = testDB.Exec(`ALTER TABLE workspace_roles ADD COLUMN apps_custom TINYINT(1) NOT NULL DEFAULT 0`)
	})

	for _, r := range []struct {
		id          string
		permissions sql.NullString
	}{
		{"r-apps", sql.NullString{String: "views_grid update_task", Valid: true}},
		{"r-null-apps", sql.NullString{}},
		{"r-hidden-only", sql.NullString{String: "", Valid: true}},
		{"r-none", sql.NullString{String: "views_grid", Valid: true}},
		{"r-null-none", sql.NullString{}},
	} {
		mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES (?, 'w1', ?, ?)`, r.id, r.id, r.permissions)
	}

	mustExec(t, `INSERT INTO workspace_apps (id, workspace_id) VALUES ('app-1', 'w1')`)
	for _, p := range []struct{ id, role, action string }{
		{"p1", "r-apps", "view"},
		{"p2", "r-null-apps", "view"},
		{"p3", "r-hidden-only", "hidden"},
	} {
		mustExec(t, `INSERT INTO workspace_app_permissions (id, role_id, workspace_id, app_id, action, level, created_at, updated_at)
			VALUES (?, ?, 'w1', 'app-1', ?, 0, 1, 1)`, p.id, p.role, p.action)
	}

	runMigrationFile(t, "132_create_workspace_app_permissions.up.sql")

	for id, want := range map[string]bool{
		"r-apps":        true,
		"r-null-apps":   true,
		"r-hidden-only": true,
		"r-none":        false,
		"r-null-none":   false,
	} {
		var got bool
		if err := testDB.QueryRow("SELECT apps_custom FROM workspace_roles WHERE id = ?", id).Scan(&got); err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		if got != want {
			t.Errorf("%s apps_custom = %v, want %v", id, got, want)
		}
	}

	var permissions sql.NullString
	if err := testDB.QueryRow("SELECT permissions FROM workspace_roles WHERE id = 'r-apps'").Scan(&permissions); err != nil {
		t.Fatal(err)
	}
	if permissions.String != "views_grid update_task" {
		t.Errorf("the migration changed the role's permissions to %q", permissions.String)
	}
}

func TestRowRulesKeepTheSameRecordUnderTwoFields(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_role_row_rules", "workspace_roles", "workspace_tables")
	mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES ('role', 'w1', 'sales', '')`)
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t1', 'w1', 'zz_rr', '', 0, 0, '', 0, '', '', 0)`)

	for _, field := range []string{"client", "partner"} {
		if _, err := testDB.Exec(`INSERT INTO workspace_role_row_rules (id, role_id, workspace_id, table_id, field_name, record_id, created_at)
			VALUES (?, 'role', 'w1', 't1', ?, 'rec-1', 1)`, "rule-"+field, field); err != nil {
			t.Errorf("rule on %s: %v", field, err)
		}
	}

	if _, err := testDB.Exec(`INSERT INTO workspace_role_row_rules (id, role_id, workspace_id, table_id, field_name, record_id, created_at)
		VALUES ('rule-dup', 'role', 'w1', 't1', 'client', 'rec-1', 1)`); err == nil {
		t.Error("the same rule was stored twice")
	}
}

func TestNewWorkspaceTablesRecordWhenTheyWereCreated(t *testing.T) {
	w := seedLinkWorkspace(t)
	tasks := createLinkTestTable(t, w, "tasks", "")
	other := createLinkTestTable(t, w, "other", "")
	createLinkTestField(t, w, tasks, "project", "link", other, true)
	createLinkTestField(t, w, tasks, "stage", "single select", "", false)

	var tables, undated int
	if err := testDB.QueryRow("SELECT COUNT(*), COALESCE(SUM(created_at = 0), 0) FROM workspace_tables").Scan(&tables, &undated); err != nil {
		t.Fatal(err)
	}
	if tables < 6 || undated != 0 {
		t.Errorf("%d of %d new tables have no created_at", undated, tables)
	}
}
