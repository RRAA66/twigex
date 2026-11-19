// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

var testAppUser = &model.User{ID: "u1"}

type fakeAppSubmitStore struct {
	store.WorkspaceStore
	app              *model.WorkspaceApp
	appByTokenErr    error
	workspaceMembers map[string]bool
	appMembers       map[string]int
	rows             []map[string]interface{}
	// Workspaces the user is not a member of, whatever workspaceMembers says.
	outsideWorkspaces map[string]bool
	linkedRowsAccess  []model.SQLFilter
	linkTables        []model.FormLinkTable
	headerMeta        *model.TableHeaderMeta
	options           []string
	tableWorkspaces   map[string]string
	// Rows of a linked table, by id, for fetch-from.
	records map[string]map[string]interface{}
}

func (f *fakeAppSubmitStore) GetTableRowsFiltered(_ context.Context, _ string, filter model.SQLFilter) ([]map[string]interface{}, error) {
	if len(filter.Args) == 0 {
		return nil, nil
	}

	id, _ := filter.Args[0].(string)
	if row, ok := f.records[id]; ok {
		return []map[string]interface{}{row}, nil
	}

	return nil, nil
}

func (f *fakeAppSubmitStore) GetAppByToken(context.Context, string) (*model.WorkspaceApp, error) {
	if f.appByTokenErr != nil {
		return nil, f.appByTokenErr
	}
	if f.app == nil {
		return nil, nil
	}
	app := *f.app
	app.Sections = slices.Clone(f.app.Sections)
	return &app, nil
}

func (f *fakeAppSubmitStore) GetTableName(tableID string) (string, error) {
	return tableID, nil
}

// Reached by publishTaskRow after an insert; GetTableColumnTypes errors
// below, so loadTaskRow only needs to get this far.
func (f *fakeAppSubmitStore) GetTableMeta(tableID string) (string, bool, error) {
	return tableID, false, nil
}

func (f *fakeAppSubmitStore) GetTableRowByID(tableName, taskID string) (map[string]interface{}, error) {
	for _, row := range f.rows {
		if row["_table"] == tableName && row["_id"] == taskID {
			return row, nil
		}
	}
	return nil, nil
}

// Erroring skips the row hydration these tests don't exercise.
func (f *fakeAppSubmitStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("not implemented in test fake")
}

// Reached asynchronously by the creator notification in every test.
func (f *fakeAppSubmitStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetUserByUserID(userID, workspaceID string) (*model.WorkspaceMember, error) {
	if f.workspaceMembers != nil && !f.workspaceMembers[userID] || f.outsideWorkspaces[workspaceID] {
		return nil, nil
	}
	// The workspace's id is a role name too, for tests telling workspaces
	// apart.
	return &model.WorkspaceMember{Role: "member " + workspaceID}, nil
}

func (f *fakeAppSubmitStore) GetGroupRolesForUser(string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	roles := make([]model.ProjectWorkspaceRole, 0, len(names))
	for _, name := range names {
		permissions := model.MakeDefaultProjectWorkspaceRoles()[model.ProjectWorkspaceUserRoleID].Permissions
		roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name, Permissions: permissions})
	}
	return roles, nil
}

func (f *fakeAppSubmitStore) GetAppLinkTables(context.Context, string) ([]model.FormLinkTable, error) {
	return f.linkTables, nil
}

func (f *fakeAppSubmitStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	if ws, ok := f.tableWorkspaces[tableID]; ok {
		return ws, nil
	}
	for _, sec := range f.app.Sections {
		if sec.TableID == tableID && sec.WorkspaceID != "" {
			return sec.WorkspaceID, nil
		}
	}
	return f.app.WorkspaceID, nil
}

func (f *fakeAppSubmitStore) GetAllTablesBasic(string) ([]model.WorkspaceTable, error) {
	var tables []model.WorkspaceTable
	for _, sec := range f.app.Sections {
		tables = append(tables, model.WorkspaceTable{ID: sec.TableID})
	}
	return tables, nil
}

func (f *fakeAppSubmitStore) UserHasAnyGroupAccess(string, string) (bool, error) {
	return false, nil
}

// A nil workspaceMembers makes every user a workspace member, for the tests
// that are not about who may open the app.
func (f *fakeAppSubmitStore) IsMember(workspaceID string, userID string) (bool, error) {
	if f.outsideWorkspaces[workspaceID] {
		return false, nil
	}
	if f.workspaceMembers == nil {
		return true, nil
	}
	return f.workspaceMembers[userID], nil
}

func (f *fakeAppSubmitStore) IsAppMember(_ context.Context, _ string, userID string) (bool, bool, int, error) {
	level, ok := f.appMembers[userID]
	return ok, false, level, nil
}

