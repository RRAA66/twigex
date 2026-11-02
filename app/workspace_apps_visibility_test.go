// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

// Extends fakeAppExportStore (workspace_apps_export_test.go) with per-app
// membership and multi-app listing — fakeAppExportStore's own IsAppMember
// keys only on userID, which is fine for its single-app tests but not for
// GetWorkspaceApps, which must tell several apps' membership apart.
type fakeAppVisibilityStore struct {
	fakeAppExportStore
	apps []model.WorkspaceApp
	// appID -> userID -> (canViewSubmissions, level); absence means not a member.
	membership map[string]map[string]struct {
		canView bool
		level   int
	}
	// userID -> workspace membership, for the AccessMode == "workspace" path.
	workspaceMembers map[string]bool
}

func (f *fakeAppVisibilityStore) IsAppMember(_ context.Context, appID, userID string) (bool, bool, int, error) {
	m, ok := f.membership[appID][userID]
	if !ok {
		return false, false, 0, nil
	}
	return true, m.canView, m.level, nil
}

func (f *fakeAppVisibilityStore) IsMember(_, userID string) (bool, error) {
	return f.workspaceMembers[userID], nil
}

func (f *fakeAppVisibilityStore) GetAppsByWorkspace(context.Context, string) ([]model.WorkspaceApp, error) {
	return f.apps, nil
}

// Every real workspace role (including the default "user" role) carries
// views_grid, so GetWorkspaceApp/GetWorkspaceApps' baseline permission check
// passes for any named role here — these tests are about the app_members
// gate specifically, not workspace role resolution.
func (f *fakeAppVisibilityStore) GetRolesByName(names []string, workspaceID string) ([]model.ProjectWorkspaceRole, error) {
	roles, err := f.fakeAppExportStore.GetRolesByName(names, workspaceID)
	for i := range roles {
		roles[i].Permissions = append(roles[i].Permissions, model.PermissionViewGrid)
	}
	return roles, err
}

// An app a user can view grids in (every workspace role normally can) but
// was never added to as an app_members row must stay invisible — being able
// to see the workspace's data is not the same as being allowed to see every
// app built on it.
func TestGetWorkspaceApp_HiddenWithoutMembership(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		membership: map[string]map[string]struct {
			canView bool
			level   int
		}{},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", AccessMode: "members_only"}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	_, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr == nil {
		t.Fatal("expected a non-member to be denied, got no error")
	}
	if appErr.Status != http.StatusForbidden {
		t.Errorf("got status %d, want %d", appErr.Status, http.StatusForbidden)
	}
}

func TestGetWorkspaceApp_VisibleToAppMember(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		membership: map[string]map[string]struct {
			canView bool
			level   int
		}{
			"app1": {"u1": {canView: false, level: 10}},
		},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", AccessMode: "members_only"}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	app, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("expected an app member to see the app, got error: %+v", appErr)
	}
	if app == nil || app.ID != "app1" {
		t.Errorf("got %+v, want app1", app)
	}
}

// The list must drop apps the caller isn't a member of rather than denying
// the whole request, so the apps they *are* members of still show up.
func TestGetWorkspaceApps_FiltersToMembershipOnly(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		apps: []model.WorkspaceApp{
			{ID: "app-mine", WorkspaceID: "ws1", AccessMode: "members_only"},
			{ID: "app-not-mine", WorkspaceID: "ws1", AccessMode: "members_only"},
		},
		membership: map[string]map[string]struct {
			canView bool
			level   int
		}{
			"app-mine": {"u1": {canView: true, level: 127}},
		},
	}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	apps, appErr := a.GetWorkspaceApps(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(apps) != 1 || apps[0].ID != "app-mine" {
		t.Errorf("got %+v, want only app-mine", apps)
	}
}

// AccessMode "workspace" means any workspace member can see the app, with or
// without an app_members row — "members_only" is the one mode that requires
// membership, not the other way around.
func TestGetWorkspaceApp_VisibleToWorkspaceMemberWithoutAppMembership(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		membership: map[string]map[string]struct {
			canView bool
			level   int
		}{},
		workspaceMembers: map[string]bool{"u1": true},
	}
	ws.app = &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", AccessMode: "workspace"}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	app, appErr := a.GetWorkspaceApp(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("expected a workspace member to see a workspace-mode app without being an app member, got error: %+v", appErr)
	}
	if app == nil || app.ID != "app1" {
		t.Errorf("got %+v, want app1", app)
	}
}

func TestGetWorkspaceApps_IncludesWorkspaceModeAppForNonAppMember(t *testing.T) {
	ws := &fakeAppVisibilityStore{
		fakeAppExportStore: fakeAppExportStore{memberRole: "member"},
		apps: []model.WorkspaceApp{
			{ID: "app-workspace", WorkspaceID: "ws1", AccessMode: "workspace"},
			{ID: "app-members-only", WorkspaceID: "ws1", AccessMode: "members_only"},
		},
		membership: map[string]map[string]struct {
			canView bool
			level   int
		}{},
		workspaceMembers: map[string]bool{"u1": true},
	}
	a := exportAppTestApp(&ws.fakeAppExportStore)
	a.Store.Workspace = ws

	apps, appErr := a.GetWorkspaceApps(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(apps) != 1 || apps[0].ID != "app-workspace" {
		t.Errorf("got %+v, want only app-workspace", apps)
	}
}
