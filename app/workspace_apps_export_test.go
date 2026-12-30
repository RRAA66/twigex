// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

// noGridRole is a role without view_grid.
const noGridRole = "no-grid"

type fakeAppExportStore struct {
	store.WorkspaceStore
	app         *model.WorkspaceApp
	sessions    []model.WorkspaceAppSession
	submissions []model.WorkspaceAppSubmission
	rows        map[string]map[string]interface{} // taskID -> row
	// memberRole defaults to "admin", which holds PermissionUpdateApp.
	memberRole   string
	appPerms     []model.AppPermission
	perTableRole bool
	notMember    bool
	// seen are the rows RowsMatching answers the viewer sees.
	seen []string
	// visible is what the sessions were last listed through.
	visible []model.AppSessionScope
	// pages are the limit and first index of each page the export read.
	pages [][2]int
	// reads counts the calls of each method reading a session's rows.
	reads map[string]int
	// linkTables are the tables a master link may pick.
	linkTables []model.FormLinkTable
}

func (f *fakeAppExportStore) GetAppLinkTables(context.Context, string) ([]model.FormLinkTable, error) {
	return f.linkTables, nil
}

func (f *fakeAppExportStore) read(method string) {
	if f.reads == nil {
		f.reads = map[string]int{}
	}
	f.reads[method]++
}

func (f *fakeAppExportStore) GetUserByUserID(string, string) (*model.WorkspaceMember, error) {
	if f.notMember {
		return nil, nil
	}
	role := f.memberRole
	if role == "" {
		role = "admin"
	}
	return &model.WorkspaceMember{Role: role}, nil
}

func (f *fakeAppExportStore) IsMember(string, string) (bool, error) {
	return !f.notMember, nil
}

func (f *fakeAppExportStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return nil, nil
}

func (f *fakeAppExportStore) UserHasAnyGroupAccess(string, string) (bool, error) {
	return false, nil
}

func (f *fakeAppExportStore) GetGroupRolesForUser(string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppExportStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	var roles []model.ProjectWorkspaceRole
	for _, name := range names {
		if name == "admin" {
			roles = append(roles, model.ProjectWorkspaceRole{ID: "r-admin", Name: "admin", Permissions: []string{model.PermissionUpdateApp, model.PermissionViewGrid}})
			continue
		}
		if name == noGridRole {
			roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name})
			continue
		}
		roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name, PerTableMode: f.perTableRole, Permissions: []string{model.PermissionViewGrid}})
	}
	return roles, nil
}

func (*fakeAppExportStore) GetRowRulesForRoleIDs(context.Context, []string) ([]model.RowRule, error) {
	return nil, nil
}

func (*fakeAppExportStore) GetFieldPermissionsForRoleIDs(context.Context, []string) ([]model.FieldPermission, error) {
	return nil, nil
}

func (*fakeAppExportStore) GetStatusMovesForRoleIDs(context.Context, []string) ([]model.StatusMove, error) {
	return nil, nil
}

func (f *fakeAppExportStore) GetTablePermissionsForRoles([]string, string) ([]model.TablePermission, error) {
	return nil, nil
}

func (f *fakeAppExportStore) GetAppPermissionsForRoles(context.Context, []string, string) ([]model.AppPermission, error) {
	return f.appPerms, nil
}

// Only a viewer's own scope limits the rows; none of the fake's are deleted.
func (f *fakeAppExportStore) RowsMatching(_ context.Context, _ string, ids []string, filter model.SQLFilter) (map[string]bool, error) {
	f.read("matching")
	if filter.SQL == liveRowSQL {
		return matchingIDs(ids, ids...), nil
	}
	return matchingIDs(ids, f.seen...), nil
}

func (f *fakeAppExportStore) GetUserTimezone(string) (*model.UserTimezone, error) {
	return nil, nil
}