type fakeAuthCounter struct {
	store.AuthStore
	counts map[string]int64
}

func (f *fakeAuthCounter) Incr(key string, _ time.Duration) (int64, error) {
	if f.counts == nil {
		f.counts = map[string]int64{}
	}
	f.counts[key]++
	return f.counts[key], nil
}

func (f *fakeAuthCounter) Delete(string) error { return nil }

// Serves the notifications a submission sends, with no users to find here.
type fakeAppSubmitUserStore struct {
	store.UserStore
}

func (fakeAppSubmitUserStore) GetByIDs([]string) ([]model.User, error) {
	return nil, nil
}

func (fakeAppSubmitUserStore) Get(string) (*model.User, error) {
	return nil, nil
}

func newSubmitAppTestApp(ws *fakeAppSubmitStore, auth *fakeAuthCounter) *App {
	return &App{
		Store: store.Store{Workspace: ws, Auth: auth, User: fakeAppSubmitUserStore{}, Activity: &fakeFormActivityStore{}},
		ConfigStore: config.ConfigStore{
			Config: &model.ServerConfig{
				SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)},
			},
		},
	}
}

// json.Unmarshal does not fold "triggerField" onto "trigger_field", so a
// camelCase payload would silently drop the rule.
func TestVisibilityRule_JSONRoundTrip(t *testing.T) {
	t.Run("legacy single-condition shape", func(t *testing.T) {
		raw := `{"trigger_field":"status","operator":"equals","value":"approved"}`
		var rule model.AppVisibilityRule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if rule.TriggerField != "status" || rule.Operator != "equals" || rule.Value != "approved" {
			t.Errorf("got %+v, want trigger_field/operator/value populated from snake_case JSON", rule)
		}
	})

	t.Run("multi-condition shape", func(t *testing.T) {
		raw := `{"combinator":"or","conditions":[
			{"trigger_field":"status","operator":"equals","value":"approved"},
			{"trigger_field":"status","operator":"equals","value":"rejected"}
		]}`
		var rule model.AppVisibilityRule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if rule.Combinator != "or" || len(rule.Conditions) != 2 {
			t.Fatalf("got %+v, want combinator=or and 2 conditions", rule)
		}
		if rule.Conditions[0].TriggerField != "status" || rule.Conditions[1].Value != "rejected" {
			t.Errorf("condition fields not populated correctly: %+v", rule.Conditions)
		}
	})

	t.Run("a camelCase payload silently loses the field", func(t *testing.T) {
		raw := `{"triggerField":"status","operator":"equals","value":"approved"}`
		var rule model.AppVisibilityRule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if rule.TriggerField != "" {
			t.Fatalf("expected camelCase \"triggerField\" to NOT bind to the trigger_field tag (got %q) — "+
				"if this starts failing, Go's json matching changed and the frontend's snake_case "+
				"requirement may have relaxed; re-check before changing anything on the frontend side", rule.TriggerField)
		}
	})
}

func TestEnforceAppAccessAndLevel(t *testing.T) {
	user := &model.User{ID: "u1"}
	cases := []struct {
		name        string
		user        *model.User
		isWSMember  bool
		isAppMember bool
		appLevel    int
		wantLevel   int
		wantErrID   string
		wantStatus  int
	}{
		{name: "anonymous", wantErrID: "workspace.forbidden", wantStatus: http.StatusUnauthorized},
		{name: "logged-in outsider", user: user, wantErrID: "workspace.forbidden", wantStatus: http.StatusForbidden},
		{name: "workspace member not on the app list", user: user, isWSMember: true, wantLevel: 0},
		{name: "workspace member with elevated app level", user: user, isWSMember: true, isAppMember: true, appLevel: 5, wantLevel: 5},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ws := &fakeAppSubmitStore{workspaceMembers: map[string]bool{}, appMembers: map[string]int{}}
			if c.isWSMember {
				ws.workspaceMembers[user.ID] = true
			}
			if c.isAppMember {
				ws.appMembers[user.ID] = c.appLevel
			}
			a := newSubmitAppTestApp(ws, &fakeAuthCounter{})
			app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}

			level, appErr := a.enforceAppAccessAndLevel(context.Background(), app, c.user)
			if c.wantErrID != "" {
				if appErr == nil {
					t.Fatalf("expected error %q, got none (level=%d)", c.wantErrID, level)
				}
				if appErr.ID != c.wantErrID || appErr.Status != c.wantStatus {
					t.Errorf("got %q/%d, want %q/%d", appErr.ID, appErr.Status, c.wantErrID, c.wantStatus)
				}
				return
			}
			if appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if level != c.wantLevel {
				t.Errorf("got level %d, want %d", level, c.wantLevel)
			}
		})
	}
}

