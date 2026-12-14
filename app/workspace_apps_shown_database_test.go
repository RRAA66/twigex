// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

// shownOrderApp is an app with a form of orders and repeating lines, where
// the builder hides the order's discount and the lines' price and amount.
func (s *realtimeScene) shownOrderApp() (*model.WorkspaceApp, model.WorkspaceAppSection, model.WorkspaceAppSection) {
	s.t.Helper()

	hide := func(f model.WorkspaceAppSectionField) model.WorkspaceAppSectionField {
		f.Visible = false
		return f
	}

	name := func() model.WorkspaceAppSectionField {
		return model.WorkspaceAppSectionField{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"}
	}

	discount := s.field(s.orders, "decimal", "", "Discount", nil)
	orders := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.orders, Name: "Order", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{name(), hide(s.appField(s.orders, discount, "decimal"))}}
	lines := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.lines, Name: "Lines", SectionType: "repeating", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{name(), s.appField(s.lines, s.qty, "number"), hide(s.appField(s.lines, s.price, "decimal")),
			hide(s.appField(s.lines, s.amount, "calculations"))}}

	app, appErr := s.a.CreateWorkspaceApp(context.Background(), s.ws, model.WorkspaceApp{Name: "Shown", Sections: []model.WorkspaceAppSection{orders, lines}}, s.boss)
	if appErr != nil {
		s.t.Fatalf("app: %v", appErr)
	}

	return app, orders, lines
}

func (s *realtimeScene) submitShown(app *model.WorkspaceApp, orders, lines model.WorkspaceAppSection, user model.User) {
	s.t.Helper()

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: orders.ID, TableID: s.orders, WorkspaceID: s.ws, Fields: map[string]any{"name": "Shown order"}},
		{SectionID: lines.ID, TableID: s.lines, WorkspaceID: s.ws, Fields: map[string]any{"name": "Shown line", s.qty: "3"}},
	}}
	if _, appErr := s.a.SubmitPublicApp(context.Background(), app.PublicToken, req, &user, ""); appErr != nil {
		s.t.Fatalf("submit as %s: %v", user.Username, appErr)
	}
}

// My submissions show the fields the app shows and no others, by name or by
// value, to an admin and to a member: the order's net shows as the total the
// lines' footer gives.
func TestMySubmissionsShowOnlyTheFieldsTheAppShows(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	preferences, err := sqlstore.NewPreferencesRepository(s.db)
	if err != nil {
		t.Fatal(err)
	}

	s.a.Store.Preferences = preferences
	app, orders, lines := s.shownOrderApp()
	want := map[string][]string{orders.ID: {"name", s.net}, lines.ID: {"name", s.qty}}

	for _, user := range []model.User{s.boss, s.viewer} {
		s.submitShown(app, orders, lines, user)

		sessions, appErr := s.a.GetMyAppSubmissions(context.Background(), app.PublicToken, &user)
		if appErr != nil || len(sessions) != 1 {
			t.Fatalf("%s's sessions = %v, %v; want one", user.Username, sessions, appErr)
		}

		detail, appErr := s.a.GetMyAppSubmission(context.Background(), app.PublicToken, sessions[0].ID, &user)
		if appErr != nil {
			t.Fatalf("%s's detail: %v", user.Username, appErr)
		}

		rows := 0
		for _, sec := range detail.Sections {
			var headers []string
			for _, h := range sec.Headers {
				headers = append(headers, h.HeaderName)
			}

			slices.Sort(headers)
			if !slices.Equal(headers, slices.Sorted(slices.Values(want[sec.SectionID]))) {
				t.Errorf("%s: %s lists %v, want %v", user.Username, sec.SectionName, headers, want[sec.SectionID])
			}

			for _, row := range sec.Tasks {
				rows++
				for key := range row {
					if key != "id" && !slices.Contains(want[sec.SectionID], key) {
						t.Errorf("%s: %s row sends %s = %v, which the app does not show", user.Username, sec.SectionName, key, row[key])
					}
				}
			}
		}

		if rows == 0 {
			t.Errorf("%s sees none of the rows they sent", user.Username)
		}
	}
}