func (f *fakeAppExportStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

func (f *fakeAppExportStore) GetAllTablesBasic(string) ([]model.WorkspaceTable, error) {
	var tables []model.WorkspaceTable
	for _, sec := range f.app.Sections {
		tables = append(tables, model.WorkspaceTable{ID: sec.TableID})
	}
	return tables, nil
}

func (f *fakeAppExportStore) GetApp(context.Context, string, string) (*model.WorkspaceApp, error) {
	return f.app, nil
}

func (f *fakeAppExportStore) GetAppSessionsPage(_ context.Context, _ string, dateFrom, dateTo int64, limit int, after *model.WorkspaceAppSession) ([]model.WorkspaceAppSession, error) {
	var inRange []model.WorkspaceAppSession
	for _, s := range f.sessions {
		if (dateFrom == 0 || s.SubmittedAt >= dateFrom) && (dateTo == 0 || s.SubmittedAt <= dateTo) {
			inRange = append(inRange, s)
		}
	}

	start := 0
	if after != nil {
		start = slices.IndexFunc(inRange, func(s model.WorkspaceAppSession) bool { return s.ID == after.ID }) + 1
	}
	f.pages = append(f.pages, [2]int{limit, start})

	return inRange[start:min(start+limit, len(inRange))], nil
}

// exportAppCSV writes app1's submissions file as the export endpoint does.
func exportAppCSV(a *App, user model.User, dateFrom, dateTo int64, timezone, clock string) ([]byte, *model.AppError) {
	export, appErr := a.PrepareAppSessionsExport(context.Background(), "app1", "ws1", user, dateFrom, dateTo, timezone, clock)
	if appErr != nil {
		return nil, appErr
	}

	var buf bytes.Buffer
	if err := export.WriteCSV(context.Background(), &buf, nil); err != nil {
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	return buf.Bytes(), nil
}

func (f *fakeAppExportStore) GetAppSessions(_ context.Context, _ string, _, _ int, _, _ int64, visible []model.AppSessionScope) ([]model.WorkspaceAppSession, int, error) {
	f.visible = visible
	return f.sessions, len(f.sessions), nil
}

// IsAppSessionVisible stands in for the scope's SQL: a limited viewer sees
// the sessions listed and no other.
func (f *fakeAppExportStore) IsAppSessionVisible(_ context.Context, sessionID, _ string, visible []model.AppSessionScope) (bool, error) {
	f.visible = visible
	return slices.ContainsFunc(f.sessions, func(s model.WorkspaceAppSession) bool { return s.ID == sessionID }), nil
}

func (f *fakeAppExportStore) GetAppSessionsSubmissions(_ context.Context, _ string, sessionIDs []string) ([]model.WorkspaceAppSubmission, error) {
	f.read("submissions")
	var out []model.WorkspaceAppSubmission
	for _, s := range f.submissions {
		if slices.Contains(sessionIDs, s.SessionID) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeAppExportStore) GetAppSessionsLinkedItems(context.Context, string, []string) ([]model.WorkspaceAppSubmissionLink, error) {
	return nil, nil
}

func (f *fakeAppExportStore) GetTableName(tableID string) (string, error) {
	return tableID, nil
}

func (f *fakeAppExportStore) GetAppSectionRows(_ context.Context, _ string, ids []string) (map[string]map[string]interface{}, error) {
	f.read("rows")
	rows := map[string]map[string]interface{}{}
	for _, id := range ids {
		if row := f.rows[id]; row != nil {
			rows[id] = row
		}
	}
	return rows, nil
}

func (f *fakeAppExportStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("not implemented in test fake")
}

func exportAppTestApp(ws *fakeAppExportStore) *App {
	return &App{
		Store: store.Store{Workspace: ws},
		ConfigStore: config.ConfigStore{
			Config: &model.ServerConfig{
				SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)},
			},
		},
	}
}

// Collapsing repeating rows into one CSV row would keep only the last
// row's values per column.
func TestExportAppSessionsCSV_ExpandsRepeatingRows(t *testing.T) {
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

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	if len(records) != 3 { // header + 2 expanded rows
		t.Fatalf("got %d CSV rows (incl. header), want 3 (header + 2 line items): %v", len(records), records)
	}

	header := records[0]
	col := func(name string) int {
		for i, h := range header {
			if h == name {
				return i
			}
		}
		t.Fatalf("column %q not found in header %v", name, header)
		return -1
	}
	customerCol, lineTotalCol := col("Order: Customer"), col("Items: Line Total")

	if records[1][customerCol] != "Acme Inc" || records[2][customerCol] != "Acme Inc" {
		t.Errorf("form section value should repeat on every expanded row, got %q and %q", records[1][customerCol], records[2][customerCol])
	}
	gotTotals := map[string]bool{records[1][lineTotalCol]: true, records[2][lineTotalCol]: true}
	if !gotTotals["10"] || !gotTotals["5.5"] {
		t.Errorf("expected one row per line item (10 and 5.5), got %v and %v", records[1][lineTotalCol], records[2][lineTotalCol])
	}
}

func TestExportAppSessionsCSV_ReadsTheSessionsInChunks(t *testing.T) {
	ws := &fakeAppExportStore{app: &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "customer", Label: "Customer", Visible: true}},
		}},
	}}
	for i := range taskExportChunk + 1 {
		ws.sessions = append(ws.sessions, model.WorkspaceAppSession{ID: fmt.Sprintf("s%d", i), AppID: "app1", SubmittedAt: 100})
	}

	data, appErr := exportAppCSV(exportAppTestApp(ws), model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	if len(records) != taskExportChunk+2 || records[len(records)-1][0] != fmt.Sprintf("s%d", taskExportChunk) {
		t.Errorf("got %d CSV rows, want a header and %d sessions", len(records), taskExportChunk+1)
	}

	if want := [][2]int{{taskExportChunk, 0}, {taskExportChunk, taskExportChunk}}; !slices.Equal(ws.pages, want) {
		t.Errorf("read pages %v, want %v", ws.pages, want)
	}
}

