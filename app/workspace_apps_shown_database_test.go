// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/interfaces"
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
	hidden := []string{s.price}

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

// orderRuleRoles gives the clerk and the viewer a row rule on the orders,
// showing only the one named shown, and no rule on the lines.
type orderRuleRoles struct {
	inner  *limitedRoles
	orders string
	shown  string
}

func (r orderRuleRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	access := r.inner.Resolve(in)
	if slices.ContainsFunc(in.Roles, func(role model.ProjectWorkspaceRole) bool { return role.Name == "clerk" || role.Name == "user" }) {
		return orderRuleAccess{WorkspaceAccess: access, orders: r.orders, shown: r.shown}
	}

	return access
}

type orderRuleAccess struct {
	interfaces.WorkspaceAccess
	orders string
	shown  string
}

func (o orderRuleAccess) RowScopes(tableID string) []model.RowScope {
	if tableID != o.orders {
		return nil
	}

	return []model.RowScope{{Conditions: []model.RowCondition{{Field: "name", RecordIDs: []string{o.shown}}}}}
}

// A row rule that hides an order hides its lines too, wherever the clerk
// reads them: the grid, one row, the changes sent, a footer and a rollup, and the
// viewer, under the same rule, in their own submissions. Lines of the orders they see, and a line with no order, stay.
func TestARowRuleThatHidesAnOrderHidesItsLines(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	preferences, err := sqlstore.NewPreferencesRepository(s.db)
	if err != nil {
		t.Fatal(err)
	}

	s.a.Store.Preferences = preferences
	s.a.WorkspaceRoles = orderRuleRoles{inner: s.a.WorkspaceRoles.(*limitedRoles), orders: s.orders, shown: "Order 1"}
	ctx := context.Background()
	copied := s.field(s.lines, "calculations", "", "Qty copy", &model.FormulaSpec{Type: "expression", Source: "[" + s.qty + "]"})
	loose := s.task(s.lines, "Loose line")
	s.set(s.boss, s.lines, loose, s.qty, "1")

	seen, hiddenLine := s.lineIDs[:2], s.lineIDs[2]
	want := append(slices.Clone(seen), loose)
	slices.Sort(want)

	grid := s.load(s.clerk, s.lines)
	if got := slices.Sorted(maps.Keys(grid)); !slices.Equal(got, want) {
		t.Errorf("the clerk's grid of lines = %v, want the first order's %v and the loose line", got, seen)
	}

	if _, _, appErr := s.a.GetItemForTableByID(ctx, s.ws, s.lines, hiddenLine, s.clerk); appErr == nil {
		t.Error("the clerk read a line of an order the rule hides")
	}

	footer, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.lines, "", model.FilterPayload{}, s.clerk)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if got := fmt.Sprint(footer[copied]); got != "5" {
		t.Errorf("the clerk's footer of the qty copy = %s, want 5 for the 3 lines they see (%v)", got, footer)
	}

	product := s.addProducts("Widget")[0]
	sold := s.shown[s.products][2]
	if got := fmt.Sprint(s.load(s.clerk, s.products)[product][sold]); got != "4" {
		t.Errorf("the clerk's rollup of the product's qty = %s, want 4 for the 2 lines they see", got)
	}

	s.heard(s.clerk)
	s.set(s.boss, s.lines, hiddenLine, s.qty, "7")
	for _, change := range s.heard(s.clerk) {
		task, _ := change["task"].(map[string]any)
		if fmt.Sprint(task["id"]) == hiddenLine || fmt.Sprint(change["task_id"]) == hiddenLine {
			t.Errorf("the clerk was sent a change to a line of a hidden order: %v", change)
		}
	}

	app, orders, lines := s.shownOrderApp()
	s.submitShown(app, orders, lines, s.boss)
	sessions, appErr := s.a.GetMyAppSubmissions(ctx, app.PublicToken, &s.boss)
	if appErr != nil || len(sessions) != 1 {
		t.Fatalf("boss's sessions = %v, %v", sessions, appErr)
	}

	_, err = s.db.Exec("UPDATE workspace_app_sessions SET submitted_by = ? WHERE id = ?", s.viewer.ID, sessions[0].ID)
	if err != nil {
		t.Fatal(err)
	}

	detail, appErr := s.a.GetMyAppSubmission(ctx, app.PublicToken, sessions[0].ID, &s.viewer)
	if appErr != nil {
		t.Fatalf("the viewer's submission: %v", appErr)
	}

	if len(detail.Sections) == 0 {
		t.Fatal("the viewer's submission has no sections, so the test shows nothing")
	}

	for _, sec := range detail.Sections {
		if len(sec.Tasks) > 0 {
			t.Errorf("the viewer's submission shows %s %v of an order the rule hides", sec.SectionName, sec.Tasks)
		}
	}
}