func TestLoadPublicApp_StoreFailureIsA500NotA404(t *testing.T) {
	ws := &fakeAppSubmitStore{appByTokenErr: errors.New("connection lost")}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	_, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr == nil {
		t.Fatal("expected an error when the store call fails")
	}
	if appErr.Status != http.StatusInternalServerError {
		t.Errorf("got status %d, want %d (a DB failure must not be reported as 404 not found)", appErr.Status, http.StatusInternalServerError)
	}
}

type restrictedFieldsAccess struct {
	openAccess
	fields map[string]string
}

func (r restrictedFieldsAccess) RestrictedFields(string) map[string]string { return r.fields }

func ruleApp(fields ...model.WorkspaceAppSectionField) (*App, *fakeAppSubmitStore) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true, Fields: fields},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}

	return newSubmitAppTestApp(ws, &fakeAuthCounter{}), ws
}

func (f *fakeAppSubmitStore) GetAppLinkedTableInfo(context.Context, string) (string, bool, error) {
	return "linked", false, nil
}

func (f *fakeAppSubmitStore) GetAppLinkedTableRows(_ context.Context, _ string, _ bool, _ string, _, _ int, _ []string, access model.SQLFilter) ([]map[string]interface{}, int, error) {
	f.linkedRowsAccess = append(f.linkedRowsAccess, access)
	return nil, 0, nil
}

func crossWorkspaceApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-other", AppID: "app1", WorkspaceID: "ws2", TableID: "t-other", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "client", Visible: true, FieldType: "link", LinkedID: "l-client", ParentTableID: "t-clients"}},
			},
			{ID: "sec-list", AppID: "app1", WorkspaceID: "ws2", TableID: "t-listed", SectionType: "list"},
		},
	}
}

func TestPublicApp_SectionOfAWorkspaceTheUserIsNotInIsLeftOut(t *testing.T) {
	fake := &fakeAppSubmitStore{app: crossWorkspaceApp(), workspaceMembers: map[string]bool{"u1": true}, outsideWorkspaces: map[string]bool{"ws2": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if got := sectionIDs(app); len(got) != 1 || got[0] != "sec-form" {
		t.Errorf("sections = %v, want only sec-form", got)
	}

	if _, appErr := a.GetPublicAppListSection(context.Background(), "tok", "sec-list", testAppUser, 1, 10, ""); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("list of the other workspace's section: got %v, want 404", appErr)
	}

	if _, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("picker of the other workspace's section: got %v, want 404", appErr)
	}
}

func TestPublicApp_PickerScopesRowsByTheSectionsWorkspace(t *testing.T) {
	fake := &fakeAppSubmitStore{
		app: crossWorkspaceApp(), workspaceMembers: map[string]bool{"u1": true},
		tableWorkspaces: map[string]string{"t-clients": "ws2"},
	}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = workspaceScopedRoles{ownOnlyIn: "ws2"}

	if _, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(fake.linkedRowsAccess) != 1 || fake.linkedRowsAccess[0].SQL == "" {
		t.Errorf("picker read rows with %+v, want ws2's own-rows scope", fake.linkedRowsAccess)
	}
}

// Resolves the user as assigned-only in one workspace, told apart by the
// role names that workspace's member row gives.
type workspaceScopedRoles struct{ ownOnlyIn string }

func (w workspaceScopedRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	for _, r := range in.Roles {
		if r.Name == w.ownOnlyIn {
			return stubAppAccess{ownOnly: "t-clients"}
		}
	}
	return openAccess{}
}

func (f *fakeAppSubmitStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

func TestGetPublicApp_OffersTheVisibleTablesToAMasterLinkField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "source", Visible: true, FieldType: "master link"}},
		}},
	}
	fake := &fakeAppSubmitStore{
		app: app, workspaceMembers: map[string]bool{"u1": true},
		linkTables: []model.FormLinkTable{{ID: "t-clients", Name: "clients"}, {ID: "t-secret", Name: "secret"}},
	}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-secret"}}

	got, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(got.LinkTables) != 1 || got.LinkTables[0].ID != "t-clients" {
		t.Errorf("link tables = %+v, want only t-clients", got.LinkTables)
	}
}

