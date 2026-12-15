// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

func seedRoleRuleTargets(t *testing.T) *workspaceRepository {
	t.Helper()
	requireDB(t)
	cleanTables(t,
		"workspace_app_permissions",
		"workspace_role_row_rules",
		"workspace_field_permissions",
		"workspace_role_status_moves",
		"workspace_roles",
		"workspace_apps",
		"workspace_tables",
	)

	for _, r := range []struct{ id, workspace string }{{"role-a", "w1"}, {"role-b", "w1"}, {"role-c", "w2"}} {
		mustExec(t, `INSERT INTO workspace_roles (id, workspace_id, name, permissions) VALUES (?, ?, ?, '')`, r.id, r.workspace, r.id)
	}
	for _, id := range []string{"app-1", "app-2"} {
		mustExec(t, `INSERT INTO workspace_apps (id, workspace_id) VALUES (?, 'w1')`, id)
	}
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t1', 'w1', 'zz_role_rules', '', 0, 0, '', 0, '', '', 0)`)

	return &workspaceRepository{Db: testDB}
}

func TestUpdateAppPermissionsForRoleReplacesOnlyThatRolesRows(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()

	for _, role := range []string{"role-a", "role-b"} {
		if err := w.UpdateAppPermissionsForRole(ctx, role, "w1", []model.AppPermission{{ID: "old-" + role, AppID: "app-1", Action: "view"}}); err != nil {
			t.Fatalf("seed %s: %v", role, err)
		}
	}

	next := []model.AppPermission{{ID: "new-1", AppID: "app-1", Action: "submit", Level: 2}, {ID: "new-2", AppID: "app-2", Action: "view"}}
	if err := w.UpdateAppPermissionsForRole(ctx, "role-a", "w1", next); err != nil {
		t.Fatalf("UpdateAppPermissionsForRole: %v", err)
	}

	got, err := w.GetAppPermissionsForRole(ctx, "role-a", "w1")
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(got))
	for _, p := range got {
		ids = append(ids, p.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"new-1", "new-2"}) {
		t.Errorf("role-a permissions = %v, want only the new ones", ids)
	}

	both, err := w.GetAppPermissionsForRoles(ctx, []string{"role-a", "role-b"}, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(both) != 3 {
		t.Errorf("role-a and role-b hold %d permissions, want 3", len(both))
	}

	dup := []model.AppPermission{{ID: "d1", AppID: "app-1", Action: "view"}, {ID: "d2", AppID: "app-1", Action: "view"}}
	if err := w.UpdateAppPermissionsForRole(ctx, "role-a", "w1", dup); err == nil {
		t.Error("the same app action was stored twice")
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_app_permissions WHERE role_id = 'role-a'"); n != 2 {
		t.Errorf("a refused update left role-a with %d permissions, want the 2 it had", n)
	}
}