// The delete dialog says how many lines go with the rows it deletes: those
// of each order, none for a row that is no order, nor for an order with none.
func TestTheLinesADeleteTakesAreCounted(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	ctx := context.Background()
	empty := s.task(s.orders, "Empty order")

	for _, tc := range []struct {
		name    string
		tableID string
		ids     []string
		want    int
	}{
		{"one order", s.orders, s.orderIDs[:1], 2},
		{"both orders", s.orders, s.orderIDs, 4},
		{"an order with no lines", s.orders, []string{empty}, 0},
		{"a line", s.lines, s.lineIDs[:1], 0},
	} {
		got, appErr := s.a.CountLinesDeletedWith(ctx, s.ws, tc.tableID, tc.ids, s.boss)
		if appErr != nil || got != tc.want {
			t.Errorf("%s: %d lines, %v; want %d", tc.name, got, appErr, tc.want)
		}
	}
}

// A member's delete dialog counts only the lines they may see: those their
// row rule leaves, and none of a table their role hides.
func TestAMembersDeleteDialogCountsOnlyTheLinesTheySee(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	ctx := context.Background()

	count := func(user model.User, order string) int {
		t.Helper()
		got, appErr := s.a.CountLinesDeletedWith(ctx, s.ws, s.orders, []string{order}, user)
		if appErr != nil {
			t.Fatalf("count: %v", appErr)
		}

		return got
	}

	if got := count(s.boss, s.orderIDs[1]); got != 2 {
		t.Fatalf("the boss counts %d lines of the second order, want 2", got)
	}

	if got := count(s.clerk, s.orderIDs[0]); got != 2 {
		t.Errorf("the clerk counts %d lines of the order whose lines he sees, want 2", got)
	}

	if got := count(s.clerk, s.orderIDs[1]); got != 0 {
		t.Errorf("the clerk counts %d lines of an order whose lines his rule hides, want 0", got)
	}

	s.a.WorkspaceRoles = &limitedRoles{linesTable: s.lines, orderField: s.order, orders: s.orderIDs, hideTable: s.lines}
	if got := count(s.clerk, s.orderIDs[0]); got != 0 {
		t.Errorf("the clerk counts %d lines in a table his role hides, want 0", got)
	}
}

// A footer whose every column has nothing to total, such as a calculation
// left without a formula, answers with no totals rather than failing.
func TestAFooterWithNothingToTotalAnswers(t *testing.T) {
	s := newLinesShop(t)
	s.field(s.orders, "calculations", "", "Blank", nil)
	s.task(s.orders, "Order A")

	footer, appErr := s.a.GetFilteredTableFooter(context.Background(), s.ws, s.orders, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("footer: %v", appErr)
	}

	if len(footer) != 0 {
		t.Errorf("footer = %v, want no totals", footer)
	}
}

// A clerk whose lines are scoped through their orders filters a rollup of
// the lines by the value they see, their own lines' total, not everyone's.
func TestAScopedRollupFiltersByTheViewersOwnValue(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	s.a.WorkspaceRoles = orderRuleRoles{inner: s.a.WorkspaceRoles.(*limitedRoles), orders: s.orders, shown: "Order 1"}
	products := s.addProducts("Widget", "Gadget")
	sold := s.shown[s.products][2]

	for _, tc := range []struct {
		user  model.User
		value string
		want  []string
	}{
		{s.boss, "3", products[:1]},
		{s.boss, "5", products[:1]},
		{s.clerk, "3", products[:1]},
		{s.clerk, "5", nil},
	} {
		filter := model.FilterPayload{Limit: 50, FlatFilters: []model.Filter{{Field: sold, Operator: "greater_than", Value: tc.value, OperatorBetween: "AND"}}}
		table, appErr := s.a.GetFilteredTableData(context.Background(), s.ws, s.products, "", filter, tc.user, false)
		if appErr != nil {
			t.Fatal(appErr)
		}

		var got []string
		for _, row := range table.DataBase {
			got = append(got, fmt.Sprint(row["id"]))
		}

		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: sold > %s = %v, want %v", tc.user.Username, tc.value, got, tc.want)
		}
	}
}

