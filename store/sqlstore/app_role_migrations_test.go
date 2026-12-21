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

	runMigrationFile(t, "117_create_workspace_apps.up.sql")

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

func TestAppSubmissionIndexesMigrationIndexesSessionsAndRows(t *testing.T) {
	requireDB(t)

	for _, idx := range []struct{ table, name, columns string }{
		{"workspace_app_sessions", "idx_app_sessions_app_submitted", "app_id,submitted_at,id"},
		{"workspace_app_submissions", "idx_app_submissions_task", "task_id"},
	} {
		var columns string
		err := testDB.QueryRow(`SELECT GROUP_CONCAT(column_name ORDER BY seq_in_index) FROM information_schema.statistics
			WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?`, idx.table, idx.name).Scan(&columns)
		if err != nil || columns != idx.columns {
			t.Errorf("%s.%s columns = %q (%v), want %s", idx.table, idx.name, columns, err, idx.columns)
		}
	}
}
