// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
)

type fakeProjectRoleGuardStore struct {
	fakeAccessWorkspaceStore
	members map[string]string
	groups  []model.WorkspaceGroup
	changed []string
	saved   *model.ProjectWorkspaceRole
}

func (f *fakeProjectRoleGuardStore) GetUserByUserID(userID, _ string) (*model.WorkspaceMember, error) {
	role, ok := f.members[userID]
	if !ok {
		return nil, nil
	}

	return &model.WorkspaceMember{UserID: userID, Role: role}, nil
}

func (f *fakeProjectRoleGuardStore) GetMembers(_ string) ([]model.WorkspaceMember, error) {
	members := make([]model.WorkspaceMember, 0, len(f.members))
	for userID, role := range f.members {
		members = append(members, model.WorkspaceMember{UserID: userID, Role: role})
	}

	return members, nil
}

func (f *fakeProjectRoleGuardStore) GetGroups(context.Context, string) ([]model.WorkspaceGroup, error) {
	return f.groups, nil
}

func (f *fakeProjectRoleGuardStore) GetRoleByID(_, roleID string) (*model.ProjectWorkspaceRole, error) {
	return &model.ProjectWorkspaceRole{ID: roleID, Name: roleID}, nil
}

func (f *fakeProjectRoleGuardStore) CreateRole(role model.ProjectWorkspaceRole) (*model.ProjectWorkspaceRole, error) {
	f.saved = &role

	return &role, nil
}

func (f *fakeProjectRoleGuardStore) UpdateRole(_ string, role *model.ProjectWorkspaceRole) error {
	f.saved = role

	return nil
}

func (f *fakeProjectRoleGuardStore) UpdateMemberRole(_, memberID, _ string, _ model.User) (bool, error) {
	f.changed = append(f.changed, memberID)
	return true, nil
}

func (f *fakeProjectRoleGuardStore) UpdateGroupRoles(_ context.Context, _, groupID string, _ []string) error {
	f.changed = append(f.changed, groupID)
	return nil
}

func projectRoleGuardApp() (*App, *fakeProjectRoleGuardStore) {
	admin := *model.MakeDefaultProjectWorkspaceRoles()[model.ProjectWorkspaceAdminRoleID]

	ws := &fakeProjectRoleGuardStore{
		fakeAccessWorkspaceStore: fakeAccessWorkspaceStore{
			roles: []model.ProjectWorkspaceRole{
				admin,
				{Name: "manager", Permissions: []string{model.PermissionUpdateRoles, model.PermissionAddMemberToWorkspace}},
				{Name: "editor", Permissions: []string{model.PermissionUpdateTask}},
				{Name: model.ProjectWorkspaceUserRoleID},
			},
		},
		members: map[string]string{
			"boss":    model.ProjectWorkspaceAdminRoleID,
			"manager": "manager",
			"member":  model.ProjectWorkspaceUserRoleID,
		},
		groups: []model.WorkspaceGroup{
			{GroupID: "mine", Roles: []string{"editor"}},
			{GroupID: "admins", Roles: []string{model.ProjectWorkspaceAdminRoleID}},
			{GroupID: "team", Roles: []string{"editor"}},
		},
	}

	a := accessApp(&ws.fakeAccessWorkspaceStore)
	a.Store.Workspace = ws
	a.Store.Groups = &fakeUserGroups{of: map[string][]string{"manager": {"mine"}}}
	a.Server.License.Features.Groups = boolPtr(true)
	a.WorkspaceRoles = enterpriseRoles{}

	return a, ws
}

var (
	projectManager = model.User{ID: "manager"}
	projectBoss    = model.User{ID: "boss"}
)

