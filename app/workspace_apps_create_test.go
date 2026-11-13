// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"slices"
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

func (f *fakeAppCreateStore) DataTableBelongsToWorkspace(_ context.Context, tableID, workspaceID string) (bool, error) {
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

type fakeTableFieldsStore struct {
	*fakeAppExportStore
	tablesOf map[string]string
	parents  map[string]string
}

func (f *fakeTableFieldsStore) GetDataTableID(_ context.Context, workspaceID, tableID string) (string, error) {
	if f.tablesOf[tableID] != workspaceID {
		return "", nil
	}

	if parent, ok := f.parents[tableID]; ok {
		return parent, nil
	}
	return tableID, nil
}

func (f *fakeTableFieldsStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	return f.tablesOf[tableID], nil
}

func (f *fakeTableFieldsStore) GetTableFieldsForApp(context.Context, string, string) ([]model.TableFieldInfo, error) {
	return []model.TableFieldInfo{{Name: "price"}, {Name: "cost"}}, nil
}

func tableFieldsApp() *App {
	ws := &fakeTableFieldsStore{
		fakeAppExportStore: &fakeAppExportStore{},
		tablesOf:           map[string]string{"t-mine": "ws1", "l-mine": "ws1", "t-foreign": "ws2"},
		parents:            map[string]string{"l-mine": "t-mine"},
	}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	return a
}

func TestGetTableFieldsForAppRefusesATableOfAnotherWorkspace(t *testing.T) {
	_, appErr := tableFieldsApp().GetTableFieldsForApp(context.Background(), "ws1", "t-foreign", model.User{ID: "u1"})
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}
}

func TestGetTableFieldsForAppLeavesOutFieldsTheRoleHides(t *testing.T) {
	a := tableFieldsApp()
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"cost": model.FieldAccessHidden}}}

	fields, appErr := a.GetTableFieldsForApp(context.Background(), "ws1", "t-mine", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetTableFieldsForApp: %v", appErr)
	}

	if len(fields) != 1 || fields[0].Name != "price" {
		t.Errorf("fields = %+v, want only price", fields)
	}
}

func (f *fakeAppCreateStore) GetTableFieldsForApp(_ context.Context, _, tableID string) ([]model.TableFieldInfo, error) {
	return []model.TableFieldInfo{{Name: "total"}, {Name: "line_total"}}, nil
}

func TestCreateWorkspaceAppRefusesTotalsIntoColumnsThatAreNotFields(t *testing.T) {
	for _, rule := range []model.AggregationRule{
		{TargetField: "deleted_at", SourceSectionID: "sec-rep", SourceField: "line_total"},
		{TargetField: "total", SourceSectionID: "sec-rep", SourceField: "created_by"},
		{TargetField: "total", SourceSectionID: "sec-gone", SourceField: "line_total"},
	} {
		ws := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}, tablesOf: map[string]string{"t-order": "ws1", "t-items": "ws1"}}
		a := exportAppTestApp(ws.fakeAppExportStore)
		a.Store.Workspace = ws
		a.Server.License = &model.License{
			StartsAt:  time.Now().Add(-time.Hour).Unix(),
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
			Features:  &model.Features{AppBuilderForms: boolPtr(true)},
		}

		req := model.WorkspaceApp{Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", AggregationRules: []model.AggregationRule{rule}},
			{ID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1"},
		}}
		_, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"})
		if appErr == nil || appErr.Status != http.StatusBadRequest {
			t.Errorf("rule %+v: want 400, got %v", rule, appErr)
		}

		if ws.created {
			t.Errorf("rule %+v: created the app", rule)
		}
	}
}

func createAppTestApp() (*App, *fakeAppCreateStore) {
	ws := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}, tablesOf: map[string]string{"t-order": "ws1", "t-items": "ws1"}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.Server.License = &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{AppBuilderForms: boolPtr(true)},
	}

	return a, ws
}

func TestCreateWorkspaceAppRefusesAnAutoNumberTheServerMayNotWrite(t *testing.T) {
	for _, field := range []string{"deleted_at", "created_by", "not_a_field", "line_total"} {
		t.Run(field, func(t *testing.T) {
			a, ws := createAppTestApp()
			a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"line_total": model.FieldAccessReadOnly}}}

			req := model.WorkspaceApp{Sections: []model.WorkspaceAppSection{
				{ID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", AutoNumberEnabled: true, AutoNumberField: field},
			}}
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

func TestCreateWorkspaceAppTakesAnAutoNumberIntoAField(t *testing.T) {
	a, ws := createAppTestApp()

	req := model.WorkspaceApp{Sections: []model.WorkspaceAppSection{
		{ID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", AutoNumberEnabled: true, AutoNumberField: "total"},
	}}
	if _, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"}); appErr != nil {
		t.Fatalf("CreateWorkspaceApp: %v", appErr)
	}

	if !ws.created {
		t.Error("did not create the app")
	}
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

type tableFieldsAccess struct {
	openAccess
	hiddenTable string
	hidden      map[string]map[string]string
}

func (r tableFieldsAccess) RestrictedFields(tableID string) map[string]string {
	return r.hidden[tableID]
}

func (r tableFieldsAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	return slices.DeleteFunc(slices.Clone(tables), func(t model.WorkspaceTable) bool { return t.ID == r.hiddenTable })
}

func TestGetTableFieldsForAppHidesFieldsOfALinkTablesParent(t *testing.T) {
	a := tableFieldsApp()
	a.WorkspaceRoles = fixedRoles{tableFieldsAccess{hidden: map[string]map[string]string{"t-mine": {"cost": model.FieldAccessHidden}}}}

	fields, appErr := a.GetTableFieldsForApp(context.Background(), "ws1", "l-mine", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetTableFieldsForApp: %v", appErr)
	}

	if len(fields) != 1 || fields[0].Name != "price" {
		t.Errorf("fields = %+v, want only price", fields)
	}
}

func TestGetTableFieldsForAppRefusesATableTheRoleHides(t *testing.T) {
	for _, tableID := range []string{"t-mine", "l-mine"} {
		t.Run(tableID, func(t *testing.T) {
			a := tableFieldsApp()
			a.WorkspaceRoles = fixedRoles{tableFieldsAccess{hiddenTable: "t-mine"}}

			_, appErr := a.GetTableFieldsForApp(context.Background(), "ws1", tableID, model.User{ID: "u1"})
			if appErr == nil || appErr.Status != http.StatusForbidden {
				t.Fatalf("want 403, got %v", appErr)
			}
		})
	}
}
