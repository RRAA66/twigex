// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/csv"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type stubAppAccess struct {
	openAccess
	hidden      bool
	noCreate    bool
	hiddenTable string
	ownOnly     string
	noCreateIn  string
}

func (s stubAppAccess) RowScopes(tableID string) []model.RowScope {
	if tableID == s.ownOnly {
		return []model.RowScope{{OwnerColumn: "assignee"}}
	}
	return nil
}

func (s stubAppAccess) AppVisible(string) bool { return !s.hidden }

func (s stubAppAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	visible := make([]model.WorkspaceTable, 0, len(tables))
	for _, t := range tables {
		if t.ID != s.hiddenTable {
			visible = append(visible, t)
		}
	}
	return visible
}

func (s stubAppAccess) CanPerformRowAction(tableID, _, action string) bool {
	if action != model.PermissionCreateTask {
		return true
	}
	return !s.noCreate && tableID != s.noCreateIn
}

type stubAppRoles struct{ access stubAppAccess }

func (s stubAppRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return s.access }

func roleTestApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
		},
	}
}

func TestEnforceAppAccess_RoleHidesApp(t *testing.T) {
	fake := &fakeAppSubmitStore{app: roleTestApp(), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hidden: true}}

	appErr := a.enforceAppAccess(context.Background(), fake.app, testAppUser)
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("got %+v, want 403 when the user's roles hide the app", appErr)
	}
}

func TestSubmitPublicApp_MemberWhoCannotAddToTableWritesNothing(t *testing.T) {
	fake := &fakeAppSubmitStore{app: roleTestApp(), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{noCreate: true}}

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("got %+v, want 403 for a member whose role may not add items to the section's table", appErr)
	}
	if len(fake.rows) != 0 || len(fake.sessions) != 0 {
		t.Errorf("got %d rows and %d sessions, want none", len(fake.rows), len(fake.sessions))
	}
}

func TestSubmitPublicApp_OutsiderIsRefused(t *testing.T) {
	app := roleTestApp()
	fake := &fakeAppSubmitStore{app: app, workspaceMembers: map[string]bool{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("got %+v, want 403 for someone outside the workspace", appErr)
	}
	if len(fake.rows) != 0 {
		t.Errorf("got %d rows, want none", len(fake.rows))
	}
}

// Seeing an app's tables in Grid or editing apps shows its submissions only
// to someone whose roles let them open the app.
func TestAppSessionAccess_NeedsTheAppOpen(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	ws.memberRole = "member"
	ws.perTableRole = true
	user := model.User{ID: "u1"}

	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hidden: true}}
	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", user, 50, 0, 0, 0); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("sessions of an app the role does not open: %v, want 403", appErr)
	}
	if _, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", user); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("detail of an app the role does not open: %v, want 403", appErr)
	}
	if _, appErr := exportAppCSV(a, user, 0, 0, "UTC", ""); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("export of an app the role does not open: %v, want 403", appErr)
	}

	a.WorkspaceRoles = stubAppRoles{stubAppAccess{}}
	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", user, 50, 0, 0, 0); appErr != nil {
		t.Errorf("sessions of an app the role opens: %v, want them", appErr)
	}

	ws.memberRole = ""
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hidden: true}}
	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", user, 50, 0, 0, 0); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("sessions for one who edits apps but may not open this one: %v, want 403", appErr)
	}
	if _, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", user); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("detail for one who edits apps but may not open this one: %v, want 403", appErr)
	}
	if _, appErr := exportAppCSV(a, user, 0, 0, "UTC", ""); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("export for one who edits apps but may not open this one: %v, want 403", appErr)
	}

	a.WorkspaceRoles = stubAppRoles{stubAppAccess{}}
	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", user, 50, 0, 0, 0); appErr != nil {
		t.Errorf("sessions for one who edits apps and opens this one: %v, want them", appErr)
	}
}

type fakeRoleAppPermStore struct {
	fakeAppExportStore
	editedRole string
	saved      []model.AppPermission
	saves      int
}

func (f *fakeRoleAppPermStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	roles := make([]model.ProjectWorkspaceRole, 0, len(names))
	for _, name := range names {
		roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name, Permissions: []string{model.PermissionUpdateRoles}})
	}
	return roles, nil
}