func TestProjectRoleAssignersCannotPromoteThemselvesOrHandOutAdmin(t *testing.T) {
	a, ws := projectRoleGuardApp()

	_, appErr := a.UpdateWorkspaceMemberRole("w1", "manager", "manager editor", projectManager)
	wantForbidden(t, "own roles", "workspace.own_roles", appErr)

	_, appErr = a.UpdateWorkspaceMemberRole("w1", "member", model.ProjectWorkspaceAdminRoleID, projectManager)
	wantForbidden(t, "giving admin", "workspace.admin_role_required", appErr)

	_, appErr = a.UpdateWorkspaceMemberRole("w1", "boss", "editor", projectManager)
	wantForbidden(t, "taking admin away", "workspace.admin_role_required", appErr)

	if len(ws.changed) != 0 {
		t.Fatalf("expected nothing changed, got %v", ws.changed)
	}

	if _, appErr := a.UpdateWorkspaceMemberRole("w1", "member", "editor", projectManager); appErr != nil {
		t.Errorf("ordinary role: %v", appErr)
	}

	if _, appErr := a.UpdateWorkspaceMemberRole("w1", "member", model.ProjectWorkspaceAdminRoleID, projectBoss); appErr != nil {
		t.Errorf("admin giving admin: %v", appErr)
	}
}

func TestProjectRoleAssignersCannotUseGroupsToPromoteThemselves(t *testing.T) {
	a, _ := projectRoleGuardApp()

	wantForbidden(t, "own group", "workspace.own_roles",
		a.UpdateProjectWorkspaceGroupRoles(projectManager, "w1", "mine", []string{"manager"}))

	wantForbidden(t, "admin group", "workspace.admin_role_required",
		a.UpdateProjectWorkspaceGroupRoles(projectManager, "w1", "admins", []string{"editor"}))

	_, appErr := a.AddGroupsToProjectWorkspace(projectManager, "w1", []string{"new"}, []string{model.ProjectWorkspaceAdminRoleID})
	wantForbidden(t, "attaching with admin", "workspace.admin_role_required", appErr)

	if appErr := a.UpdateProjectWorkspaceGroupRoles(projectManager, "w1", "team", []string{"manager"}); appErr != nil {
		t.Errorf("another group: %v", appErr)
	}
}

func TestProjectRoleEditorsCannotEditRolesTheyHoldOrTheAdminRole(t *testing.T) {
	a, _ := projectRoleGuardApp()

	wantForbidden(t, "own role", "workspace.own_role_edit", a.guardProjectRoleEdit(projectManager, "w1", "manager"))

	wantForbidden(t, "admin role", "workspace.admin_role_required",
		a.guardProjectRoleEdit(projectManager, "w1", model.ProjectWorkspaceAdminRoleID))

	if appErr := a.guardProjectRoleEdit(projectManager, "w1", "editor"); appErr != nil {
		t.Errorf("another role: %v", appErr)
	}

	if appErr := a.guardProjectRoleEdit(projectBoss, "w1", model.ProjectWorkspaceAdminRoleID); appErr != nil {
		t.Errorf("admin editing the admin role: %v", appErr)
	}
}

func TestProjectRoleNamesStayUnique(t *testing.T) {
	a, _ := projectRoleGuardApp()

	appErr := a.checkProjectRoleNameFree("w1", "manager")
	if appErr == nil || appErr.Status != http.StatusConflict {
		t.Errorf("duplicate name: want 409, got %v", appErr)
	}

	if appErr := a.checkProjectRoleNameFree("w1", "fresh"); appErr != nil {
		t.Errorf("new name: %v", appErr)
	}
}

func TestWithoutEnterpriseAdminsSwitchMembersBetweenTheBuiltInRoles(t *testing.T) {
	a, ws := projectRoleGuardApp()
	a.WorkspaceRoles = nil
	a.Server.License = nil

	if _, appErr := a.UpdateWorkspaceMemberRole("w1", "member", model.ProjectWorkspaceAdminRoleID, projectBoss); appErr != nil {
		t.Fatalf("making a member admin: %v", appErr)
	}

	ws.members["member"] = model.ProjectWorkspaceAdminRoleID

	if _, appErr := a.UpdateWorkspaceMemberRole("w1", "member", model.ProjectWorkspaceUserRoleID, projectBoss); appErr != nil {
		t.Fatalf("making an admin a user again: %v", appErr)
	}

	ws.members["member"] = model.ProjectWorkspaceUserRoleID

	_, appErr := a.UpdateWorkspaceMemberRole("w1", "member", "editor", projectBoss)
	if appErr == nil || appErr.ID != "workspace.roles_license_required" {
		t.Errorf("a custom role: want workspace.roles_license_required, got %v", appErr)
	}
}