// A page of sessions reads its submissions and each section's rows once,
// however many sessions it holds.
func TestExportAppSessionsCSV_ReadsEachPagesRowsTogether(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = nil
	ws.sessions, ws.submissions = nil, nil
	for i := range taskExportChunk + 1 {
		id := fmt.Sprintf("s%d", i)
		ws.sessions = append(ws.sessions, model.WorkspaceAppSession{ID: id, AppID: "app1", SubmittedAt: 100})
		ws.submissions = append(ws.submissions,
			model.WorkspaceAppSubmission{SessionID: id, SectionID: "sec-form", TaskID: "order-1"},
			model.WorkspaceAppSubmission{SessionID: id, SectionID: "sec-rep", TaskID: "item-1"},
			model.WorkspaceAppSubmission{SessionID: id, SectionID: "sec-rep", TaskID: "item-2"})
	}

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if lines := strings.Count(string(data), "\n"); lines != 1+2*(taskExportChunk+1) {
		t.Errorf("got %d lines, want a header and two per session", lines)
	}

	if want := map[string]int{"submissions": 2, "rows": 4}; !maps.Equal(ws.reads, want) {
		t.Errorf("reads = %v, want %v: one per page and section", ws.reads, want)
	}
}

// The export keeps the sessions the Submissions tab lists: those with a live
// row the viewer sees, worked out a page at a time.
func TestExportAppSessionsCSV_KeepsOnlySessionsWithARowTheViewerSees(t *testing.T) {
	for _, tc := range []struct {
		seen []string
		want int
	}{
		{nil, 1},
		{[]string{"order-1"}, 2},
	} {
		a, ws := exportHiddenItemsApp()
		a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-items", ownOnly: "t-order"}}
		ws.memberRole = "member"
		ws.perTableRole = true
		ws.seen = tc.seen

		data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
		if appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}
		if lines := strings.Count(string(data), "\n"); lines != tc.want {
			t.Errorf("seen %v: got %d lines, want %d", tc.seen, lines, tc.want)
		}
		if ws.reads["matching"] > 2 {
			t.Errorf("seen %v: %d row checks, want one for the sessions and one for the rows", tc.seen, ws.reads["matching"])
		}
	}
}

func TestExportAppSessionsCSV_SingleRowWhenNoRepeatingSections(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "customer", Label: "Customer", Visible: true}},
			},
		},
	}
	ws := &fakeAppExportStore{
		app:      app,
		sessions: []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{
			{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"},
		},
		rows: map[string]map[string]interface{}{
			"order-1": {"id": "order-1", "customer": "Acme Inc"},
		},
	}
	a := exportAppTestApp(ws)

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	if len(records) != 2 { // header + 1 row
		t.Fatalf("got %d CSV rows (incl. header), want 2: %v", len(records), records)
	}
}

func TestExportAppSessionsCSV_KeepsOnlySessionsInTheDateRange(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "customer", Label: "Customer", Visible: true}},
		}},
	}
	ws := &fakeAppExportStore{
		app: app,
		sessions: []model.WorkspaceAppSession{
			{ID: "early", AppID: "app1", SubmittedAt: 100},
			{ID: "inside", AppID: "app1", SubmittedAt: 200},
			{ID: "late", AppID: "app1", SubmittedAt: 300},
		},
	}
	a := exportAppTestApp(ws)

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 150, 250, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}

	if len(records) != 2 || records[1][0] != "inside" {
		t.Fatalf("want only the session inside the range, got %v", records)
	}
}

func TestExportAppSessionsCSV_RendersLinkedFieldDisplayName(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "customer", Label: "Customer", Visible: true},
					{HeaderName: "tags", Label: "Tags", Visible: true},
				},
			},
		},
	}
	ws := &fakeAppExportStore{
		app:      app,
		sessions: []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{
			{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"},
		},
		rows: map[string]map[string]interface{}{
			"order-1": {
				"id":       "order-1",
				"customer": map[string]interface{}{"id": "c1", "name": "Acme Corp"},
				"tags": []interface{}{
					map[string]interface{}{"id": "t1", "name": "Urgent"},
					map[string]interface{}{"id": "t2", "name": "VIP"},
				},
			},
		},
	}
	a := exportAppTestApp(ws)

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	header := records[0]
	col := func(name string) int {
		for i, h := range header {
			if h == name {
				return i
			}
		}
		t.Fatalf("column %q not found in header %v", name, header)
		return -1
	}
	if got := records[1][col("Order: Customer")]; got != "Acme Corp" {
		t.Errorf("customer cell = %q, want %q", got, "Acme Corp")
	}
	if got := records[1][col("Order: Tags")]; got != "Urgent, VIP" {
		t.Errorf("tags cell = %q, want %q", got, "Urgent, VIP")
	}
}

