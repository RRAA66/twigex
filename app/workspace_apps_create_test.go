// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"slices"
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

func (f *fakeAppCreateStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	return f.tablesOf[tableID], nil
}

// An editor builds no section on a table their role hides, as the builder
// does not offer it.
func TestCreateWorkspaceAppRefusesATableTheEditorsRoleHides(t *testing.T) {
	ws := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}, tablesOf: map[string]string{"t-secret": "ws1", "t-open": "ws1"}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-secret"}}

	name := model.WorkspaceAppSectionField{HeaderName: "name", Visible: true}
	req := model.WorkspaceApp{Name: "Orders", Sections: []model.WorkspaceAppSection{{Name: "Orders", TableID: "t-secret", WorkspaceID: "ws1", Fields: []model.WorkspaceAppSectionField{name}}}}
	if _, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"}); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", appErr)
	}

	if ws.created {
		t.Error("CreateApp ran for a section on a table the role hides")
	}

	req.Sections[0].TableID = "t-open"
	if _, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", req, model.User{ID: "u1"}); appErr != nil || !ws.created {
		t.Errorf("a table the role shows: %v, created %v", appErr, ws.created)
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

// The builder's table list: ws1 is the app's workspace, ws2 another one the
// user uses in Grid, ws3 one whose role has no Grid and ws4 one the user is
// not in. Only the workspace asked through is listed, and only if the user
// uses it in Grid.
type fakeAllTablesStore struct {
	*fakeAppExportStore
}

func (f *fakeAllTablesStore) GetAllForUser(string) ([]model.Workspace, error) {
	return []model.Workspace{{ID: "ws1"}, {ID: "ws2"}, {ID: "ws3"}}, nil
}

func (f *fakeAllTablesStore) GetUserByUserID(_, workspaceID string) (*model.WorkspaceMember, error) {
	switch workspaceID {
	case "ws1", "ws2":
		return &model.WorkspaceMember{Role: "admin"}, nil
	case "ws3":
		return &model.WorkspaceMember{Role: noGridRole}, nil
	}
	return nil, nil
}

func (f *fakeAllTablesStore) IsMember(workspaceID, _ string) (bool, error) {
	return workspaceID != "ws4", nil
}

func (f *fakeAllTablesStore) GetAllTablesBasic(workspaceID string) ([]model.WorkspaceTable, error) {
	return []model.WorkspaceTable{{ID: "t-" + workspaceID, WorkspaceID: workspaceID}}, nil
}

func (f *fakeAllTablesStore) GetNameByID(workspaceID string) (*string, error) {
	name := "Sales " + workspaceID
	return &name, nil
}

func allTablesApp() *App {
	ws := &fakeAllTablesStore{fakeAppExportStore: &fakeAppExportStore{}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws
	return a
}

func TestTheBuildersTableListHasOnlyTheWorkspacesTables(t *testing.T) {
	tables, appErr := allTablesApp().GetAllTablesForUser(context.Background(), "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetAllTablesForUser: %v", appErr)
	}

	var ids []string
	for _, tbl := range tables {
		ids = append(ids, tbl.ID)
	}
	if !slices.Equal(ids, []string{"t-ws1"}) {
		t.Errorf("tables = %v, want only those of ws1, the workspace asked through", ids)
	}
	if tables[0].WorkspaceName != "Sales ws1" {
		t.Errorf("workspace name = %q, want the workspace's own name for the builder's list", tables[0].WorkspaceName)
	}
}

func TestTheBuildersTableListIsRefusedOutsideTheWorkspace(t *testing.T) {
	for _, ws := range []string{"ws3", "ws4"} {
		if _, appErr := allTablesApp().GetAllTablesForUser(context.Background(), ws, model.User{ID: "u1"}); appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("asked through %s: got %v, want 403", ws, appErr)
		}
	}
}

type fakeAppNamesStore struct {
	*fakeAppUpdateStore
	tablesOf map[string]string
	rules    []model.WorkspaceTableRules
	current  *model.WorkspaceApp
	created  bool
}

func (f *fakeAppNamesStore) GetRolesByName([]string, string) ([]model.ProjectWorkspaceRole, error) {
	return []model.ProjectWorkspaceRole{{ID: "r", Name: "admin", Permissions: []string{model.PermissionCreateApp, model.PermissionUpdateApp, model.PermissionViewGrid}}}, nil
}

func (f *fakeAppNamesStore) DataTableBelongsToWorkspace(_ context.Context, tableID, workspaceID string) (bool, error) {
	return f.tablesOf[tableID] == workspaceID, nil
}

