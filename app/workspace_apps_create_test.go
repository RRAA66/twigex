// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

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

func (f *fakeAppCreateStore) DataTableBelongsToWorkspace(_ context.Context, tableID, workspaceID string) (bool, error) {
	return f.tablesOf[tableID] == workspaceID, nil
}

func (f *fakeAppCreateStore) CreateApp(context.Context, *model.WorkspaceApp) error {
	f.created = true
	return nil
}

func TestCreateWorkspaceAppRefusesATableOfAnotherWorkspace(t *testing.T) {
	ws := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}, tablesOf: map[string]string{"t-foreign": "ws2"}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	req := model.WorkspaceApp{Sections: []model.WorkspaceAppSection{{TableID: "t-foreign", WorkspaceID: "ws1"}}}
	_, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"})
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}

	if ws.created {
		t.Error("CreateApp ran for a section naming another workspace's table")
	}
}

func createAppTestApp() (*App, *fakeAppCreateStore) {
	ws := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}, tablesOf: map[string]string{"t-order": "ws1", "t-items": "ws1"}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	return a, ws
}

func TestCreateWorkspaceAppRefusesAFieldTheServerKeeps(t *testing.T) {
	for _, name := range []string{"deleted_at", "updated_at", "created_at", "created_by", "id", "parent_task_id", "Deleted_At"} {
		t.Run(name, func(t *testing.T) {
			a, ws := createAppTestApp()

			req := model.WorkspaceApp{Sections: []model.WorkspaceAppSection{{
				ID: "sec-form", TableID: "t-order", WorkspaceID: "ws1",
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "total", Visible: true}, {HeaderName: name, Visible: true}},
			}}}
			_, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"})
			if appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Fatalf("want 400, got %v", appErr)
			}

			if ws.created {
				t.Error("created the app")
			}
		})
	}
}