func TestTheLastAdminCannotGiveUpTheAdminRole(t *testing.T) {
	a, _ := projectRoleGuardApp()

	_, appErr := a.UpdateWorkspaceMemberRole("w1", "boss", model.ProjectWorkspaceUserRoleID, projectBoss)
	if appErr == nil || appErr.ID != "workspace.last_admin" {
		t.Errorf("want workspace.last_admin, got %v", appErr)
	}
}

func TestProjectRoleEditorsCannotWidenTablesOfRolesTheyHold(t *testing.T) {
	a, _ := projectRoleGuardApp()
	perms := []model.TablePermission{{ID: "p1", TableID: "t1", Action: model.PermissionDeleteTask}}

	wantForbidden(t, "own role", "workspace.own_role_edit",
		a.UpdateRoleTablePermissions(projectManager, "w1", "manager", perms))

	wantForbidden(t, "admin role", "workspace.admin_role_required",
		a.UpdateRoleTablePermissions(projectManager, "w1", model.ProjectWorkspaceAdminRoleID, perms))
}

type fakeRowRuleGuardStore struct {
	*fakeProjectRoleGuardStore
}

func (fakeRowRuleGuardStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	if tableID == "t-here" {
		return "w1", nil
	}
	return "w2", nil
}

func TestProjectRoleEditorsSaveOnlyValidRowRules(t *testing.T) {
	a, guard := projectRoleGuardApp()
	a.Store.Workspace = fakeRowRuleGuardStore{guard}
	a.ConfigStore = config.ConfigStore{Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}}}
	ctx := context.Background()

	wantForbidden(t, "own role", "workspace.own_role_edit",
		a.UpdateRoleRowRules(ctx, projectManager, "w1", "manager", []model.RowRule{{TableID: "t-here", FieldName: "client", RecordID: "acme"}}))

	for name, rule := range map[string]model.RowRule{
		"a table of another workspace": {TableID: "t-elsewhere", FieldName: "client", RecordID: "acme"},
		"no record":                    {TableID: "t-here", FieldName: "client"},
	} {
		appErr := a.UpdateRoleRowRules(ctx, projectManager, "w1", "editor", []model.RowRule{rule})
		if appErr == nil || appErr.ID != "workspace.row_rules_invalid" {
			t.Errorf("%s: got %v, want workspace.row_rules_invalid", name, appErr)
		}
	}
}

func TestProjectRoleEditorsSaveOnlyValidFieldAccess(t *testing.T) {
	a, guard := projectRoleGuardApp()
	a.Store.Workspace = fakeRowRuleGuardStore{guard}
	a.ConfigStore = config.ConfigStore{Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}}}
	ctx := context.Background()

	wantForbidden(t, "own role", "workspace.own_role_edit",
		a.UpdateRoleFieldPermissions(ctx, projectManager, "w1", "manager", []model.FieldPermission{{TableID: "t-here", FieldName: "cost", Access: "hidden"}}))

	for name, perm := range map[string]model.FieldPermission{
		"a table of another workspace": {TableID: "t-elsewhere", FieldName: "cost", Access: "hidden"},
		"an unknown setting":           {TableID: "t-here", FieldName: "cost", Access: "editable"},
	} {
		appErr := a.UpdateRoleFieldPermissions(ctx, projectManager, "w1", "editor", []model.FieldPermission{perm})
		if appErr == nil || appErr.ID != "workspace.field_permissions_invalid" {
			t.Errorf("%s: got %v, want workspace.field_permissions_invalid", name, appErr)
		}
	}
}

