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

// singleLinkScene has contacts that each link to one customer, through a
// link both ways whose back-link on the customers takes many contacts.
type singleLinkScene struct {
	*realtimeScene
	customers, contacts string
	customer, back      string
	acme, other         string
	contact             string
}

func newSingleLinkScene(t *testing.T) *singleLinkScene {
	t.Helper()

	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Store.Auth = countingAuth{}
	a.Server.License = &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{Forms: boolPtr(true)},
	}
	ctx := context.Background()

	s := &singleLinkScene{realtimeScene: &realtimeScene{t: t, a: a, db: database}}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Sales", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	s.customers = s.table("Customers")
	s.contacts = s.table("Contacts")
	s.customer = s.field(s.contacts, "link", s.customers, "Customer", nil)
	header, err := a.linkFieldHeader(s.contacts, s.customer)
	if err != nil || header == nil {
		t.Fatalf("link header: %v", err)
	}

	if s.back, err = a.Store.Workspace.GetBackLinkField(ctx, s.ws, header.LinkedID); err != nil {
		t.Fatalf("back-link: %v", err)
	}

	if _, appErr := a.SetFieldSingleLink(ctx, s.ws, s.contacts, s.customer, true, false, s.boss); appErr != nil {
		t.Fatalf("single link: %v", appErr)
	}

	s.acme = s.task(s.customers, "Acme")
	s.other = s.task(s.customers, "Other")
	s.contact = s.task(s.contacts, "A. Acme 1")
	if _, appErr := a.ChangeTaskLinks(ctx, s.ws, s.contacts, s.contact, s.customer, []string{s.acme}, nil, s.boss, false); appErr != nil {
		t.Fatalf("link contact: %v", appErr)
	}

	return s
}

func (s *singleLinkScene) customersOfContact() []string {
	s.t.Helper()

	header, err := s.a.linkFieldHeader(s.contacts, s.customer)
	if err != nil || header == nil {
		s.t.Fatalf("link header: %v", err)
	}

	linked, err := s.a.Store.Workspace.GetLinkedIDsBatch(context.Background(), header.LinkedID, []string{s.contact})
	if err != nil {
		s.t.Fatalf("links: %v", err)
	}

	var ids []string
	for _, item := range linked[s.contact] {
		ids = append(ids, item.ID)
	}

	return ids
}

func (s *singleLinkScene) wantRefusedAndKept(what string, appErr *model.AppError) {
	s.t.Helper()

	s.wantRefusedWithAndKept(what, "workspace.task_link_single", appErr)
}

func (s *singleLinkScene) wantRefusedWithAndKept(what, id string, appErr *model.AppError) {
	s.t.Helper()

	if appErr == nil || appErr.Status != http.StatusBadRequest || appErr.ID != id {
		s.t.Errorf("%s gave %v, want %s", what, appErr, id)
	}

	if got := s.customersOfContact(); !slices.Equal(got, []string{s.acme}) {
		s.t.Errorf("after %s the contact links to %v, want only Acme", what, got)
	}
}

func TestTheBackLinkCannotGiveAContactASecondCustomer(t *testing.T) {
	s := newSingleLinkScene(t)

	_, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.customers, s.other, s.back, []string{s.contact}, nil, s.boss, false)
	s.wantRefusedWithAndKept("linking the contact from another customer", "workspace.task_back_link_single", appErr)
}

func TestAnAppListPickCannotGiveAContactASecondCustomer(t *testing.T) {
	s := newSingleLinkScene(t)
	ctx := context.Background()

	form := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.customers, Name: "Customer", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"}}}
	list := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.contacts, Name: "Contacts", SectionType: "list", SortOrder: 1}
	app, appErr := s.a.CreateWorkspaceApp(ctx, s.ws, model.WorkspaceApp{Name: "Customer with contacts", Sections: []model.WorkspaceAppSection{form, list}}, s.boss)
	if appErr != nil {
		t.Fatalf("app: %v", appErr)
	}

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: form.ID, TableID: s.customers, WorkspaceID: s.ws, Fields: map[string]any{"name": "Hunt Customer X"}},
		{SectionID: list.ID, LinkedItems: []string{s.contact}},
	}}
	_, appErr = s.a.SubmitPublicApp(ctx, app.PublicToken, req, &s.boss, "")
	s.wantRefusedAndKept("an app list pick", appErr)
}

func TestAFormCannotGiveAContactASecondCustomerThroughTheBackLink(t *testing.T) {
	s := newSingleLinkScene(t)
	ctx := context.Background()

	field := func(name string, i int) model.WorkspaceFormField {
		return model.WorkspaceFormField{ID: model.NewID(), HeaderName: name, Label: name, Visible: true, SortOrder: i}
	}

	form, appErr := s.a.CreateForm(ctx, s.ws, s.customers, model.WorkspaceForm{Name: "Customer", Title: "Customer"},
		[]model.WorkspaceFormField{field("name", 0), field(s.back, 1)}, s.boss)
	if appErr != nil {
		t.Fatalf("form: %v", appErr)
	}

	req := model.FormSubmitRequest{Fields: []model.FormValue{{Name: "name", Value: "From the form"}, {Name: s.back, Value: s.contact}}}
	_, appErr = s.a.SubmitForm(ctx, form.PublicToken, req, &s.boss)
	s.wantRefusedAndKept("a form", appErr)
}