func TestUpdateAppPermissionsForRoleStoresNoLevel(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()

	if err := w.UpdateAppPermissionsForRole(ctx, "role-a", "w1", []model.AppPermission{{ID: "p1", AppID: "app-1", Action: "view", Level: 3}}); err != nil {
		t.Fatalf("UpdateAppPermissionsForRole: %v", err)
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_app_permissions WHERE role_id = 'role-a' AND level <> 0"); n != 0 {
		t.Errorf("%d permissions stored a level, want none", n)
	}

	mustExec(t, `UPDATE workspace_app_permissions SET level = 4 WHERE id = 'p1'`)
	got, err := w.GetAppPermissionsForRoles(ctx, []string{"role-a"}, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Level != 0 {
		t.Errorf("read %+v, want the stored level left unread", got)
	}
}

func TestRoleKeepsItsAppsCustomSetting(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()

	if _, err := w.CreateRole(model.ProjectWorkspaceRole{ID: "role-custom", Name: "custom", WorkspaceID: "w9", AppsCustom: true}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	role, err := w.GetRoleByID("w9", "role-custom")
	if err != nil {
		t.Fatalf("GetRoleByID: %v", err)
	}
	if !role.AppsCustom {
		t.Error("GetRoleByID lost the Custom apps setting")
	}

	all, err := w.GetRoles("w9")
	if err != nil {
		t.Fatalf("GetRoles: %v", err)
	}
	if i := slices.IndexFunc(all, func(r model.ProjectWorkspaceRole) bool { return r.ID == "role-custom" }); i < 0 || !all[i].AppsCustom {
		t.Error("GetRoles lost the Custom apps setting")
	}

	byName, err := w.GetRolesByName([]string{"custom"}, "w9")
	if err != nil {
		t.Fatalf("GetRolesByName: %v", err)
	}
	if len(byName) != 1 || !byName[0].AppsCustom {
		t.Error("GetRolesByName lost the Custom apps setting")
	}

	byWorkspace, err := w.GetRolesForWorkspaces(ctx, []string{"w9"})
	if err != nil {
		t.Fatalf("GetRolesForWorkspaces: %v", err)
	}
	if i := slices.IndexFunc(byWorkspace["w9"], func(r model.ProjectWorkspaceRole) bool { return r.ID == "role-custom" }); i < 0 || !byWorkspace["w9"][i].AppsCustom {
		t.Error("GetRolesForWorkspaces lost the Custom apps setting")
	}

	role.AppsCustom = false
	if err := w.UpdateRole("w9", role); err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}

	role, err = w.GetRoleByID("w9", "role-custom")
	if err != nil {
		t.Fatalf("GetRoleByID: %v", err)
	}
	if role.AppsCustom {
		t.Error("switching the role to All apps was not saved")
	}
}

func TestCustomAppsRoleStaysCustomWhenItsAppsAreDeleted(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()

	if _, err := w.CreateRole(model.ProjectWorkspaceRole{ID: "role-custom", Name: "custom", WorkspaceID: "w1", AppsCustom: true}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	var appIDs []string
	var perms []model.AppPermission
	for i := range 10 {
		id := fmt.Sprintf("app-c%d", i)
		mustExec(t, `INSERT INTO workspace_apps (id, workspace_id) VALUES (?, 'w1')`, id)
		appIDs = append(appIDs, id)
		perms = append(perms, model.AppPermission{ID: model.NewID(), AppID: id, Action: model.AppActionView})
	}

	if err := w.UpdateAppPermissionsForRole(ctx, "role-custom", "w1", perms); err != nil {
		t.Fatalf("UpdateAppPermissionsForRole: %v", err)
	}

	assertCustom := func(wantApps int) {
		t.Helper()

		role, err := w.GetRoleByID("w1", "role-custom")
		if err != nil {
			t.Fatalf("GetRoleByID: %v", err)
		}
		if !role.AppsCustom {
			t.Errorf("with %d apps left the role is no longer Custom", wantApps)
		}

		got, err := w.GetAppPermissionsForRole(ctx, "role-custom", "w1")
		if err != nil {
			t.Fatalf("GetAppPermissionsForRole: %v", err)
		}
		if len(got) != wantApps {
			t.Errorf("role holds %d app permissions, want %d", len(got), wantApps)
		}
	}

	if _, err := w.DeleteApp(ctx, appIDs[0], "w1"); err != nil {
		t.Fatalf("DeleteApp: %v", err)
	}
	assertCustom(9)

	for _, id := range appIDs[1:] {
		if _, err := w.DeleteApp(ctx, id, "w1"); err != nil {
			t.Fatalf("DeleteApp: %v", err)
		}
	}
	assertCustom(0)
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

func TestUpdateFieldPermissionsForRoleReplacesOnlyThatRolesRows(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()

	for _, role := range []string{"role-a", "role-b"} {
		if err := w.UpdateFieldPermissionsForRole(ctx, role, "w1", []model.FieldPermission{{ID: "old-" + role, TableID: "t1", FieldName: "price", Access: model.FieldAccessHidden}}); err != nil {
			t.Fatalf("seed %s: %v", role, err)
		}
	}

	next := []model.FieldPermission{{ID: "f1", TableID: "t1", FieldName: "cost", Access: model.FieldAccessReadOnly}}
	if err := w.UpdateFieldPermissionsForRole(ctx, "role-a", "w1", next); err != nil {
		t.Fatalf("UpdateFieldPermissionsForRole: %v", err)
	}

	got, err := w.GetFieldPermissionsForRole(ctx, "role-a", "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "f1" || got[0].Access != model.FieldAccessReadOnly {
		t.Errorf("role-a field permissions = %+v, want only f1", got)
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_field_permissions WHERE role_id = 'role-b'"); n != 1 {
		t.Errorf("role-b holds %d field permissions, want its 1", n)
	}

	dup := slices.Concat(next, []model.FieldPermission{{ID: "f2", TableID: "t1", FieldName: "cost", Access: model.FieldAccessHidden}})
	if err := w.UpdateFieldPermissionsForRole(ctx, "role-a", "w1", dup); err == nil {
		t.Error("one field got two permissions")
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_field_permissions WHERE role_id = 'role-a'"); n != 1 {
		t.Errorf("a refused update left role-a with %d field permissions, want the 1 it had", n)
	}
}

func TestUpdateStatusMovesForRoleReplacesOnlyThatRolesRows(t *testing.T) {
	w := seedRoleRuleTargets(t)
	ctx := context.Background()

	for _, role := range []string{"role-a", "role-b"} {
		if err := w.UpdateStatusMovesForRole(ctx, role, "w1", []model.StatusMove{{ID: "old-" + role, TableID: "t1", FromStatus: "s1", ToStatus: "s2"}}); err != nil {
			t.Fatalf("seed %s: %v", role, err)
		}
	}

	next := []model.StatusMove{
		{ID: "m1", TableID: "t1", FromStatus: "", ToStatus: "s1"},
		{ID: "m2", TableID: "t1", FromStatus: "s1", ToStatus: "s3", LocksRow: true},
	}
	if err := w.UpdateStatusMovesForRole(ctx, "role-a", "w1", next); err != nil {
		t.Fatalf("UpdateStatusMovesForRole: %v", err)
	}

	got, err := w.GetStatusMovesForRole(ctx, "role-a", "w1")
	if err != nil {
		t.Fatal(err)
	}
	locks := map[string]bool{}
	for _, m := range got {
		locks[m.ID] = m.LocksRow
	}
	if len(got) != 2 || locks["m1"] || !locks["m2"] {
		t.Errorf("role-a moves = %+v, want m1 and a locking m2", got)
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_role_status_moves WHERE role_id = 'role-b'"); n != 1 {
		t.Errorf("role-b holds %d moves, want its 1", n)
	}

	dup := slices.Concat(next, []model.StatusMove{{ID: "m3", TableID: "t1", FromStatus: "s1", ToStatus: "s3"}})
	if err := w.UpdateStatusMovesForRole(ctx, "role-a", "w1", dup); err == nil {
		t.Error("the same move was stored twice")
	}
	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_role_status_moves WHERE role_id = 'role-a'"); n != 2 {
		t.Errorf("a refused update left role-a with %d moves, want the 2 it had", n)
	}
}
