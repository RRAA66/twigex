// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"testing"

	"github.com/twigex/twigex/model"
)

type fakeAppMemberStore struct {
	*fakeAppExportStore
	workspaceMembers map[string]bool
	removedFromApps  []string
	removeErr        error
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

func (f *fakeAppMemberStore) DeleteMember(string, string) (bool, error) {
	return true, nil
}

func (f *fakeAppMemberStore) RemoveUserFromWorkspaceApps(_ context.Context, _, userID string) error {
	f.removedFromApps = append(f.removedFromApps, userID)
	return f.removeErr
}

func appMemberApp() (*App, *fakeAppMemberStore) {
	ws := &fakeAppMemberStore{
		fakeAppExportStore: &fakeAppExportStore{
			app:                   &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"},
			appMembers:            map[string]int{"gone": 0},
			appMembersCanViewSubs: map[string]bool{"gone": true},
		},
		workspaceMembers: map[string]bool{},
	}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.ConfigStore.Config.FeatureFlags.AppBuilder = model.NewBool(true)

	return a, ws
}

func TestDeleteWorkspaceMemberTakesThemOffTheApps(t *testing.T) {
	a, ws := appMemberApp()

	if _, appErr := a.DeleteWorkspaceMember("ws1", "gone", model.User{ID: "admin"}); appErr != nil {
		t.Fatalf("DeleteWorkspaceMember: %v", appErr)
	}

	if len(ws.removedFromApps) != 1 || ws.removedFromApps[0] != "gone" {
		t.Errorf("removed %v from the workspace's apps, want [gone]", ws.removedFromApps)
	}
}

func TestDeleteWorkspaceMemberLeavesTheAppsAloneWithAppBuilderOff(t *testing.T) {
	a, ws := appMemberApp()
	a.ConfigStore.Config.FeatureFlags.AppBuilder = model.NewBool(false)

	if _, appErr := a.DeleteWorkspaceMember("ws1", "gone", model.User{ID: "admin"}); appErr != nil {
		t.Fatalf("DeleteWorkspaceMember: %v", appErr)
	}

	if len(ws.removedFromApps) != 0 {
		t.Errorf("removed %v from apps with App Builder off, want nothing", ws.removedFromApps)
	}
}

func TestDeleteWorkspaceMemberSucceedsWhenTheAppCleanupFails(t *testing.T) {
	a, ws := appMemberApp()
	ws.removeErr = errors.New("database is down")

	if _, appErr := a.DeleteWorkspaceMember("ws1", "gone", model.User{ID: "admin"}); appErr != nil {
		t.Fatalf("got %v, want the member removed and the cleanup failure only logged", appErr)
	}
}