func TestGetPublicApp_OffersOnlyTheStatusesANewRowMayStartIn(t *testing.T) {
	statusField := model.WorkspaceAppSectionField{HeaderName: "status", Visible: true, FieldType: "status", LinkedID: "t-status"}
	moves := []model.StatusMove{
		{FromStatus: "", ToStatus: "draft"},
		{FromStatus: "", ToStatus: "draft", LocksRow: true},
		{FromStatus: "draft", ToStatus: "submitted"},
	}

	cases := []struct {
		name  string
		roles interfaces.WorkspaceRoles
		want  *[]string
	}{
		{"without status move rules", nil, nil},
		{"with status move rules", statusMoveRoles{moves: moves}, &[]string{"draft"}},
		{"with none from a new row", statusMoveRoles{moves: moves[2:]}, &[]string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws := ruleApp(statusField)
			ws.workspaceMembers = map[string]bool{"u1": true}
			a.WorkspaceRoles = c.roles

			got, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
			if appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if statuses := got.Sections[0].NewRowStatuses; !reflect.DeepEqual(statuses, c.want) {
				t.Errorf("new row statuses %v, want %v", statusList(statuses), statusList(c.want))
			}
		})
	}
}

func statusList(s *[]string) any {
	if s == nil {
		return nil
	}

	return *s
}

type fakeListSectionStore struct {
	*fakeAppSubmitStore
	access []model.SQLFilter
}

func (f *fakeListSectionStore) GetAppListSectionRows(_ context.Context, _ string, _ []string, _, _ int, _ string, access model.SQLFilter) ([]map[string]interface{}, int, error) {
	f.access = append(f.access, access)
	return nil, 0, nil
}

func TestGetPublicAppListSection_ReadsOnlyRowsInTheUsersScope(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-list", AppID: "app1", TableID: "t-clients", SectionType: "list",
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "name", Visible: true}},
		}},
	}
	ws := &fakeListSectionStore{fakeAppSubmitStore: &fakeAppSubmitStore{app: app, workspaceMembers: map[string]bool{"u1": true}}}
	a := newSubmitAppTestApp(ws.fakeAppSubmitStore, &fakeAuthCounter{})
	a.Store.Workspace = ws
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{ownOnly: "t-clients"}}

	if _, appErr := a.GetPublicAppListSection(context.Background(), "tok", "sec-list", testAppUser, 1, 10, ""); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(ws.access) != 1 || ws.access[0].SQL == "" {
		t.Errorf("read the list with %+v, want the user's own-rows scope", ws.access)
	}
}

func (f *fakeAppSubmitStore) GetTableHeaderMeta(string) (*model.TableHeaderMeta, error) {
	if f.headerMeta != nil {
		return f.headerMeta, nil
	}
	return &model.TableHeaderMeta{}, nil
}

func (f *fakeAppSubmitStore) GetSingleSelectOptions(_ context.Context, _ string, ids []string) (map[string]*model.TaskOrderField, error) {
	found := map[string]*model.TaskOrderField{}
	for _, id := range ids {
		if slices.Contains(f.options, id) {
			found[id] = &model.TaskOrderField{ID: id}
		}
	}
	return found, nil
}

func (f *fakeAppSubmitStore) GetMemberUserIDs(_ context.Context, _ string, ids []string) ([]string, error) {
	var members []string
	for _, id := range ids {
		if f.workspaceMembers == nil || f.workspaceMembers[id] {
			members = append(members, id)
		}
	}
	return members, nil
}

func pickerApp(visible bool) *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "client", Visible: visible, FieldType: "link", LinkedID: "l-client", ParentTableID: "t-clients"}},
		}},
	}
}

func TestGetPublicAppLinkedItems_HidesATableTheRoleHides(t *testing.T) {
	fake := &fakeAppSubmitStore{app: pickerApp(true), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-clients"}}

	_, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}

	if len(fake.linkedRowsAccess) != 0 {
		t.Errorf("read the hidden table's rows")
	}
}

func TestGetPublicAppLinkedItems_IgnoresAFieldTheAppHides(t *testing.T) {
	fake := &fakeAppSubmitStore{app: pickerApp(false), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	_, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}

	if len(fake.linkedRowsAccess) != 0 {
		t.Errorf("read the rows of a hidden field's table")
	}
}

func (f *fakeAppSubmitStore) GetMainViewByTableID(string, string) (string, error) {
	return "view-1", nil
}

func hiddenLinkApp() (*App, *fakeAppSubmitStore) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "client", Visible: true, Required: true, FieldType: "link", LinkedID: "link-tbl-client", ParentTableID: "t-clients"},
		model.WorkspaceAppSectionField{HeaderName: "notes", Visible: true},
	)
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-clients"}}

	return a, ws
}

func TestAppHidesALinkFieldToATableTheUserCannotSee(t *testing.T) {
	a, ws := hiddenLinkApp()

	sections, _ := a.sectionsForUser(context.Background(), testAppUser, ws.app, ws.app.Sections)
	if len(sections) != 1 {
		t.Fatalf("got %d sections, want the form", len(sections))
	}
	for _, f := range sections[0].Fields {
		if f.HeaderName == "client" {
			t.Errorf("the app shows the link to a table the role hides")
		}
	}
}