// An app's calculation over a field the role hides shows the clerk the value
// the server works out with that field, in a submission's detail and in the
// app's export, and never the hidden field itself.
func TestAnAppCalculationOverAHiddenFieldShowsTheClerkItsValue(t *testing.T) {
	s := newRealtimeScene(t, 1, 0, false)
	preferences, err := sqlstore.NewPreferencesRepository(s.db)
	if err != nil {
		t.Fatal(err)
	}

	s.a.Store.Preferences = preferences
	ctx := context.Background()
	if _, err := s.db.Exec("UPDATE workspace_roles SET permissions = CONCAT(permissions, ' views_grid') WHERE workspace_id = ? AND name = 'clerk'", s.ws); err != nil {
		t.Fatal(err)
	}

	amount := s.appField(s.lines, s.amount, "calculations")
	amount.Formula = map[string]any{"type": "expression", "source": "[" + s.qty + "] * [" + s.price + "]"}
	lines := model.WorkspaceAppSection{ID: model.NewID(), WorkspaceID: s.ws, TableID: s.lines, Name: "Lines", SectionType: "form", AllowCreate: true,
		Fields: []model.WorkspaceAppSectionField{
			{ID: model.NewID(), HeaderName: "name", Label: "Name", Visible: true, FieldType: "text"},
			s.appField(s.lines, s.qty, "number"), s.appField(s.lines, s.order, "link"), amount, s.appField(s.lines, s.doubled, "calculations"),
		}}

	app, appErr := s.a.CreateWorkspaceApp(ctx, s.ws, model.WorkspaceApp{Name: "Lines", Sections: []model.WorkspaceAppSection{lines}}, s.boss)
	if appErr != nil {
		t.Fatalf("app: %v", appErr)
	}

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: lines.ID, TableID: s.lines, WorkspaceID: s.ws,
		Fields: map[string]any{"name": "Boss line", s.qty: "3", s.order: s.orderIDs[0]}}}}
	session, appErr := s.a.SubmitPublicApp(ctx, app.PublicToken, req, &s.boss, "")
	if appErr != nil {
		t.Fatalf("submit: %v", appErr)
	}

	var line string
	if err := s.db.QueryRow("SELECT task_id FROM workspace_app_submissions WHERE session_id = ?", session).Scan(&line); err != nil {
		t.Fatal(err)
	}

	s.set(s.boss, s.lines, line, s.price, "1700")

	detail, appErr := s.a.GetSessionDetail(ctx, session, app.ID, s.ws, s.clerk)
	if appErr != nil {
		t.Fatalf("detail: %v", appErr)
	}

	rows := 0
	for _, sec := range detail.Sections {
		for _, row := range sec.Tasks {
			rows++
			for key, v := range row {
				if strings.Contains(fmt.Sprint(v), "1700") {
					t.Errorf("the clerk's detail shows %s = %v, the hidden price", key, v)
				}
			}

			if got := fmt.Sprint(row[s.amount], " ", row[s.doubled]); got != "5100 10200" {
				t.Errorf("the clerk's detail shows amount and doubled %s, want 5100 10200", got)
			}
		}
	}

	if rows == 0 {
		t.Fatal("the clerk's detail has no row, so the test shows nothing")
	}

	export, appErr := s.a.PrepareAppSessionsExport(ctx, app.ID, s.ws, s.clerk, 0, 0, "UTC", "24h")
	if appErr != nil {
		t.Fatalf("export: %v", appErr)
	}

	var out bytes.Buffer
	if err := export.WriteCSV(ctx, &out, nil); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "Boss line") {
		t.Fatalf("the clerk's export %q has no row, so the test shows nothing", out.String())
	}

	if text := out.String(); strings.Contains(text, "1700") || !strings.Contains(text, "5100") || !strings.Contains(text, "10200") {
		t.Errorf("the clerk's export %q shows the hidden price or lacks the amounts worked out from it", text)
	}
}