func (f *fakeRoleAppPermStore) GetRoleByID(string, string) (*model.ProjectWorkspaceRole, error) {
	name := f.editedRole
	if name == "" {
		name = "sales"
	}
	return &model.ProjectWorkspaceRole{ID: "r-" + name, Name: name}, nil
}

func (f *fakeRoleAppPermStore) GetAppsByWorkspace(context.Context, string) ([]model.WorkspaceApp, error) {
	return []model.WorkspaceApp{{ID: "app1", WorkspaceID: "ws1"}}, nil
}

func (f *fakeRoleAppPermStore) UpdateAppPermissionsForRole(_ context.Context, _, _ string, perms []model.AppPermission) error {
	f.saved = perms
	f.saves++
	return nil
}

func TestUpdateRoleAppPermissions_NilLeavesTheRoleUntouchedAndEmptyClearsIt(t *testing.T) {
	for _, c := range []struct {
		name  string
		perms []model.AppPermission
		saves int
	}{
		{"not sent", nil, 0},
		{"sent empty", []model.AppPermission{}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			ws := &fakeRoleAppPermStore{}
			a := exportAppTestApp(nil)
			a.Store.Workspace = ws

			if appErr := a.UpdateRoleAppPermissions(context.Background(), model.User{ID: "u1"}, "ws1", "r-sales", c.perms); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if ws.saves != c.saves {
				t.Errorf("saved %d times, want %d", ws.saves, c.saves)
			}
		})
	}
}

func TestUpdateRoleAppPermissions_Validates(t *testing.T) {
	cases := []struct {
		name string
		perm model.AppPermission
		ok   bool
	}{
		{"view", model.AppPermission{AppID: "app1", Action: "view"}, true},
		{"app from another workspace", model.AppPermission{AppID: "other", Action: "view"}, false},
		{"unknown action", model.AppPermission{AppID: "app1", Action: "delete_app"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ws := &fakeRoleAppPermStore{}
			a := exportAppTestApp(nil)
			a.Store.Workspace = ws

			appErr := a.UpdateRoleAppPermissions(context.Background(), model.User{ID: "u1"}, "ws1", "r-sales", []model.AppPermission{c.perm})
			if c.ok && appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if !c.ok && (appErr == nil || appErr.Status != http.StatusBadRequest) {
				t.Fatalf("got %+v, want 400", appErr)
			}
			if !c.ok && ws.saved != nil {
				t.Error("an invalid entry must not be saved")
			}
		})
	}
}

func TestUpdateRoleAppPermissions_CannotEditOwnRole(t *testing.T) {
	ws := &fakeRoleAppPermStore{fakeAppExportStore: fakeAppExportStore{memberRole: "editor"}, editedRole: "editor"}
	a := exportAppTestApp(nil)
	a.Store.Workspace = ws

	perms := []model.AppPermission{{AppID: "app1", Action: "view"}}
	appErr := a.UpdateRoleAppPermissions(context.Background(), model.User{ID: "u1"}, "ws1", "r-editor", perms)
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("got %+v, want 403 for a non-admin editing a role they hold", appErr)
	}
	if ws.saved != nil {
		t.Error("nothing should be saved")
	}
}

func twoSectionApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form"},
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating"},
		},
	}
}