// Submissions open as forms do: to whoever edits apps, and to a member who
// may open the app and sees one of its tables in Grid. No grant on the app
// adds to that.
func TestAppSessionAccess_FollowsTheGrid(t *testing.T) {
	app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
		{ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form"},
	}}
	sessions := func(ws *fakeAppExportStore) *model.AppError {
		_, _, appErr := exportAppTestApp(ws).GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 50, 0, 0, 0)
		return appErr
	}

	t.Run("a member who sees the app's table gets its sessions and export", func(t *testing.T) {
		ws := &fakeAppExportStore{app: app, memberRole: "member"}
		if appErr := sessions(ws); appErr != nil {
			t.Fatalf("sessions: %+v", appErr)
		}
		if _, appErr := exportAppCSV(exportAppTestApp(ws), model.User{ID: "u1"}, 0, 0, "UTC", ""); appErr != nil {
			t.Fatalf("export: %+v", appErr)
		}
	})

	t.Run("a per-table member who sees none of its tables is refused, app member or not", func(t *testing.T) {
		ws := &fakeAppExportStore{app: app, memberRole: "member", perTableRole: true}
		if appErr := sessions(ws); appErr == nil || appErr.Status != http.StatusForbidden {
			t.Fatalf("got %+v, want 403", appErr)
		}
	})

	t.Run("an app without sections is only for those who edit apps", func(t *testing.T) {
		empty := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
		if appErr := sessions(&fakeAppExportStore{app: empty, memberRole: "member"}); appErr == nil || appErr.Status != http.StatusForbidden {
			t.Fatalf("member: got %+v, want 403", appErr)
		}
		if appErr := sessions(&fakeAppExportStore{app: empty}); appErr != nil {
			t.Fatalf("admin: %+v", appErr)
		}
	})

	t.Run("non-member without workspace permission is refused", func(t *testing.T) {
		if appErr := sessions(&fakeAppExportStore{app: app, notMember: true}); appErr == nil || appErr.Status != http.StatusForbidden {
			t.Fatalf("got %+v, want 403", appErr)
		}
	})
}

func exportSingleOrder(t *testing.T, fields []model.WorkspaceAppSectionField, row map[string]interface{}) [][]string {
	t.Helper()

	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", Name: "=Order", TableID: "t-order", SectionType: "form", Fields: fields},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"}},
		rows:        map[string]map[string]interface{}{"order-1": row},
	}

	data, appErr := exportAppCSV(exportAppTestApp(ws), model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if !strings.HasPrefix(string(data), "\xEF\xBB\xBF") {
		t.Errorf("want the file to start with a UTF-8 byte order mark, as the form export does")
	}

	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}

	return records
}

// A Simple amount worked out from a decimal field prints with its two
// decimals, as the app page shows it; one of whole numbers stays whole.
func TestExportAppSessionsCSV_PrintsAnAmountOfDecimalsWithTwoDecimals(t *testing.T) {
	arg := func(name string) map[string]any { return map[string]any{"type": "field", "value": name} }
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
		{HeaderName: "price", Label: "Price", Visible: true, FieldType: "decimal"},
		{HeaderName: "net", Label: "Net", Visible: true, FieldType: "calculations", Formula: map[string]any{"name": "PRODUCT", "args": []any{arg("qty"), arg("price")}}},
		{HeaderName: "count", Label: "Count", Visible: true, FieldType: "calculations", Formula: map[string]any{"name": "SUM", "args": []any{arg("qty"), arg("qty")}}},
	}

	records := exportSingleOrder(t, fields, map[string]any{"id": "order-1", "qty": int64(1), "price": "3.50", "net": "3.5", "count": "2"})

	want := []string{"1", "3.50", "3.50", "2"}
	if got := records[1][3:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("cells = %v, want %v", got, want)
	}
}

func TestExportAppSessionsCSV_KeepsCellsFromRunningAsFormulas(t *testing.T) {
	records := exportSingleOrder(t,
		[]model.WorkspaceAppSectionField{{HeaderName: "note", Label: "+Note", Visible: true}},
		map[string]interface{}{"id": "order-1", "note": "=HYPERLINK(\"http://x\")"},
	)

	if got := records[0][3]; got != "'=Order: +Note" {
		t.Errorf("header = %q, want it kept from running as a formula", got)
	}
	if got := records[1][3]; got != "'=HYPERLINK(\"http://x\")" {
		t.Errorf("cell = %q, want it kept from running as a formula", got)
	}
}

func TestExportAppSessionsCSV_FieldsWithTheSameLabelKeepTheirOwnColumns(t *testing.T) {
	records := exportSingleOrder(t,
		[]model.WorkspaceAppSectionField{
			{HeaderName: "start", Label: "Date", Visible: true},
			{HeaderName: "end", Label: "Date", Visible: true},
		},
		map[string]interface{}{"id": "order-1", "start": "2026-01-01", "end": "2026-02-01"},
	)

	if got := records[1][3:]; len(got) != 2 || got[0] != "2026-01-01" || got[1] != "2026-02-01" {
		t.Errorf("cells = %v, want each date in its own column", got)
	}
}

func TestExportAppSessionsCSV_PrintsFileNamesAndTheSubmissionTime(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "contract", Label: "Contract", Visible: true}},
		}},
	}
	ws := &fakeAppExportStore{
		app:         app,
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1", SubmittedAt: 1794572822}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"}},
		rows: map[string]map[string]interface{}{
			"order-1": {"id": "order-1", "contract": []map[string]interface{}{
				{"id": "f1", "name": "contract.pdf", "size": 10},
				{"id": "f2", "name": "scan.png", "size": 20},
			}},
		},
	}

	for _, tc := range []struct{ clock, want string }{
		{"", "13.11.2026 14:27"},
		{"12h", "11/13/2026 2:27 PM"},
	} {
		data, appErr := exportAppCSV(exportAppTestApp(ws), model.User{ID: "u1"}, 0, 0, "Europe/Riga", tc.clock)
		if appErr != nil {
			t.Fatalf("ExportAppSessionsCSV: %v", appErr)
		}

		records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
		if err != nil {
			t.Fatalf("failed to parse CSV output: %v", err)
		}

		if got := records[1][1]; got != tc.want {
			t.Errorf("clock %q: submitted at %q, want %q", tc.clock, got, tc.want)
		}
		if got := records[1][3]; got != "contract.pdf, scan.png" {
			t.Errorf("contract = %q, want the file names", got)
		}
	}
}

