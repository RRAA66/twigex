// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

func seedRoleRuleTargets(t *testing.T) *workspaceRepository {
	t.Helper()
	requireDB(t)
	cleanTables(t,
		"workspace_role_row_rules",
		"workspace_roles",
		"workspace_tables",
	)

	for _, r := range []struct{ id, workspace string }{{"role-a", "w1"}, {"role-b", "w1"}, {"role-c", "w2"}} {
		mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES (?, ?, ?, '')`, r.id, r.workspace, r.id)
	}
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t1', 'w1', 'zz_role_rules', '', 0, 0, '', 0, '', '', 0)`)

	return &workspaceRepository{Db: testDB}
}

func TestUpdateRowRulesForRoleReplacesOnlyThatRolesRowsInItsWorkspace(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()
	mustExec(t, `INSERT INTO workspace_role_row_rules (id, role_id, workspace_id, table_id, field_name, record_id, created_at)
		VALUES ('other-ws', 'role-a', 'w2', 't1', 'client', 'rec-9', 1), ('other-role', 'role-b', 'w1', 't1', 'client', 'rec-9', 1)`)

	if err := w.UpdateRowRulesForRole(ctx, "role-a", "w1", []model.RowRule{{ID: "old", TableID: "t1", FieldName: "client", RecordID: "rec-1"}}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	next := []model.RowRule{
		{ID: "r1", TableID: "t1", FieldName: "client", RecordID: "rec-2"},
		{ID: "r2", TableID: "t1", FieldName: "partner", RecordID: "rec-2"},
	}
	if err := w.UpdateRowRulesForRole(ctx, "role-a", "w1", next); err != nil {
		t.Fatalf("UpdateRowRulesForRole: %v", err)
	}

	got, err := w.GetRowRulesForRole(ctx, "role-a", "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Errorf("role-a rules = %+v, want r1 and r2", got)
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_role_row_rules WHERE id IN ('other-ws', 'other-role')"); n != 2 {
		t.Errorf("rules of another workspace or role were touched: %d left of 2", n)
	}

	dup := slices.Concat(next, []model.RowRule{{ID: "r3", TableID: "t1", FieldName: "client", RecordID: "rec-2"}})
	if err := w.UpdateRowRulesForRole(ctx, "role-a", "w1", dup); err == nil {
		t.Error("the same row rule was stored twice")
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_role_row_rules WHERE role_id = 'role-a' AND workspace_id = 'w1'"); n != 2 {
		t.Errorf("a refused update left role-a with %d rules, want the 2 it had", n)
	}
}