func sectionIDs(app *model.WorkspaceApp) []string {
	var ids []string
	for _, s := range app.Sections {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestGetPublicApp_HidesSectionsInTablesTheMemberCannotSee(t *testing.T) {
	fake := &fakeAppSubmitStore{app: twoSectionApp(), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-items"}}

	app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if got := sectionIDs(app); len(got) != 1 || got[0] != "sec-form" {
		t.Errorf("sections = %v, want only sec-form, since the member's role hides t-items", got)
	}
}

func TestGetPublicApp_OutsiderIsRefused(t *testing.T) {
	fake := &fakeAppSubmitStore{app: twoSectionApp(), workspaceMembers: map[string]bool{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	_, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("got %+v, want 403 for someone outside the workspace", appErr)
	}
}

func addOnlyApp() *model.WorkspaceApp {
	app := twoSectionApp()
	for i := range app.Sections {
		app.Sections[i].AllowCreate = true
	}
	return app
}

// create_task on a table the role hides lets the member add to it only
// through an app: the section stays on the app page and accepts rows.
func TestPublicApp_AddOnlyThroughAppOnHiddenTable(t *testing.T) {
	fake := &fakeAppSubmitStore{app: addOnlyApp(), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-items"}}

	app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if got := sectionIDs(app); len(got) != 2 {
		t.Errorf("sections = %v, want both: the member may add to t-items through the app", got)
	}

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(fake.rows) != 1 {
		t.Errorf("got %d rows, want 1", len(fake.rows))
	}
}

func TestPublicApp_HiddenTableWithoutCreateStaysHidden(t *testing.T) {
	fake := &fakeAppSubmitStore{app: addOnlyApp(), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-items", noCreateIn: "t-items"}}

	app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if got := sectionIDs(app); len(got) != 1 || got[0] != "sec-form" {
		t.Errorf("sections = %v, want only sec-form", got)
	}
}

type ownTasksOnlyAccess struct{ openAccess }

func (ownTasksOnlyAccess) AssignedOnlyAll() bool { return true }

type fixedRoles struct{ access interfaces.WorkspaceAccess }

func (f fixedRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return f.access }

// Whoever may open the app and sees one of its tables in Grid sees its
// submissions.
func TestAppSessionAccess_GridShowsTheSubmissions(t *testing.T) {
	cases := []struct {
		name   string
		access interfaces.WorkspaceAccess
		ok     bool
	}{
		{"a workspace-level role", nil, true},
		{"the role hides the app", hideOneAppAccess{hiddenAppID: "app1"}, false},
		{"the role shows only assigned tasks", ownTasksOnlyAccess{}, true},
		{"a per-table role seeing one of the tables", stubAppAccess{hiddenTable: "t-items"}, true},
		{"a per-table role seeing none of the tables", hiddenTablesAccess{hidden: map[string]bool{"t-order": true, "t-items": true}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws := exportHiddenItemsApp()
			ws.memberRole = "member"
			ws.perTableRole = c.access != nil
			a.WorkspaceRoles = nil
			if c.access != nil {
				a.WorkspaceRoles = fixedRoles{c.access}
			}

			_, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 50, 0, 0, 0)
			if c.ok && appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if !c.ok && (appErr == nil || appErr.Status != http.StatusForbidden) {
				t.Fatalf("got %+v, want 403", appErr)
			}
		})
	}
}

type hiddenTablesAccess struct {
	openAccess
	hidden map[string]bool
}

func (h hiddenTablesAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	var visible []model.WorkspaceTable
	for _, t := range tables {
		if !h.hidden[t.ID] {
			visible = append(visible, t)
		}
	}
	return visible
}

// The sessions list holds only the sessions with a row the viewer sees, read
// through the sections whose table they see.
func TestAppSessions_ListOnlySessionsWithARowTheViewerSees(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-items", ownOnly: "t-order"}}
	ws.memberRole = "member"
	ws.perTableRole = true

	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 50, 0, 0, 0); appErr != nil {
		t.Fatalf("GetAppSessions: %v", appErr)
	}

	if len(ws.visible) != 1 || ws.visible[0].SectionID != "sec-form" || ws.visible[0].TableName != "t-order" || ws.visible[0].Rows.SQL == "" {
		t.Errorf("listed through %+v, want only the order section, limited to the viewer's rows", ws.visible)
	}
}

func TestAppSessions_ListEverySessionWhenTheViewerSeesEveryRow(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = nil

	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 50, 0, 0, 0); appErr != nil {
		t.Fatalf("GetAppSessions: %v", appErr)
	}

	if ws.visible != nil {
		t.Errorf("listed through %+v, want every session", ws.visible)
	}
}

func exportHiddenItemsApp() (*App, *fakeAppExportStore) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "customer", Label: "Customer", Visible: true}},
			},
			{
				ID: "sec-rep", Name: "Items", TableID: "t-items", SectionType: "repeating",
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "line_total", Label: "Line Total", Visible: true}},
			},
		},
	}
	ws := &fakeAppExportStore{
		app:      app,
		sessions: []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{
			{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"},
			{ID: "sub2", SessionID: "sess1", SectionID: "sec-rep", TaskID: "item-1"},
			{ID: "sub3", SessionID: "sess1", SectionID: "sec-rep", TaskID: "item-2"},
		},
		rows: map[string]map[string]interface{}{
			"order-1": {"id": "order-1", "customer": "Acme Inc"},
			"item-1":  {"id": "item-1", "line_total": "10"},
			"item-2":  {"id": "item-2", "line_total": "5.5"},
		},
	}
	a := exportAppTestApp(ws)
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-items"}}
	return a, ws
}