func (f *fakeAppNamesStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	return f.tablesOf[tableID], nil
}

func (f *fakeAppNamesStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return f.rules, nil
}

func (f *fakeAppNamesStore) GetApp(context.Context, string, string) (*model.WorkspaceApp, error) {
	return f.current, nil
}

func (f *fakeAppNamesStore) CreateApp(context.Context, *model.WorkspaceApp) error {
	f.created = true
	return nil
}

func nameSection(id string, fields ...model.WorkspaceAppSectionField) model.WorkspaceAppSection {
	return model.WorkspaceAppSection{ID: id, Name: "Orders", TableID: "t1", WorkspaceID: "ws1", SectionType: "form", Fields: fields}
}

func namesApp(rules []model.WorkspaceTableRules, current *model.WorkspaceApp) (*App, *fakeAppNamesStore) {
	ws := &fakeAppNamesStore{
		fakeAppUpdateStore: &fakeAppUpdateStore{fakeAppExportStore: &fakeAppExportStore{}},
		tablesOf:           map[string]string{"t1": "ws1"}, rules: rules, current: current,
	}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	return a, ws
}

func TestCreateWorkspaceAppNeedsTheNameFieldUnlessARuleNamesRows(t *testing.T) {
	visible := model.WorkspaceAppSectionField{HeaderName: "name", Visible: true}
	hidden := model.WorkspaceAppSectionField{HeaderName: "name", Visible: false}
	other := model.WorkspaceAppSectionField{HeaderName: "amount", Visible: true}
	byRule := []model.WorkspaceTableRules{{TableID: "t1", Rules: model.TableRules{NameFrom: &model.TableNameFrom{Field: "amount"}}}}

	for name, c := range map[string]struct {
		section model.WorkspaceAppSection
		rules   []model.WorkspaceTableRules
		refused bool
	}{
		"no name field":      {nameSection("s1", other), nil, true},
		"hidden name":        {nameSection("s1", hidden, other), nil, true},
		"visible name":       {nameSection("s1", visible, other), nil, false},
		"no name, rule":      {nameSection("s1", other), byRule, false},
		"hidden name, rule":  {nameSection("s1", hidden), byRule, false},
		"list section":       {func() model.WorkspaceAppSection { s := nameSection("s1", other); s.SectionType = "list"; return s }(), nil, false},
		"repeating, no name": {func() model.WorkspaceAppSection { s := nameSection("s1", other); s.SectionType = "repeating"; return s }(), nil, true},
		"repeating, with name": {func() model.WorkspaceAppSection {
			s := nameSection("s1", visible)
			s.SectionType = "repeating"
			return s
		}(), nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			a, ws := namesApp(c.rules, nil)
			_, appErr := a.CreateWorkspaceApp(context.Background(), "ws1", model.WorkspaceApp{Name: "Orders", Sections: []model.WorkspaceAppSection{c.section}}, model.User{ID: "u1"})
			if c.refused {
				if appErr == nil || appErr.ID != "workspace.app_section_name_required" || appErr.Status != http.StatusBadRequest || appErr.Values["Section"] != "Orders" {
					t.Fatalf("got %v, want workspace.app_section_name_required/400 naming the section", appErr)
				}

				if ws.created {
					t.Error("the app was created")
				}

				return
			}

			if appErr != nil {
				t.Fatalf("CreateWorkspaceApp: %v", appErr)
			}
		})
	}
}

func TestUpdateWorkspaceAppKeepsAnOldSectionWithoutNameButRefusesANewOne(t *testing.T) {
	other := model.WorkspaceAppSectionField{HeaderName: "amount", Visible: true}
	old := nameSection("s-old", other)
	a, ws := namesApp(nil, &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{old}})

	if _, appErr := a.UpdateWorkspaceApp(context.Background(), "app1", "ws1", model.WorkspaceApp{Name: "Orders", Sections: []model.WorkspaceAppSection{old}}, model.User{ID: "u1"}); appErr != nil {
		t.Fatalf("an app saved before the rule: %v", appErr)
	}

	if !ws.updated {
		t.Error("the old app was not saved")
	}

	_, appErr := a.UpdateWorkspaceApp(context.Background(), "app1", "ws1", model.WorkspaceApp{Name: "Orders", Sections: []model.WorkspaceAppSection{old, nameSection("s-new", other)}}, model.User{ID: "u1"})
	if appErr == nil || appErr.ID != "workspace.app_section_name_required" {
		t.Fatalf("got %v, want the new section refused", appErr)
	}
}