// The store keeps each entry once, so a repeated one is the request's fault,
// not a failure to save.
func TestProjectRoleEditorsCannotSaveAnEntryTwice(t *testing.T) {
	a, guard := projectRoleGuardApp()
	a.Store.Workspace = fakeRowRuleGuardStore{guard}
	a.ConfigStore = config.ConfigStore{Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}}}
	ctx := context.Background()

	checks := map[string]*model.AppError{
		"table permissions": a.UpdateRoleTablePermissions(projectManager, "w1", "editor", []model.TablePermission{
			{TableID: "t-here", Action: "view"}, {TableID: "t-here", Action: "view"},
		}),
		"field access": a.UpdateRoleFieldPermissions(ctx, projectManager, "w1", "editor", []model.FieldPermission{
			{TableID: "t-here", FieldName: "cost", Access: "hidden"}, {TableID: "t-here", FieldName: "cost", Access: "read_only"},
		}),
		"status moves": a.UpdateRoleStatusMoves(ctx, projectManager, "w1", "editor", []model.StatusMove{
			{TableID: "t-here", FromStatus: "a", ToStatus: "b"}, {TableID: "t-here", FromStatus: "a", ToStatus: "b", LocksRow: true},
		}),
		"row rules": a.UpdateRoleRowRules(ctx, projectManager, "w1", "editor", []model.RowRule{
			{TableID: "t-here", FieldName: "client", RecordID: "acme"}, {TableID: "t-here", FieldName: "client", RecordID: "acme"},
		}),
		"app permissions": a.UpdateRoleAppPermissions(ctx, projectManager, "w1", "editor", []model.AppPermission{
			{AppID: "app1", Action: "view"}, {AppID: "app1", Action: "view"},
		}),
	}

	for name, appErr := range checks {
		if appErr == nil || appErr.Status != http.StatusBadRequest {
			t.Errorf("%s: got %v, want 400", name, appErr)
		}
	}
}

type fakeRoleModeStore struct {
	*fakeProjectRoleGuardStore
	changed []string
}

func (f *fakeRoleModeStore) GetRoleByID(_, roleID string) (*model.ProjectWorkspaceRole, error) {
	return &model.ProjectWorkspaceRole{ID: roleID, Name: roleID, PerTableMode: true}, nil
}

func (f *fakeRoleModeStore) UpdateRole(string, *model.ProjectWorkspaceRole) error { return nil }

func (f *fakeRoleModeStore) UpdateTablePermissionsForRole(string, string, []model.TablePermission) error {
	f.changed = append(f.changed, "tables")
	return nil
}

func (f *fakeRoleModeStore) UpdateRowRulesForRole(context.Context, string, string, []model.RowRule) error {
	f.changed = append(f.changed, "row rules")
	return nil
}

func (f *fakeRoleModeStore) UpdateFieldPermissionsForRole(context.Context, string, string, []model.FieldPermission) error {
	f.changed = append(f.changed, "fields")
	return nil
}

func (f *fakeRoleModeStore) UpdateStatusMovesForRole(context.Context, string, string, []model.StatusMove) error {
	f.changed = append(f.changed, "status moves")
	return nil
}

func TestARoleLeavingPerTableModeKeepsItsTableRules(t *testing.T) {
	a, guard := projectRoleGuardApp()
	ws := &fakeRoleModeStore{fakeProjectRoleGuardStore: guard}
	a.Store.Workspace = ws
	a.ConfigStore = config.ConfigStore{Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}}}

	off := false
	if _, appErr := a.UpdateProjectWorkspaceRole(projectBoss, "w1", "editor", model.ProjectWorkspaceRolePatch{PerTableMode: &off}); appErr != nil {
		t.Fatalf("UpdateProjectWorkspaceRole: %v", appErr)
	}

	if len(ws.changed) != 0 {
		t.Errorf("changed the role's %v, want them kept", ws.changed)
	}
}

func TestProjectRoleNamesGetUnderscoresAndDisplayNamesKeepTheirSpaces(t *testing.T) {
	a, ws := projectRoleGuardApp()

	created, appErr := a.CreateProjectWorkspaceRole(projectBoss, "w1", model.ProjectWorkspaceRole{Name: "Order taker", DisplayName: "Order taker"})
	if appErr != nil {
		t.Fatalf("create: %v", appErr)
	}

	if created.Name != "Order_taker" || created.DisplayName != "Order taker" {
		t.Errorf("create: got name %q, display name %q", created.Name, created.DisplayName)
	}

	appErr = a.checkProjectRoleNameFree("w1", "manager")
	if appErr == nil {
		t.Error("an existing name must stay taken")
	}

	displayName := "Order taker 2"

	_, appErr = a.UpdateProjectWorkspaceRole(projectBoss, "w1", "editor", model.ProjectWorkspaceRolePatch{DisplayName: &displayName})
	if appErr != nil {
		t.Fatalf("update: %v", appErr)
	}

	if ws.saved.DisplayName != "Order taker 2" {
		t.Errorf("update: got display name %q", ws.saved.DisplayName)
	}
}
