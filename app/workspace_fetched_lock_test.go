// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

// A value a fetch rule copies from the picked record is the rule's: nobody
// types it, in the grid, a form or an app, and the rule's own save still
// writes it.
func TestAValueAFetchRuleCopiesIsLockedForEveryone(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	products := s.addProducts("Widget", "Gadget")
	ctx := context.Background()

	if _, appErr := s.a.SetFieldSingleLink(ctx, s.ws, s.lines, s.productLink, true, true, s.boss); appErr != nil {
		t.Fatalf("one product a line: %v", appErr)
	}

	unit := s.field(s.lines, "decimal", "", "Unit", nil)
	if _, appErr := s.a.SaveTableRules(ctx, s.ws, s.lines, model.TableRules{FetchFrom: []model.TableFetchRule{
		{Field: unit, LinkField: s.productLink, Col: s.listPrice},
	}}, s.boss); appErr != nil {
		t.Fatalf("fetch rule: %v", appErr)
	}

	s.set(s.boss, s.products, products[0], s.listPrice, "5")
	s.set(s.boss, s.products, products[1], s.listPrice, "6")

	line := s.lineIDs[0]
	if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, s.lines, line, s.productLink, products[1:], products[:1], s.boss, false); appErr != nil {
		t.Fatalf("relink: %v", appErr)
	}

	lines, err := s.a.Store.Workspace.GetTableName(s.lines)
	if err != nil {
		t.Fatalf("lines table: %v", err)
	}

	unitOf := func(id string) string {
		var v *string
		if err := s.db.QueryRow("SELECT `"+unit+"` FROM `"+lines+"` WHERE id = ?", id).Scan(&v); err != nil {
			t.Fatalf("unit of %s: %v", id, err)
		}

		if v == nil {
			return ""
		}

		return *v
	}

	if got := unitOf(line); got != "6" && got != "6.00" {
		t.Fatalf("the rule wrote unit %q on relink, want 6", got)
	}

	for _, user := range []model.User{s.boss, s.clerk} {
		_, appErr := s.a.UpdateWorkspaceTask(ctx, s.ws, s.lines, line, unit, "99", user, "", false)
		if appErr == nil || appErr.Status != http.StatusConflict || appErr.ID != "workspace.field_kept_by_rules" {
			t.Errorf("%s typed the fetched unit: %v, want 409 workspace.field_kept_by_rules", user.Username, appErr)
		}
	}

	if !s.header(s.lines, unit).ReadOnly {
		t.Errorf("the grid offers the fetched unit for editing")
	}

	field := func(name string, i int) model.WorkspaceFormField {
		return model.WorkspaceFormField{ID: model.NewID(), HeaderName: name, Label: name, Visible: true, SortOrder: i}
	}

	_, appErr := s.a.CreateForm(ctx, s.ws, s.lines, model.WorkspaceForm{Name: "Priced", Title: "Priced"},
		[]model.WorkspaceFormField{field("name", 0), field(unit, 1)}, s.boss)
	if appErr == nil || appErr.ID != "workspace.form_field_kept_by_rules" {
		t.Errorf("a form shows the fetched unit: %v, want workspace.form_field_kept_by_rules", appErr)
	}

	hiddenUnit := field(unit, 3)
	hiddenUnit.Visible = false
	form, appErr := s.a.CreateForm(ctx, s.ws, s.lines, model.WorkspaceForm{Name: "Line", Title: "Line"},
		[]model.WorkspaceFormField{field("name", 0), field(s.qty, 1), field(s.productLink, 2), hiddenUnit}, s.boss)
	if appErr != nil {
		t.Fatalf("form: %v", appErr)
	}

	typed := model.FormSubmitRequest{Fields: []model.FormValue{{Name: "name", Value: "Typed"}, {Name: unit, Value: "99"}}}
	if _, appErr := s.a.SubmitForm(ctx, form.PublicToken, typed, &s.boss); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("a form took a typed unit: %v, want 403", appErr)
	}

	sent := model.FormSubmitRequest{Fields: []model.FormValue{{Name: "name", Value: "From the form"}, {Name: s.qty, Value: "1"}, {Name: s.productLink, Value: products[0]}}}
	fromForm, appErr := s.a.SubmitForm(ctx, form.PublicToken, sent, &s.boss)
	if appErr != nil {
		t.Fatalf("form submit: %v", appErr)
	}

	if got := unitOf(fromForm); got != "5" && got != "5.00" {
		t.Errorf("a form's line has unit %q, want the product's 5", got)
	}

	section := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.lines, Name: "Line", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{
			{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"},
			s.appField(s.lines, s.productLink, "link"), s.appField(s.lines, unit, "decimal"),
		}}

	app, appErr := s.a.CreateWorkspaceApp(ctx, s.ws, model.WorkspaceApp{Name: "Lines", Sections: []model.WorkspaceAppSection{section}}, s.boss)
	if appErr != nil {
		t.Fatalf("app: %v", appErr)
	}

	shown, appErr := s.a.GetPublicApp(ctx, app.PublicToken, &s.boss)
	if appErr != nil {
		t.Fatalf("app fill page: %v", appErr)
	}

	for _, f := range shown.Sections[0].Fields {
		if f.HeaderName == unit && !f.ReadOnly {
			t.Errorf("the app offers the fetched unit for typing")
		}
	}

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: section.ID, TableID: s.lines, WorkspaceID: s.ws,
		Fields: map[string]any{"name": "From the app", s.productLink: products[1], unit: "99"}}}}
	if _, appErr := s.a.SubmitPublicApp(ctx, app.PublicToken, req, &s.boss, ""); appErr != nil {
		t.Fatalf("app submit: %v", appErr)
	}

	var fromApp string
	if err := s.db.QueryRow("SELECT id FROM `"+lines+"` WHERE name = ?", "From the app").Scan(&fromApp); err != nil {
		t.Fatalf("the app's line: %v", err)
	}

	if got := unitOf(fromApp); got != "6" && got != "6.00" {
		t.Errorf("the app's line has unit %q, want the product's 6, not the typed 99", got)
	}

	if got := unitOf(line); got != "6" && got != "6.00" {
		t.Errorf("the refused edits left unit %q, want 6", got)
	}
}
