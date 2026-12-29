// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

// The clerk sees only the lines of the first order, so the pickers of a
// line's order offer only that order, and a line for another order, which the
// clerk would not see, is refused.

// clerkPicks lets the clerk open the apps and forms of the lines.
func (s *realtimeScene) clerkPicks() {
	s.t.Helper()

	if _, err := s.db.Exec("UPDATE workspace_roles SET permissions = CONCAT(permissions, ' views_grid views_form') WHERE workspace_id = ? AND name = 'clerk'", s.ws); err != nil {
		s.t.Fatalf("clerk views: %v", err)
	}

	preferences, err := sqlstore.NewPreferencesRepository(s.db)
	if err != nil {
		s.t.Fatalf("preferences: %v", err)
	}

	s.a.Store.Preferences = preferences
}

func (s *realtimeScene) lineApp() (string, model.WorkspaceAppSection) {
	s.t.Helper()

	section := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.lines, Name: "Line", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{
			{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"},
			s.appField(s.lines, s.order, "link"),
		}}

	app, appErr := s.a.CreateWorkspaceApp(context.Background(), s.ws, model.WorkspaceApp{Name: "Lines", Sections: []model.WorkspaceAppSection{section}}, s.boss)
	if appErr != nil {
		s.t.Fatalf("app: %v", appErr)
	}

	return app.PublicToken, section
}

func (s *realtimeScene) lineForm() string {
	s.t.Helper()

	field := func(name string, i int) model.WorkspaceFormField {
		return model.WorkspaceFormField{ID: model.NewID(), HeaderName: name, Label: name, Visible: true, SortOrder: i}
	}

	form, appErr := s.a.CreateForm(context.Background(), s.ws, s.lines, model.WorkspaceForm{Name: "Line", Title: "Line"},
		[]model.WorkspaceFormField{field("name", 0), field(s.order, 1)}, s.boss)
	if appErr != nil {
		s.t.Fatalf("form: %v", appErr)
	}

	return form.PublicToken
}

func wantRecordRefused(t *testing.T, what string, appErr *model.AppError) {
	t.Helper()

	if appErr == nil || appErr.Status != http.StatusForbidden || appErr.ID != "workspace.record_not_allowed" {
		t.Errorf("%s gave %v, want workspace.record_not_allowed", what, appErr)
	}
}

func TestAnAppPickerOffersOnlyTheRecordsTheMembersRowRuleShows(t *testing.T) {
	s := newRealtimeScene(t, 3, 0, false)
	s.clerkPicks()
	ctx := context.Background()
	token, section := s.lineApp()

	picked, appErr := s.a.GetPublicAppLinkedItems(ctx, token, s.orders, &s.clerk, "", 1, 50)
	if appErr != nil {
		t.Fatalf("picker: %v", appErr)
	}

	if len(picked.Items) != 1 || picked.Total != 1 || picked.Items[0]["id"] != s.orderIDs[0] {
		t.Errorf("the clerk is offered %d of %d orders: %v, want only %s", len(picked.Items), picked.Total, picked.Items, s.orderIDs[0])
	}

	all, appErr := s.a.GetPublicAppLinkedItems(ctx, token, s.orders, &s.boss, "", 1, 50)
	if appErr != nil || all.Total != 3 {
		t.Errorf("the boss is offered %v (%v), want all 3 orders", all, appErr)
	}

	before := s.load(s.boss, s.lines)
	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: section.ID, TableID: s.lines, WorkspaceID: s.ws,
		Fields: map[string]any{"name": "Hidden line", s.order: s.orderIDs[1]}}}}
	_, appErr = s.a.SubmitPublicApp(ctx, token, req, &s.clerk, "")
	wantRecordRefused(t, "an app line for another order", appErr)
	if after := s.load(s.boss, s.lines); len(after) != len(before) {
		t.Errorf("lines went from %d to %d, want no line added", len(before), len(after))
	}

	req.Sections[0].Fields[s.order] = s.orderIDs[0]
	if _, appErr := s.a.SubmitPublicApp(ctx, token, req, &s.clerk, ""); appErr != nil {
		t.Errorf("an app line for the clerk's order gave %v", appErr)
	}
}

func TestAFormPickerOffersOnlyTheRecordsTheMembersRowRuleShows(t *testing.T) {
	s := newRealtimeScene(t, 3, 0, false)
	s.clerkPicks()
	ctx := context.Background()
	token := s.lineForm()

	picked, appErr := s.a.GetPublicLinkedItems(ctx, token, s.orders, "", 1, 50, &s.clerk)
	if appErr != nil {
		t.Fatalf("picker: %v", appErr)
	}

	if len(picked.Items) != 1 || picked.Items[0].ID != s.orderIDs[0] {
		t.Errorf("the clerk is offered %v, want only %s", picked.Items, s.orderIDs[0])
	}

	req := model.FormSubmitRequest{Fields: []model.FormValue{{Name: "name", Value: "Hidden line"}, {Name: s.order, Value: s.orderIDs[1]}}}
	_, appErr = s.a.SubmitForm(ctx, token, req, &s.clerk)
	wantRecordRefused(t, "a form line for another order", appErr)

	req.Fields[1].Value = s.orderIDs[0]
	if _, appErr := s.a.SubmitForm(ctx, token, req, &s.clerk); appErr != nil {
		t.Errorf("a form line for the clerk's order gave %v", appErr)
	}
}