func TestExportAppSessionsCSV_PrintsNumbersAsTheSubmissionShowsThem(t *testing.T) {
	records := exportSingleOrder(t,
		[]model.WorkspaceAppSectionField{
			{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
			{HeaderName: "price", Label: "Price", Visible: true, FieldType: "decimal"},
			{HeaderName: "total", Label: "Total", Visible: true, FieldType: "calculations"},
			{HeaderName: "gross", Label: "Gross", Visible: true, FieldType: "calculations", Formula: map[string]any{"type": "expression", "source": "[qty] * 3.75"}},
			{HeaderName: "code", Label: "Code", Visible: true, FieldType: "text"},
			{HeaderName: "ordered", Label: "Ordered", Visible: true, FieldType: "date"},
			{HeaderName: "due_date", Label: "Due", Visible: true, FieldType: "default_date"},
		},
		map[string]interface{}{"id": "order-1", "qty": int64(2), "price": "10.00", "total": 4.5, "code": "007",
			"ordered": time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), "due_date": "2026-04-03"},
	)

	// As the submission shows them: a Simple calculation with up to two
	// decimals, an Advanced one with two, dates as the grid's task report.
	want := []string{"2", "10.00", "4.5", "7.50", "007", "12.03.2026", "03.04.2026"}
	if got := records[1][3:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("cells = %v, want %v", got, want)
	}
}

func TestExportAppSessionsCSV_NamesAPersonInFull(t *testing.T) {
	person := map[string]interface{}{"id": "u2", "name": "Anna", "lastname": "Berzina"}
	option := map[string]interface{}{"id": "o1", "name": "Ship", "color": "#16a34a"}

	if got := csvCellText(person); got != "Anna Berzina" {
		t.Errorf("person = %q, want %q", got, "Anna Berzina")
	}

	if got := csvCellText(option); got != "Ship" {
		t.Errorf("option = %q, want %q", got, "Ship")
	}
}

func TestExportAppSessionsCSV_PrintsCheckboxesAsCalculationsDo(t *testing.T) {
	records := exportSingleOrder(t,
		[]model.WorkspaceAppSectionField{
			{HeaderName: "urgent", Label: "Urgent", Visible: true, FieldType: "bool"},
			{HeaderName: "rush", Label: "Rush", Visible: true, FieldType: "bool"},
			{HeaderName: "big", Label: "Big", Visible: true, FieldType: "calculations"},
			{HeaderName: "never", Label: "Never ticked", Visible: true, FieldType: "bool"},
		},
		map[string]interface{}{"id": "order-1", "urgent": int64(1), "rush": int64(0), "big": "FALSE"},
	)

	want := []string{"TRUE", "FALSE", "FALSE", "FALSE"}
	if got := records[1][3:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("cells = %v, want %v", got, want)
	}
}

func TestExportAppSessionsCSV_HeadsOnlyTheColumnsTheRoleSees(t *testing.T) {
	ws := &fakeAppExportStore{
		memberRole: "member",
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form", Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "name", Label: "Name", Visible: true},
				{HeaderName: "margin", Label: "Margin", Visible: true},
				{HeaderName: "note", Label: "Note", Visible: false},
			}},
		}},
	}
	a := exportAppTestApp(ws)
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"margin": model.FieldAccessHidden}}}

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("export: %v", appErr)
	}

	header, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).Read()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(header[3:], "|"); got != "Order: Name" {
		t.Errorf("columns = %q, want only Order: Name", got)
	}
}

