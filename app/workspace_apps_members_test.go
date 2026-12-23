// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

type fakeAppMemberStore struct {
	*fakeAppExportStore
	workspaceMembers map[string]bool
}

func (f *fakeAppMemberStore) IsMember(_, userID string) (bool, error) {
	return f.workspaceMembers[userID], nil
}

func (f *fakeAppMemberStore) UserHasAnyGroupAccess(string, string) (bool, error) {
	return false, nil
}

func (f *fakeAppMemberStore) GetUserByUserID(userID, _ string) (*model.WorkspaceMember, error) {
	if userID == "admin" {
		return &model.WorkspaceMember{Role: "admin"}, nil
	}
	return nil, nil
}

func (f *fakeAppMemberStore) GetRolesByName([]string, string) ([]model.ProjectWorkspaceRole, error) {
	return []model.ProjectWorkspaceRole{{ID: "r-admin", Name: "admin", Permissions: []string{model.PermissionDeleteWorkspaceMember}}}, nil
}

func appMemberApp() (*App, *fakeAppMemberStore) {
	ws := &fakeAppMemberStore{
		fakeAppExportStore: &fakeAppExportStore{
			app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"},
		},
		workspaceMembers: map[string]bool{},
	}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.ConfigStore.Config.FeatureFlags.AppBuilder = model.NewBool(true)

	return a, ws
}

func TestAppSubmissionsRefusedToAFormerWorkspaceMember(t *testing.T) {
	a, _ := appMemberApp()

	_, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "gone"}, 10, 0, 0, 0)
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}
}

func TestAppSubmissionsRefusedToAnAppMemberWithoutGrid(t *testing.T) {
	ws := &fakeAppExportStore{
		app:        &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"},
		memberRole: noGridRole,
	}
	a := exportAppTestApp(ws)
	user := model.User{ID: "u2"}

	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", user, 10, 0, 0, 0); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("sessions: want 403, got %v", appErr)
	}

	if _, appErr := exportAppCSV(a, user, 0, 0, "UTC", ""); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("export: want 403, got %v", appErr)
	}
}