// Submissions show the viewer only the tables their roles let them see, the
// same as Grid: a table they may only add to stays out of what they can read.
func TestSubmissions_LeaveOutTablesTheViewerCannotSee(t *testing.T) {
	a, _ := exportHiddenItemsApp()

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d CSV rows (incl. header), want header + 1, without the hidden items: %v", len(records), records)
	}
	for _, h := range records[0] {
		if strings.HasPrefix(h, "Items:") {
			t.Errorf("header has %q from a hidden table: %v", h, records[0])
		}
	}

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	for _, sec := range detail.Sections {
		if sec.SectionID == "sec-rep" {
			t.Errorf("session detail includes sec-rep from a hidden table")
		}
	}
}

// A table that shows the viewer only their own tasks in Grid shows them only
// their own rows in the app's submissions too.
func TestSubmissions_ShowOnlyOwnRowsWhereGridDoes(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{ownOnly: "t-items"}}
	ws.seen = []string{"item-1"}

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	if len(records) != 2 || records[1][len(records[1])-1] != "10" {
		t.Fatalf("got %v, want header + only item-1 (assigned to the viewer)", records)
	}

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	for _, sec := range detail.Sections {
		if sec.SectionID == "sec-rep" && len(sec.Tasks) != 1 {
			t.Errorf("items section has %d rows, want only the viewer's own", len(sec.Tasks))
		}
	}
}

// A viewer whose list leaves a session out does not open it by its id
// either, so not even its sections are named.
func TestSessionDetail_OpensOnlyASessionTheListShows(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{ownOnly: "t-items"}}

	if _, appErr := a.GetSessionDetail(context.Background(), "sess-other", "app1", "ws1", model.User{ID: "u1"}); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("a session the list leaves out: got %v, want 404", appErr)
	}

	if len(ws.visible) == 0 {
		t.Error("the session was looked up without the viewer's scope")
	}

	if _, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"}); appErr != nil {
		t.Errorf("a session the list shows: %v", appErr)
	}
}

func TestPublicApp_VisibleTableWithoutCreateIsHidden(t *testing.T) {
	fake := &fakeAppSubmitStore{app: addOnlyApp(), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{noCreateIn: "t-items"}}

	app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if got := sectionIDs(app); len(got) != 1 || got[0] != "sec-form" {
		t.Errorf("sections = %v, want only sec-form: the member cannot add to t-items", got)
	}
	if app.AccessIncomplete {
		t.Error("nothing kept depends on the hidden section, so the app is complete")
	}
}

func linkedInvoiceApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "order", Visible: true, LinkedID: "l1", ParentTableID: "t-order"}},
			},
		},
		TableRules: []model.WorkspaceTableRules{
			{TableID: "t-order", Rules: model.TableRules{Totals: []model.TableTotalRule{{TargetField: "total", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}}}},
			{TableID: "t-items", LinesOfTableID: "t-order", LinesLinkField: "order"},
		},
	}
}

// Parts of an app that depend on each other must not be split by roles: the
// page warns and the server refuses the whole submission before writing.
func TestPublicApp_IncompleteWhenADependencyIsDropped(t *testing.T) {
	cases := []struct{ name, noCreateIn, hiddenTable string }{
		{"lines kept, their invoice form dropped", "t-order", ""},
		{"invoice kept, the lines its total sums dropped", "t-items", ""},
		// The lines' link to the hidden invoices is left out of their
		// section, yet the lines still need the invoice.
		{"lines kept, their invoice table hidden too", "t-order", "t-order"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &fakeAppSubmitStore{app: linkedInvoiceApp(), workspaceMembers: map[string]bool{"u1": true}}
			a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
			a.WorkspaceRoles = stubAppRoles{stubAppAccess{noCreateIn: c.noCreateIn, hiddenTable: c.hiddenTable}}

			app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
			if appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if !app.AccessIncomplete {
				t.Errorf("sections %v: want the app marked incomplete", sectionIDs(app))
			}

			fake.app = linkedInvoiceApp()
			req := model.AppSubmitRequest{
				Sections: []model.AppSectionSubmit{
					{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
				},
			}
			_, appErr = a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
			if appErr == nil || appErr.ID != "workspace.app_submit_incomplete_access" {
				t.Fatalf("got %+v, want workspace.app_submit_incomplete_access", appErr)
			}
			if len(fake.rows) != 0 || len(fake.sessions) != 0 {
				t.Errorf("got %d rows and %d sessions, want none", len(fake.rows), len(fake.sessions))
			}
		})
	}
}