// A row edited after it was sent, in Grid or with "Edit anyway", shows its
// calculations as Grid works them out from it now, not as they were stored
// when it was sent; date calculations, never stored, are filled the same way.
func TestExportAppSessionsCSV_WorksCalculationsOutFromTheRowAsItIsNow(t *testing.T) {
	product := map[string]any{"name": "PRODUCT", "args": []any{map[string]any{"type": "field", "value": "qty"}, map[string]any{"type": "field", "value": "price"}}}
	days := map[string]any{"name": "DATEDIF", "args": []any{map[string]any{"type": "field", "value": "ordered"}, map[string]any{"type": "field", "value": "delivered"}, map[string]any{"type": "const", "value": "D"}}}
	year := map[string]any{"name": "YEAR", "args": []any{map[string]any{"type": "field", "value": "ordered"}}}
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
		{HeaderName: "total", Label: "Total", Visible: true, FieldType: "calculations", Formula: product},
		{HeaderName: "days", Label: "Days", Visible: true, FieldType: "calculations", Formula: days},
		{HeaderName: "year", Label: "Year", Visible: true, FieldType: "calculations", Formula: year},
		{HeaderName: "typed", Label: "Typed", Visible: true, FieldType: "calculations"},
	}
	row := func() map[string]any {
		return map[string]any{
			"id": "order-1", "qty": int64(3), "price": "2.50", "total": "5.00", "typed": "9",
			"ordered":   time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC),
			"delivered": time.Date(2026, 3, 23, 0, 0, 0, 0, time.UTC),
		}
	}

	records := exportSingleOrder(t, fields, row())
	want := []string{"3", "7.5", "11", "2026", "9"}
	if got := records[1][3:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("cells = %v, want %v", got, want)
	}

	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form", Fields: fields},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"}},
		rows:        map[string]map[string]interface{}{"order-1": row()},
	}
	detail, appErr := exportAppTestApp(ws).GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("detail: %+v", appErr)
	}
	task := detail.Sections[0].Tasks[0]
	if task["total"] != "7.5" || task["days"] != "11" || task["year"] != "2026" || task["typed"] != "9" {
		t.Errorf("detail = total %v, days %v, year %v, typed %v; want 7.5, 11, 2026 and the typed 9", task["total"], task["days"], task["year"], task["typed"])
	}
}

// TAX_TOTAL and TAX_AMOUNT are worked out too, not left empty; 3.50 at 21%
// is 4.24 as the grid shows it.
func TestExportAppSessionsCSV_WorksTaxCalculationsOut(t *testing.T) {
	tax := func(name string) map[string]any {
		return map[string]any{"name": name, "args": []any{map[string]any{"type": "field", "value": "qty"}, map[string]any{"type": "field", "value": "price"}, map[string]any{"type": "const", "value": "21"}}}
	}
	gross := map[string]any{"type": "expression", "source": "[qty] * [price] * 1.21"}
	records := exportSingleOrder(t,
		[]model.WorkspaceAppSectionField{
			{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
			{HeaderName: "price", Label: "Price", Visible: true, FieldType: "decimal"},
			{HeaderName: "total", Label: "Total", Visible: true, FieldType: "calculations", Formula: tax("TAX_TOTAL")},
			{HeaderName: "vat", Label: "VAT", Visible: true, FieldType: "calculations", Formula: tax("TAX_AMOUNT")},
			{HeaderName: "gross", Label: "Gross", Visible: true, FieldType: "calculations", Formula: gross},
		},
		map[string]any{"id": "order-1", "qty": int64(1), "price": "3.50", "total": "9", "vat": nil, "gross": nil},
	)

	want := []string{"1", "3.50", "4.24", "0.74", "4.24"}
	if got := records[1][3:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("cells = %v, want %v", got, want)
	}
}

// A date follows the user's clock setting, as the task report does.
func TestExportAppSessionsCSV_WritesDatesInTheUsersLayout(t *testing.T) {
	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form", Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "ordered", Label: "Ordered", Visible: true, FieldType: "date"},
			}},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"}},
		rows:        map[string]map[string]interface{}{"order-1": {"id": "order-1", "ordered": time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)}},
	}

	data, appErr := exportAppCSV(exportAppTestApp(ws), model.User{ID: "u1"}, 0, 0, "UTC", "12h")
	if appErr != nil {
		t.Fatalf("export: %+v", appErr)
	}
	if !strings.Contains(string(data), ",03/12/2026") {
		t.Errorf("want the date as 03/12/2026 for a 12-hour clock, got %q", data)
	}
}

// A submission is listed with its main record's Name, so entries can be told
// apart, unless the viewer may not see that Name.
func TestAppSessions_NameEachSessionAfterItsMainRecord(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = nil
	ws.rows["order-1"]["name"] = "INV-0004"

	sessions, _, appErr := a.GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 50, 0, 0, 0)
	if appErr != nil {
		t.Fatalf("GetAppSessions: %v", appErr)
	}
	if len(sessions) != 1 || sessions[0].Title != "INV-0004" {
		t.Errorf("sessions = %+v, want the one titled INV-0004", sessions)
	}

	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"name": model.FieldAccessHidden}}}
	sessions, _, appErr = a.GetAppSessions(context.Background(), "app1", "ws1", model.User{ID: "u1"}, 50, 0, 0, 0)
	if appErr != nil {
		t.Fatalf("GetAppSessions: %v", appErr)
	}
	if len(sessions) != 1 || sessions[0].Title != "" {
		t.Errorf("sessions = %+v, want no title where the Name is hidden", sessions)
	}
}

