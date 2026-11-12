// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

type fakeAppCreateStore struct {
	*fakeAppExportStore
	tablesOf map[string]string // table id -> its workspace
	created  bool
}

func (f *fakeAppCreateStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	return []model.ProjectWorkspaceRole{{ID: "r-admin", Name: "admin", Permissions: []string{model.PermissionCreateApp, model.PermissionViewGrid}}}, nil
}

func (f *fakeAppCreateStore) TableBelongsToWorkspace(_ context.Context, tableID, workspaceID string) (bool, error) {
	return f.tablesOf[tableID] == workspaceID, nil
}

func (f *fakeAppCreateStore) CreateApp(context.Context, *model.WorkspaceApp) error {
	f.created = true
	return nil
}

func (f *fakeAppCreateStore) AddAppMember(context.Context, *model.WorkspaceAppMember) error {
	return nil
}

func TestCreateWorkspaceAppRefusesATableOfAnotherWorkspace(t *testing.T) {
	ws := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}, tablesOf: map[string]string{"t-foreign": "ws2"}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.Server.License = &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{AppBuilderForms: boolPtr(true)},
	}

	req := model.WorkspaceApp{Sections: []model.WorkspaceAppSection{{TableID: "t-foreign", WorkspaceID: "ws1"}}}
	_, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"})
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}

	if ws.created {
		t.Error("CreateApp ran for a section naming another workspace's table")
	}
}
