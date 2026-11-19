// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type stubAppAccess struct {
	openAccess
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

type fixedRoles struct{ access interfaces.WorkspaceAccess }

func (f fixedRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return f.access }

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
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				AggregationRules: []model.AggregationRule{{TargetField: "total", SourceSectionID: "sec-rep", SourceField: "amount", Op: "SUM"}},
			},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "order", Visible: true, LinkedID: "l1", ParentTableID: "t-order"}},
			},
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