// What the app works out, a calculation or a section's total, is shown in its
// submissions even when the fill page hides it; another hidden field is not.
func TestSubmissions_ShowWhatTheAppWorksOutEvenWhenHidden(t *testing.T) {
	product := map[string]any{"name": "PRODUCT", "args": []any{map[string]any{"type": "field", "value": "qty"}, map[string]any{"type": "field", "value": "price"}}}
	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", Name: "Order", TableID: "t-order", SectionType: "form",
			Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
				{HeaderName: "price", Label: "Price", Visible: false, FieldType: "decimal"},
				{HeaderName: "total", Label: "Total", Visible: false, FieldType: "calculations", Formula: product},
				{HeaderName: "net", Label: "Net", Visible: false, FieldType: "decimal"},
			},
		}, {ID: "sec-x", Name: "Lines", TableID: "t-x", SectionType: "repeating"}}, TableRules: []model.WorkspaceTableRules{
			{TableID: "t-order", Rules: model.TableRules{Totals: []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-x", SourceField: "x", Op: "SUM"}}}},
			{TableID: "t-x", LinesOfTableID: "t-order", LinesLinkField: "order"},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"}},
		rows:        map[string]map[string]interface{}{"order-1": {"id": "order-1", "qty": int64(2), "price": "3.50", "net": "7.00"}},
	}
	a := exportAppTestApp(ws)

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("export: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(records[0][3:], ","); got != "Order: Qty,Order: Total,Order: Net" {
		t.Errorf("columns = %s, want Qty, the hidden Total and the hidden Net, not the hidden Price", got)
	}
	if got := strings.Join(records[1][3:], ","); got != "2,7.00,7.00" {
		t.Errorf("cells = %s", got)
	}

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("detail: %+v", appErr)
	}
	shown := map[string]bool{}
	for _, f := range detail.Sections[0].Headers {
		shown[f.HeaderName] = f.Visible
	}
	if !shown["qty"] || shown["price"] || !shown["total"] || !shown["net"] {
		t.Errorf("shown in the detail = %v, want qty, total and net", shown)
	}
}

// A value fetched from a picked record, as a line's VAT rate from its item, is
// part of the record, so its submissions show it even when the fill page hides
// it to keep the lines table narrow.
func TestSubmissions_ShowAHiddenFetchedValue(t *testing.T) {
	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", Name: "Line", TableID: "t-line", SectionType: "form",
			Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
				{HeaderName: "vat_rate", Label: "VAT %", Visible: false, FieldType: "decimal"},
				{HeaderName: "note", Label: "Note", Visible: false, FieldType: "text"},
			},
		}}, TableRules: []model.WorkspaceTableRules{
			{TableID: "t-line", Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "vat_rate", LinkField: "item", Col: "vat"}}}},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "line-1"}},
		rows:        map[string]map[string]interface{}{"line-1": {"id": "line-1", "qty": int64(2), "vat_rate": "21.00", "note": "x"}},
	}
	a := exportAppTestApp(ws)

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("export: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(records[0][3:], ","); got != "Line: Qty,Line: VAT %" {
		t.Errorf("columns = %s, want Qty and the hidden fetched VAT %%, not the hidden Note", got)
	}
	if got := strings.Join(records[1][3:], ","); got != "2,21.00" {
		t.Errorf("cells = %s", got)
	}

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("detail: %+v", appErr)
	}
	shown := map[string]bool{}
	for _, f := range detail.Sections[0].Headers {
		shown[f.HeaderName] = f.Visible
	}
	if !shown["qty"] || !shown["vat_rate"] || shown["note"] {
		t.Errorf("shown in the detail = %v, want qty and vat_rate", shown)
	}
}

func (f *fakeAppExportStore) GetAppLinePairs(context.Context, string) ([]model.AppLinePair, error) {
	return nil, nil
}

// rollupExportStore gives each row the rollup values the grid shows: the
// lookup of its product's price and the count of its lines.
type rollupExportStore struct {
	*fakeAppExportStore
}

func (rollupExportStore) GetRollupValues(_ context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	out := make([]model.RollupValues, len(q.Rollups))
	for i, r := range q.Rollups {
		out[i] = model.RollupValues{Values: map[string]string{"line-1": "4.25"}}
		if r.Op == "COUNT" {
			out[i] = model.RollupValues{Values: map[string]string{"line-1": "2"}, Numeric: true}
		}
	}

	return out, nil
}

// A submission shows its rollups and lookups as the grid does, and the
// calculations over them, not blanks and zeros.
func TestASubmissionShowsItsLookupsAndRollupsAndWhatReadsThem(t *testing.T) {
	rollup := func(op, source string) map[string]any {
		return map[string]any{"type": "rollup", "name": "ROLLUP", "args": []any{
			map[string]any{"type": "table", "value": "t-products"}, map[string]any{"type": "link", "value": "product"},
			map[string]any{"type": "source", "value": source}, map[string]any{"type": "op", "value": op},
		}}
	}
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "qty", Label: "Qty", Visible: true, FieldType: "number"},
		{HeaderName: "unit", Label: "Unit price", Visible: true, FieldType: "calculations", Formula: rollup("LOOKUP", "price")},
		{HeaderName: "amount", Label: "Amount", Visible: true, FieldType: "calculations", Formula: map[string]any{"type": "expression", "source": "[qty] * [unit]"}},
		{HeaderName: "count", Label: "Count", Visible: true, FieldType: "calculations", Formula: rollup("COUNT", "")},
		{HeaderName: "tenfold", Label: "Tenfold", Visible: true, FieldType: "calculations", Formula: map[string]any{"type": "expression", "source": "[count] * 10"}},
	}

	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", Name: "Line", TableID: "t-lines", SectionType: "form", Fields: fields},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "line-1"}},
		rows:        map[string]map[string]interface{}{"line-1": {"id": "line-1", "qty": int64(3)}},
	}
	a := exportAppTestApp(ws)
	a.Store.Workspace = rollupExportStore{ws}

	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("detail: %+v", appErr)
	}

	task := detail.Sections[0].Tasks[0]
	if task["unit"] != "4.25" || task["amount"] != "12.75" || task["count"] != "2" || task["tenfold"] != "20" {
		t.Errorf("detail = unit %v, amount %v, count %v, tenfold %v; want 4.25, 12.75, 2 and 20", task["unit"], task["amount"], task["count"], task["tenfold"])
	}
}

