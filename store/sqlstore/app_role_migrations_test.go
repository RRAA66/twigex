// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"testing"
)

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
