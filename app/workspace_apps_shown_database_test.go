// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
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

// mentions reports where v names one of hidden, as a key or a value, at any
// depth.
func mentions(v any, hidden []string, at string) []string {
	var found []string
	switch val := v.(type) {
	case map[string]any:
		for k, inner := range val {
			if slices.Contains(hidden, k) {
				found = append(found, at+"."+k)
			}

			found = append(found, mentions(inner, hidden, at+"."+k)...)
		}
	case []map[string]any:
		for i, inner := range val {
			found = append(found, mentions(inner, hidden, fmt.Sprintf("%s[%d]", at, i))...)
		}
	case []any:
		for i, inner := range val {
			found = append(found, mentions(inner, hidden, fmt.Sprintf("%s[%d]", at, i))...)
		}
	case []string:
		for i, inner := range val {
			found = append(found, mentions(inner, hidden, fmt.Sprintf("%s[%d]", at, i))...)
		}
	case string:
		if slices.Contains(hidden, val) {
			found = append(found, at)
		}
	}

	return found
}

// A row the clerk reads, from the grid, one task, or a change sent to them,
// names none of the fields their role hides, not even in the list of the
// fields an app submission locked.
func TestARowNamesNoFieldTheRoleHides(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	s.heard(s.clerk)
	s.submitLine(s.orderIDs[0], "4", "5")
	hidden := []string{s.price, s.amount, s.doubled}

	changes := s.heard(s.clerk)
	if len(changes) == 0 {
		t.Fatal("the clerk heard nothing of the new line")
	}

	for i, change := range changes {
		for _, at := range mentions(map[string]any(change), hidden, fmt.Sprintf("change %d", i)) {
			t.Errorf("the clerk was sent a hidden field at %s", at)
		}
	}

	table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.lines, "", model.FilterPayload{Limit: 500}, s.clerk, false)
	if appErr != nil {
		t.Fatal(appErr)
	}

	locked := 0
	for i, row := range table.DataBase {
		if l, _ := row["locked_fields"].([]string); len(l) > 0 {
			locked++
		}

		for _, at := range mentions(row, hidden, fmt.Sprintf("grid row %d", i)) {
			t.Errorf("the clerk's grid names a hidden field at %s", at)
		}

		item, _, appErr := s.a.GetItemForTableByID(context.Background(), s.ws, s.lines, fmt.Sprint(row["id"]), s.clerk)
		if appErr != nil {
			t.Fatal(appErr)
		}

		for _, at := range mentions(item, hidden, fmt.Sprintf("task %v", row["name"])) {
			t.Errorf("the clerk's task names a hidden field at %s", at)
		}
	}

	if locked == 0 {
		t.Error("no row the clerk sees has locked fields, so the test shows nothing")
	}
}