func (f *fakeAppExportStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return nil, nil
}

func TestExportAppSessionsCSV_NamesAFieldWithoutALabelAfterItsTableField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", Name: "Invoices", TableID: "t-inv", SectionType: "form",
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "c_notes", DisplayName: "Notes", Visible: true},
					{HeaderName: "c_ship", Label: "Ship to", DisplayName: "Ship address", Visible: true},
				},
			},
		},
	}
	ws := &fakeAppExportStore{app: app}
	a := exportAppTestApp(ws)

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}

	header := records[0][3:]
	want := []string{"Invoices: Notes", "Invoices: Ship to"}
	if !slices.Equal(header, want) {
		t.Errorf("header = %q, want %q", header, want)
	}
}

// A master link names its table as the app page's picker lists it; a table
// the viewer may not see, or one deleted, prints nothing, never its id.
func TestSubmissions_NameTheTableAMasterLinkPicks(t *testing.T) {
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "shown", Label: "Shown", Visible: true, FieldType: "master link"},
		{HeaderName: "hidden", Label: "Hidden", Visible: true, FieldType: "master link"},
		{HeaderName: "gone", Label: "Gone", Visible: true, FieldType: "master link"},
		{HeaderName: "unnamed", Label: "Unnamed", Visible: true, FieldType: "master link"},
	}
	ws := &fakeAppExportStore{
		app: &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", Name: "Order", WorkspaceID: "ws1", TableID: "t-order", SectionType: "form", Fields: fields},
		}},
		sessions:    []model.WorkspaceAppSession{{ID: "sess1", AppID: "app1"}},
		submissions: []model.WorkspaceAppSubmission{{ID: "sub1", SessionID: "sess1", SectionID: "sec-form", TaskID: "order-1"}},
		linkTables: []model.FormLinkTable{
			{ID: "t-cust", Name: "pZSx_t1", DisplayName: "Customers"},
			{ID: "t-secret", Name: "pZSx_t2", DisplayName: "Salaries"},
			{ID: "t-plain", Name: "pZSx_Items"},
		},
	}
	reset := func() {
		ws.rows = map[string]map[string]interface{}{"order-1": {
			"id": "order-1", "shown": "t-cust", "hidden": "t-secret", "gone": "t-deleted", "unnamed": []byte("t-plain"),
		}}
	}
	a := exportAppTestApp(ws)
	a.WorkspaceRoles = fixedRoles{hiddenTablesAccess{hidden: map[string]bool{"t-secret": true}}}

	reset()
	records := exportSingleOrderRecords(t, a)
	want := []string{"Customers", "", "", "Items"}
	if got := records[1][len(records[1])-4:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("CSV cells = %q, want %q", got, want)
	}

	reset()
	detail, appErr := a.GetSessionDetail(context.Background(), "sess1", "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("GetSessionDetail: %v", appErr)
	}
	row := detail.Sections[0].Tasks[0]
	wantRow := map[string]model.LinkedItem{
		"shown":   {ID: "t-cust", Name: "Customers"},
		"hidden":  {ID: "t-secret", Restricted: true},
		"gone":    {ID: "t-deleted", Restricted: true},
		"unnamed": {ID: "t-plain", Name: "Items"},
	}
	for field, want := range wantRow {
		if got := row[field]; got != want {
			t.Errorf("%s = %#v, want %#v", field, got, want)
		}
	}
}

func exportSingleOrderRecords(t *testing.T, a *App) [][]string {
	t.Helper()

	data, appErr := exportAppCSV(a, model.User{ID: "u1"}, 0, 0, "UTC", "")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}

	return records
}

// A person the server could not find, a deleted user, prints nothing rather
// than their id.
func TestExportAppSessionsCSV_LeavesOutAPersonNotFound(t *testing.T) {
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "rep", Label: "Rep", Visible: true, FieldType: "default_assignee"},
		{HeaderName: "by", Label: "By", Visible: true, FieldType: "user"},
		{HeaderName: "owner", Label: "Owner", Visible: true, FieldType: "assignee"},
	}

	records := exportSingleOrder(t, fields, map[string]any{
		"id":    "order-1",
		"rep":   map[string]any{"id": "u2", "name": "Anna", "lastname": "Berzina"},
		"by":    "0123456789abcdefghijklmnop",
		"owner": []byte("0123456789abcdefghijklmnop"),
	})

	want := []string{"Anna Berzina", "", ""}
	if got := records[1][len(records[1])-3:]; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("cells = %q, want %q", got, want)
	}
}