func TestMySubmissions_OnlyTheUsersOwn(t *testing.T) {
	fake := &fakeAppSubmitStore{app: roleTestApp(), workspaceMembers: map[string]bool{"u1": true, "u2": true}}
	fake.sessions = []*model.WorkspaceAppSession{
		{ID: "mine", AppID: "app1", SubmittedBy: "u1"},
		{ID: "theirs", AppID: "app1", SubmittedBy: "u2"},
	}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	sessions, appErr := a.GetMyAppSubmissions(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(sessions) != 1 || sessions[0].ID != "mine" {
		t.Errorf("got %+v, want only the user's own session", sessions)
	}

	_, appErr = a.GetMyAppSubmission(context.Background(), "tok", "theirs", testAppUser)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("someone else's session: %v, want 404", appErr)
	}
}

// The user's submissions are matched through the row of the app's first form
// section, so one whose row was deleted drops out of the list and the show.
func TestMySubmissions_AskForTheMainRowToBeAlive(t *testing.T) {
	fake := &fakeAppSubmitStore{app: roleTestApp(), workspaceMembers: map[string]bool{"u1": true}}
	fake.sessions = []*model.WorkspaceAppSession{{ID: "mine", AppID: "app1", SubmittedBy: "u1"}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	want := []model.AppSessionScope{{SectionID: "sec-form", TableName: "t-order"}}

	if _, appErr := a.GetMyAppSubmissions(context.Background(), "tok", testAppUser); appErr != nil {
		t.Fatalf("GetMyAppSubmissions: %v", appErr)
	}
	if !reflect.DeepEqual(fake.mainScopes, want) {
		t.Errorf("list scope = %+v, want %+v", fake.mainScopes, want)
	}

	fake.mainScopes = nil
	if _, appErr := a.GetMyAppSubmission(context.Background(), "tok", "mine", testAppUser); appErr != nil {
		t.Fatalf("GetMyAppSubmission: %v", appErr)
	}
	if !reflect.DeepEqual(fake.mainScopes, want) {
		t.Errorf("show scope = %+v, want %+v", fake.mainScopes, want)
	}
}

func (f *fakeAppSubmitStore) GetAppSessionsSubmissions(_ context.Context, _ string, sessionIDs []string) ([]model.WorkspaceAppSubmission, error) {
	var out []model.WorkspaceAppSubmission
	for _, s := range f.submissions {
		if slices.Contains(sessionIDs, s.SessionID) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (f *fakeAppSubmitStore) GetAppSessionsLinkedItems(context.Context, string, []string) ([]model.WorkspaceAppSubmissionLink, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetUserTimezone(string) (*model.UserTimezone, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetAppSectionRows(_ context.Context, _ string, ids []string) (map[string]map[string]interface{}, error) {
	rows := map[string]map[string]interface{}{}
	for _, id := range ids {
		rows[id] = map[string]interface{}{"id": id}
	}
	return rows, nil
}

// A role that may add to a table without reading it still sees what it sent
// there itself.
func TestMySubmission_ShowsACreateOnlyRoleItsOwnRows(t *testing.T) {
	fake := &fakeAppSubmitStore{app: roleTestApp(), workspaceMembers: map[string]bool{"u1": true}}
	fake.sessions = []*model.WorkspaceAppSession{{ID: "mine", AppID: "app1", SubmittedBy: "u1"}}
	fake.submissions = []*model.WorkspaceAppSubmission{{ID: "s1", SessionID: "mine", SectionID: "sec-form", TaskID: "row-1"}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-order"}}

	detail, appErr := a.GetMyAppSubmission(context.Background(), "tok", "mine", testAppUser)
	if appErr != nil {
		t.Fatalf("GetMyAppSubmission: %v", appErr)
	}
	if len(detail.Sections) != 1 || len(detail.Sections[0].Tasks) != 1 {
		t.Fatalf("sections = %+v, want the form section with its one row", detail.Sections)
	}
}

// ruleAccess is a per-table role whose row rule limits one table to the
// orders of one client.
type ruleAccess struct {
	openAccess
	table string
}

func (r ruleAccess) RowScopes(tableID string) []model.RowScope {
	if tableID == r.table {
		return []model.RowScope{{Conditions: []model.RowCondition{{Field: "client", RecordIDs: []string{"c1"}}}}}
	}
	return nil
}

// A per-table role with a row rule sees in the app's submissions only the
// rows the rule shows it in Grid: in the list, the detail and the export.
func TestSubmissions_ARowRuleShowsOnlyItsRows(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = fixedRoles{ruleAccess{table: "t-items"}}
	ws.memberRole = "member"
	ws.perTableRole = true
	ws.seen = []string{"item-2"}
	user := model.User{ID: "u1"}

	if _, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", user, 50, 0, 0, 0); appErr != nil {
		t.Fatalf("sessions: %v", appErr)
	}
	for _, v := range ws.visible {
		if v.SectionID == "sec-rep" && v.Rows.SQL == "" {
			t.Errorf("the items section is listed through %+v, want the row rule", v)
		}
	}

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", user)
	if appErr != nil {
		t.Fatalf("detail: %v", appErr)
	}
	for _, sec := range detail.Sections {
		if sec.SectionID == "sec-rep" && (len(sec.Tasks) != 1 || sec.Tasks[0]["id"] != "item-2") {
			t.Errorf("items in the detail = %v, want only item-2", sec.Tasks)
		}
	}

	data, appErr := exportAppCSV(a, user, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("export: %v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1][len(records[1])-1] != "5.5" {
		t.Errorf("export = %v, want only item-2's line", records)
	}
}

// Someone who may only add to the app's tables sees none of its
// submissions here; their own are on the app page.
func TestSubmissions_CreateOnlyGetsNone(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = fixedRoles{hiddenTablesAccess{hidden: map[string]bool{"t-order": true, "t-items": true}}}
	ws.memberRole = "member"
	ws.perTableRole = true

	if _, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"}); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("detail: %v, want 403", appErr)
	}
	if _, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", ""); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("export: %v, want 403", appErr)
	}
}

// An app the role hides opens through none of its link's routes, and a
// submission to it writes nothing.
func TestAHiddenAppOpensThroughNoneOfItsLinksRoutes(t *testing.T) {
	a, ws := fileFieldApp()
	ws.app.Sections = append(ws.app.Sections, model.WorkspaceAppSection{ID: "sec-list", AppID: "app1", TableID: "t-order", SectionType: "list"})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hidden: true}}
	ctx := context.Background()

	checks := map[string]*model.AppError{}
	_, checks["open"] = a.GetPublicApp(ctx, "tok", testAppUser)
	checks["submit"] = submitFiles(a, testAppUser, map[string]interface{}{"name": "Order 1"})
	_, checks["list"] = a.GetPublicAppListSection(ctx, "tok", "sec-list", testAppUser, 1, 10, "")
	_, checks["linked"] = a.GetPublicAppLinkedItems(ctx, "tok", "t-order", testAppUser, "", 1, 10)
	_, checks["upload"] = a.CheckAppUpload(ctx, "tok", testAppUser)
	_, checks["my submissions"] = a.GetMyAppSubmissions(ctx, "tok", testAppUser)
	_, checks["my submission"] = a.GetMyAppSubmission(ctx, "tok", "sess1", testAppUser)

	for name, appErr := range checks {
		if appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("%s: got %v, want 403", name, appErr)
		}
	}

	if len(ws.rows) != 0 || len(ws.sessions) != 0 {
		t.Errorf("wrote %d rows and %d sessions, want none", len(ws.rows), len(ws.sessions))
	}

	a.WorkspaceRoles = stubAppRoles{stubAppAccess{}}
	if _, appErr := a.GetPublicApp(ctx, "tok", testAppUser); appErr != nil {
		t.Errorf("open an app the role shows: %v", appErr)
	}
	if _, appErr := a.CheckAppUpload(ctx, "tok", testAppUser); appErr != nil {
		t.Errorf("upload to an app the role shows: %v", appErr)
	}
}
