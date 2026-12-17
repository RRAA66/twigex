// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type fakeAppVisibilityStore struct {
	fakeAppExportStore
	apps []model.WorkspaceApp
	// userID -> workspace membership.
	workspaceMembers map[string]bool
}

func (f *fakeAppVisibilityStore) IsMember(_, userID string) (bool, error) {
	return f.workspaceMembers[userID], nil
}

func (f *fakeAppVisibilityStore) UserHasAnyGroupAccess(string, string) (bool, error) {
	return false, nil
}

func (f *fakeAppVisibilityStore) GetAppsByWorkspace(context.Context, string) ([]model.WorkspaceApp, error) {
	return f.apps, nil
}

// Every real role carries views_grid, so the baseline check passes for any
// role named here.
func (f *fakeAppVisibilityStore) GetRolesByName(names []string, workspaceID string) ([]model.ProjectWorkspaceRole, error) {
	roles, err := f.fakeAppExportStore.GetRolesByName(names, workspaceID)
	for i := range roles {
		roles[i].Permissions = append(roles[i].Permissions, model.PermissionViewGrid)
	}
	return roles, err
}

func TestGetWorkspaceApp_HiddenFromNonWorkspaceMember(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	_, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr == nil {
		t.Fatal("expected someone outside the workspace to be denied, got no error")
	}
	if appErr.Status != http.StatusForbidden {
		t.Errorf("got status %d, want %d", appErr.Status, http.StatusForbidden)
	}
}

// Who may use an app is set on workspace roles, so an app still stored as
// members_only opens for every workspace member without an app_members row.
func TestGetWorkspaceApp_MembersOnlyAppVisibleToWorkspaceMember(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		workspaceMembers:   map[string]bool{"u1": true},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	app, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("expected a workspace member to see the app, got error: %+v", appErr)
	}
	if app == nil || app.ID != "app1" {
		t.Errorf("got %+v, want app1", app)
	}
}

type hideOneAppAccess struct {
	openAccess
	hiddenAppID string
}

func (h hideOneAppAccess) AppVisible(appID string) bool { return appID != h.hiddenAppID }

// The list drops only the apps the member's roles hide, rather than denying
// the whole request.
func TestGetWorkspaceApps_DropsAppsHiddenByRoles(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		apps: []model.WorkspaceApp{
			{ID: "app-shown", WorkspaceID: "ws1"},
			{ID: "app-hidden", WorkspaceID: "ws1"},
		},
		workspaceMembers: map[string]bool{"u1": true},
	}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.WorkspaceRoles = hideOneAppRoles{hideOneAppAccess{hiddenAppID: "app-hidden"}}

	apps, appErr := a.GetWorkspaceApps(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(apps) != 1 || apps[0].ID != "app-shown" {
		t.Errorf("got %+v, want only app-shown", apps)
	}
}

type hideOneAppRoles struct{ access hideOneAppAccess }

func (h hideOneAppRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return h.access }

func TestGetWorkspaceApp_VisibleToWorkspaceMemberWithoutAppMembership(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		workspaceMembers:   map[string]bool{"u1": true},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	app, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("expected a workspace member to see an app without being an app member, got error: %+v", appErr)
	}
	if app == nil || app.ID != "app1" {
		t.Errorf("got %+v, want app1", app)
	}
}

func TestGetWorkspaceApps_IncludesEveryAppForNonAppMember(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		apps: []model.WorkspaceApp{
			{ID: "app-workspace", WorkspaceID: "ws1"},
			{ID: "app-members-only", WorkspaceID: "ws1"},
		},
		workspaceMembers: map[string]bool{"u1": true},
	}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	apps, appErr := a.GetWorkspaceApps(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(apps) != 2 {
		t.Errorf("got %+v, want both apps: members_only no longer needs an app_members row", apps)
	}
}

type countingAppListStore struct {
	*fakeAppVisibilityStore
	tableReads, appPermReads, memberReads int
}

func (f *countingAppListStore) GetAllTablesBasic(string) ([]model.WorkspaceTable, error) {
	f.tableReads++
	return []model.WorkspaceTable{{ID: "t1"}}, nil
}

func (f *countingAppListStore) GetAppPermissionsForRoles(context.Context, []string, string) ([]model.AppPermission, error) {
	f.appPermReads++
	return nil, nil
}

func (f *countingAppListStore) IsMember(workspaceID, userID string) (bool, error) {
	f.memberReads++
	return f.fakeAppVisibilityStore.IsMember(workspaceID, userID)
}

func TestGetWorkspaceApps_ReadsAccessOnceForAllApps(t *testing.T) {
	var apps []model.WorkspaceApp
	for _, id := range []string{"a1", "a2", "a3", "a4"} {
		apps = append(apps, model.WorkspaceApp{ID: id, WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{{ID: "s-" + id, WorkspaceID: "ws1", TableID: "t1"}}})
	}
	ws := &countingAppListStore{fakeAppVisibilityStore: &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		apps:               apps,
		workspaceMembers:   map[string]bool{"u1": true},
	}}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	got, appErr := a.GetWorkspaceApps(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(got) != 4 || len(got[3].Sections) != 1 {
		t.Fatalf("got %+v, want all four apps with their section", got)
	}

	if ws.tableReads != 1 || ws.appPermReads != 1 || ws.memberReads != 1 {
		t.Errorf("read tables %d, app permissions %d and membership %d times, want once each", ws.tableReads, ws.appPermReads, ws.memberReads)
	}
}

// Without update_app a member who may open the app gets the sections filling
// it in needs.
func TestGetWorkspaceApp_WithoutUpdateAppGivesWhatFillingNeeds(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		workspaceMembers:   map[string]bool{"u1": true},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
		{ID: "open", TableID: "t1", SectionType: "list"},
		{ID: "also-open", TableID: "t1", SectionType: "list"},
	}}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	app, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetWorkspaceApp: %v", appErr)
	}
	if got := sectionIDs(app); !slices.Equal(got, []string{"open", "also-open"}) {
		t.Fatalf("sections = %v, want both", got)
	}
}

func TestGetWorkspaceApps_LeavesOutFieldsTheRoleHides(t *testing.T) {
	ws := &countingAppListStore{fakeAppVisibilityStore: &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		apps: []model.WorkspaceApp{{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{{
			ID: "s1", WorkspaceID: "ws1", TableID: "t1", SectionType: "form",
			Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "name", Label: "Name", Visible: true},
				{HeaderName: "cost_price", Label: "Cost", Visible: true},
			},
		}}}},
		workspaceMembers: map[string]bool{"u1": true},
	}}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"cost_price": model.FieldAccessHidden}}}

	apps, appErr := a.GetWorkspaceApps(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetWorkspaceApps: %v", appErr)
	}

	fields := apps[0].Sections[0].Fields
	if len(fields) != 1 || fields[0].HeaderName != "name" {
		t.Errorf("fields = %+v, want only name", fields)
	}
}
