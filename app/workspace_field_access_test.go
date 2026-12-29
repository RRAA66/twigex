// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type fieldAccessRoles struct {
	openAccess
	restricted map[string]string
}

func (f fieldAccessRoles) RestrictedFields(string) map[string]string                 { return f.restricted }
func (f fieldAccessRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return f }

func TestGridRefusesChangesToLimitedFields(t *testing.T) {
	a, ws := taskWriteApp()
	a.WorkspaceRoles = fieldAccessRoles{restricted: map[string]string{"priority": "read_only", "status": "hidden"}}
	ctx := context.Background()

	_, appErr := a.UpdateWorkspaceTask(ctx, "ws", "t-a", "task-1", "priority", "high", workspaceAdmin, "", false)
	if appErr == nil || appErr.ID != "workspace.field_not_editable" || ws.writes != 0 {
		t.Errorf("editing a read-only field: %v after %d writes, want field_not_editable and no write", appErr, ws.writes)
	}

	_, appErr = a.CreateWorkspaceTask(ctx, "ws", "t-a", "New task", "", "", model.NewTaskFields{Status: "todo"}, workspaceAdmin, "")
	if appErr == nil || appErr.ID != "workspace.field_not_editable" || ws.writes != 0 {
		t.Errorf("a new task setting a hidden field: %v after %d writes, want field_not_editable and no write", appErr, ws.writes)
	}
}

func TestSubmitPublicApp_LimitedFieldIsNeitherTakenNorRequired(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "discount", Visible: true, Required: true},
				{HeaderName: "notes", Visible: true},
			},
		}},
	}
	fake := &fakeAppSubmitStore{app: app}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = fieldAccessRoles{restricted: map[string]string{"discount": "read_only"}}

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"discount": "50", "notes": "hi"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("got %+v, want the submission accepted: a read-only field is not required of the submitter", appErr)
	}
	if len(fake.rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(fake.rows))
	}
	if _, set := fake.rows[0]["discount"]; set {
		t.Errorf("discount was written from the submission, want it left out")
	}
	if fake.rows[0]["notes"] != "hi" {
		t.Errorf("notes = %v, want the editable field kept", fake.rows[0]["notes"])
	}
}

func TestRequireEditableField(t *testing.T) {
	a, _ := taskWriteApp()
	a.WorkspaceRoles = fieldAccessRoles{restricted: map[string]string{"cost": "hidden"}}

	if appErr := a.requireEditableField(workspaceAdmin, "ws", "t-a", "cost"); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("hidden field: %v, want 403", appErr)
	}
	if appErr := a.requireEditableField(workspaceAdmin, "ws", "t-a", "name"); appErr != nil {
		t.Errorf("unlimited field: %v, want allowed", appErr)
	}
}

func TestWithoutHiddenFiltersDropsConditionsAndSorts(t *testing.T) {
	hidden := map[string]bool{"cost": true}
	got := withoutHiddenFilters(model.FilterPayload{
		FlatFilters: []model.Filter{{Field: "cost", Operator: "is", Value: "5"}, {Field: "name", Operator: "is", Value: "x"}},
		Groups:      []model.FilterGroup{{Filters: []model.Filter{{Field: "cost", Operator: "is", Value: "5"}}}},
		Sort:        []model.SortParam{{Field: "cost"}, {Field: "name"}},
	}, hidden)

	if len(got.FlatFilters) != 1 || got.FlatFilters[0].Field != "name" {
		t.Errorf("flat filters = %+v, want only name", got.FlatFilters)
	}
	if len(got.Groups) != 1 || len(got.Groups[0].Filters) != 0 {
		t.Errorf("groups = %+v, want the cost condition gone", got.Groups)
	}
	if len(got.Sort) != 1 || got.Sort[0].Field != "name" {
		t.Errorf("sort = %+v, want only name", got.Sort)
	}
}

func TestHiddenValuesAndHeadersAreLeftOut(t *testing.T) {
	hidden := map[string]bool{"cost": true}
	rows := []map[string]interface{}{{"id": "1", "name": "A", "cost": 5}}
	headers := []model.WorkspaceHeaders{{Name: "name"}, {Name: "cost"}}

	stripHiddenValues(rows, hidden)
	if _, still := rows[0]["cost"]; still || rows[0]["name"] != "A" {
		t.Errorf("row = %v, want cost removed and name kept", rows[0])
	}
	if got := withoutHiddenHeaders(headers, hidden); len(got) != 1 || got[0].Name != "name" {
		t.Errorf("headers = %+v, want only name", got)
	}
}

func TestUsableSectionFields(t *testing.T) {
	fields := []model.WorkspaceAppSectionField{{HeaderName: "cost"}, {HeaderName: "discount"}, {HeaderName: "notes"}}
	restricted := map[string]string{"cost": "hidden", "discount": "read_only"}

	names := func(fs []model.WorkspaceAppSectionField) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.HeaderName)
		}
		return out
	}

	got := usableSectionFields(fields, restricted)
	if names := names(got); len(names) != 2 || names[0] != "discount" || names[1] != "notes" {
		t.Fatalf("keeps %v, want discount and notes", names)
	}
	if !got[0].ReadOnly || got[1].ReadOnly {
		t.Errorf("read-only %v %v, want only discount read-only", got[0].ReadOnly, got[1].ReadOnly)
	}
}

func TestKanbanGroupedByAHiddenFieldIsRefused(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}
	a, ws := assignedOnlyApp(nil)
	ws.viewTable = "t-mine"
	a.WorkspaceRoles = fieldAccessRoles{restricted: map[string]string{"status": "hidden"}}

	_, appErr := a.GetKanbanData(context.Background(), "ws-a", "t-mine", "v-kanban", "", "", 50, model.FilterPayload{}, anna)
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("got %v, want 403 for a board grouped by a hidden field", appErr)
	}
}

type filterProbeStore struct {
	*fakeAssignedOnlyStore
	filtered []string
	sortSQL  string
}

func (f *filterProbeStore) BuildFilterSQLInline(filters model.FilterPayload, _ []model.WorkspaceHeaders, _ *time.Location, _ map[string]string) model.SQLFilter {
	for _, c := range filters.FlatFilters {
		f.filtered = append(f.filtered, c.Field)
	}
	return model.SQLFilter{SQL: "1 = 1"}
}

func (f *filterProbeStore) TaskOrParentMatches(context.Context, string, string, model.SQLFilter) (bool, error) {
	return true, nil
}

func (f *filterProbeStore) GetBranchPosition(_ context.Context, _, _ string, _, _ model.SQLFilter, sortSQL string) (int, error) {
	f.sortSQL = sortSQL
	return 1, nil
}

// Whether a task is shown, or where it falls, under a filter or sort on a
// field the user may not see would tell them the field's value.
func TestTaskLookupsIgnoreHiddenFields(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}
	a, ws := assignedOnlyApp(nil)
	probe := &filterProbeStore{fakeAssignedOnlyStore: ws}
	a.Store.Workspace = probe
	a.WorkspaceRoles = fieldAccessRoles{restricted: map[string]string{"cost": "hidden"}}
	filters := model.FilterPayload{
		Timezone:    "UTC",
		FlatFilters: []model.Filter{{Field: "cost", Operator: "is", Value: "5"}},
		Sort:        []model.SortParam{{Field: "cost"}},
	}

	if _, appErr := a.TaskShownByFilter(context.Background(), "ws-a", "t-mine", "own", filters, anna); appErr != nil {
		t.Fatalf("TaskShownByFilter: %v", appErr)
	}
	if _, appErr := a.GetTaskPageNumber(context.Background(), "ws-a", "t-mine", "own", 50, filters, anna); appErr != nil {
		t.Fatalf("GetTaskPageNumber: %v", appErr)
	}
	if len(probe.filtered) != 0 {
		t.Errorf("filtered on %v, want the hidden field left out", probe.filtered)
	}
	if strings.Contains(probe.sortSQL, "cost") {
		t.Errorf("sorted by %q, want the hidden field left out", probe.sortSQL)
	}
}

type statusMoveRoles struct {
	openAccess
	moves []model.StatusMove
}

func (s statusMoveRoles) StatusMoves(string) ([]model.StatusMove, bool)             { return s.moves, true }
func (s statusMoveRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return s }

func TestStatusMoveAllowed(t *testing.T) {
	a, _ := taskWriteApp()
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{
		{FromStatus: "draft", ToStatus: "submitted"},
		{FromStatus: "", ToStatus: "draft"},
		{FromStatus: "submitted", ToStatus: "approved", LocksRow: true},
	}}

	cases := []struct {
		from, to      string
		allowed, lock bool
	}{
		{"draft", "submitted", true, false},
		{"submitted", "approved", true, true},
		{"draft", "approved", false, false},
		{"", "draft", true, false},
		{"approved", "draft", true, false},
		{"approved", "approved", true, false},
	}
	for _, c := range cases {
		allowed, lock := a.statusMoveAllowed(workspaceAdmin, "ws", "t-a", c.from, c.to)
		if allowed != c.allowed || lock != c.lock {
			t.Errorf("%q → %q: got %v, %v; want %v, %v", c.from, c.to, allowed, lock, c.allowed, c.lock)
		}
	}
}

func TestANewTaskStartsOnlyInAStatusTheRoleMayReach(t *testing.T) {
	a, ws := taskWriteApp()
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{FromStatus: "", ToStatus: "todo"}}}

	_, appErr := a.CreateWorkspaceTask(context.Background(), "ws", "t-a", "New task", "", "", model.NewTaskFields{Status: "high"}, workspaceAdmin, "")
	if appErr == nil || appErr.ID != "workspace.status_move_not_allowed" || ws.writes != 0 {
		t.Errorf("starting in a status the role cannot reach: %v after %d writes, want status_move_not_allowed", appErr, ws.writes)
	}
}

type lockOnCreateStore struct {
	*fakeTaskWriteStore
	locked bool
}

func (l *lockOnCreateStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) { return nil, nil }

func (l *lockOnCreateStore) CreateTask(_ context.Context, _, _, _, _, _, _ string, _ int64, _ map[string]any) (*map[string]interface{}, error) {
	return &map[string]interface{}{}, nil
}

func (l *lockOnCreateStore) LockRowFields(context.Context, string, string, string, []string) error {
	l.locked = true
	return nil
}

func (l *lockOnCreateStore) SyncTaskKanban(context.Context, string, string, string, map[string]string, map[string]interface{}) error {
	return errors.New("stop after the lock")
}

func TestATaskCreatedIntoALockingStatusIsLocked(t *testing.T) {
	a, ws := taskWriteApp()
	fake := &lockOnCreateStore{fakeTaskWriteStore: ws}
	a.Store.Workspace = fake
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{FromStatus: "", ToStatus: "todo", LocksRow: true}}}

	a.CreateWorkspaceTask(context.Background(), "ws", "t-a", "New task", "", "", model.NewTaskFields{Status: "todo"}, workspaceAdmin, "")
	if !fake.locked {
		t.Error("the row was not locked, want it locked on arriving in a status whose move locks it")
	}
}

type hiddenRowStore struct {
	*fakeTaskWriteStore
}

func (h *hiddenRowStore) savedRow() *map[string]interface{} {
	return &map[string]interface{}{"id": "task-1", "name": "Task", "cost": "900"}
}

func (h *hiddenRowStore) UpdateTaskTx(_ context.Context, _, _, _, _, _ string, _ interface{}, _, _, _ bool, _ model.RowWriteGuard, _ string) (*map[string]interface{}, error) {
	return h.savedRow(), nil
}

func (h *hiddenRowStore) CreateTask(_ context.Context, _, _, _, _, _, _ string, _ int64, _ map[string]any) (*map[string]interface{}, error) {
	return h.savedRow(), nil
}

func (h *hiddenRowStore) SyncTaskKanban(context.Context, string, string, string, map[string]string, map[string]interface{}) error {
	return nil
}

func (h *hiddenRowStore) GetMainViewByTableID(string, string) (string, error) { return "view-1", nil }

func (h *hiddenRowStore) GetMembers(string) ([]model.WorkspaceMember, error) { return nil, nil }

func TestTaskWritesLeaveHiddenValuesOutOfTheAnswer(t *testing.T) {
	a, ws := taskWriteApp()
	a.Store.Workspace = &hiddenRowStore{fakeTaskWriteStore: ws}
	a.Store.Activity = &fakeFormActivityStore{}
	a.Store.User = &fakeFormUserStore{}
	a.WorkspaceRoles = fieldAccessRoles{restricted: map[string]string{"cost": "hidden"}}
	ctx := context.Background()

	updated, appErr := a.UpdateWorkspaceTask(ctx, "ws", "t-a", "task-1", "name", "Renamed", workspaceAdmin, "", false)
	if appErr != nil {
		t.Fatalf("UpdateWorkspaceTask: %v", appErr)
	}
	if _, leaked := (*updated)["cost"]; leaked || (*updated)["name"] != "Task" {
		t.Errorf("update answered %v, want the row without the hidden cost", *updated)
	}

	created, appErr := a.CreateWorkspaceTask(ctx, "ws", "t-a", "New task", "", "", model.NewTaskFields{}, workspaceAdmin, "")
	if appErr != nil {
		t.Fatalf("CreateWorkspaceTask: %v", appErr)
	}
	if _, leaked := (*created)["cost"]; leaked || (*created)["name"] != "Task" {
		t.Errorf("create answered %v, want the row without the hidden cost", *created)
	}
}

func TestHeadersMarkTheFieldsTheRoleMayOnlyRead(t *testing.T) {
	headers := []model.WorkspaceHeaders{{Name: "name"}, {Name: "priority"}, {Name: "cost"}}

	marked := markReadOnlyHeaders(headers, map[string]string{"priority": model.FieldAccessReadOnly, "cost": model.FieldAccessHidden})

	got := map[string]bool{}
	for _, h := range marked {
		got[h.Name] = h.ReadOnly
	}
	if !got["priority"] || got["name"] || got["cost"] {
		t.Errorf("read-only marks %v, want only priority", got)
	}
	if headers[1].ReadOnly {
		t.Error("the headers passed in were changed, want them left as they are")
	}
}

type navTablesStore struct {
	store.WorkspaceStore
	columns []*sql.ColumnType
}

func (n navTablesStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return nil, nil
}

func (n navTablesStore) GetTableList(context.Context, string, string) ([]model.WorkspaceTable, error) {
	return []model.WorkspaceTable{{ID: "t1", Name: "ws_tasks"}}, nil
}

func (n navTablesStore) GetTableViewMetadata(string, string, []string) (map[string]*model.WorkspaceTableViewMetadata, error) {
	return map[string]*model.WorkspaceTableViewMetadata{"t1": {}}, nil
}

func (n navTablesStore) GetSharedViewIDsForUser(string, string) ([]string, error) { return nil, nil }

func (n navTablesStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return n.columns, nil
}

func (n navTablesStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{"priority": {Name: "priority"}, "cost": {Name: "cost"}}}, nil
}

func TestTheTableListMarksTheFieldsTheRoleMayOnlyRead(t *testing.T) {
	a := &App{Store: store.Store{Workspace: navTablesStore{columns: columnTypes(t, "name", "priority")}}}
	va := fieldAccessRoles{restricted: map[string]string{"priority": model.FieldAccessReadOnly}}

	tables, err := a.hydrateWorkspaceTables(context.Background(), "ws", "u1", nil, va, true, 0, 0)
	if err != nil {
		t.Fatalf("hydrate: %v", err)
	}

	got := map[string]bool{}
	for _, h := range tables[0].Headers {
		got[h.Name] = h.ReadOnly
	}
	if !got["priority"] || got["name"] {
		t.Errorf("read-only marks %v, want only priority", got)
	}
}

func TestTheTableListLeavesOutTheFieldsTheRoleMayNotSee(t *testing.T) {
	a := &App{Store: store.Store{Workspace: navTablesStore{columns: columnTypes(t, "name", "priority", "cost")}}}
	va := fieldAccessRoles{restricted: map[string]string{"cost": model.FieldAccessHidden}}

	tables, err := a.hydrateWorkspaceTables(context.Background(), "ws", "u1", nil, va, true, 0, 0)
	if err != nil {
		t.Fatalf("hydrate: %v", err)
	}

	var names []string
	for _, h := range tables[0].Headers {
		names = append(names, h.Name)
	}
	if strings.Contains(strings.Join(names, ","), "cost") || !strings.Contains(strings.Join(names, ","), "priority") {
		t.Errorf("headers %v, want the hidden cost left out and the rest kept", names)
	}
}

type navViewsStore struct {
	navTablesStore
	order string
}

func (n navViewsStore) GetTableViewMetadata(string, string, []string) (map[string]*model.WorkspaceTableViewMetadata, error) {
	grid := model.WorkspaceView{ID: "v1", ViewType: "grid", IsPublic: true, TaskOrder: n.order}
	return map[string]*model.WorkspaceTableViewMetadata{"t1": {Views: []model.WorkspaceView{grid}, GridSettings: []model.WorkspaceView{grid}}}, nil
}

func TestTheTableListLeavesTheHiddenFieldsOutOfGridColumns(t *testing.T) {
	order := `[{"name":"name","display_name":"Name","width":"150","visible":true},` +
		`{"name":"cost","display_name":"Margin secret","width":"100","visible":true},` +
		`{"name":"headerOrder","value":["name","cost"]}]`
	a := &App{Store: store.Store{Workspace: navViewsStore{navTablesStore{columns: columnTypes(t, "name", "cost")}, order}}}

	for _, va := range []interfaces.WorkspaceAccess{fieldAccessRoles{restricted: map[string]string{"cost": model.FieldAccessHidden}}, openAccess{}} {
		tables, err := a.hydrateWorkspaceTables(context.Background(), "ws", "u1", nil, va, true, 0, 0)
		if err != nil {
			t.Fatalf("hydrate: %v", err)
		}

		_, hides := va.(fieldAccessRoles)
		for _, v := range append(tables[0].Views, tables[0].Options...) {
			leaks := strings.Contains(v.TaskOrder, "cost") || strings.Contains(v.TaskOrder, "Margin secret")
			if hides && (leaks || !strings.Contains(v.TaskOrder, `"name":"name"`)) {
				t.Errorf("grid columns %s, want the hidden cost left out and name kept", v.TaskOrder)
			}
			if !hides && v.TaskOrder != order {
				t.Errorf("grid columns %s, want them as stored when nothing is hidden", v.TaskOrder)
			}
		}
	}
}

type lockedTaskStore struct {
	*fakeAssignedOnlyStore
}

func (l lockedTaskStore) GetTableName(string) (string, error) { return "ws_tasks", nil }

func (l lockedTaskStore) GetTableRowByID(_, id string) (map[string]interface{}, error) {
	return map[string]interface{}{"id": id, "name": "Order"}, nil
}

func (l lockedTaskStore) GetLockedFieldsForRows(context.Context, string, []string) (map[string][]string, error) {
	return map[string][]string{"task-1": {"amount"}}, nil
}

func (l lockedTaskStore) ClosedDocumentRows(context.Context, string, []string) (map[string]string, error) {
	return nil, nil
}

func TestAnOpenedTaskNamesItsLockedFields(t *testing.T) {
	a, ws := assignedOnlyApp(nil)
	a.Store.Workspace = lockedTaskStore{ws}
	user := model.User{ID: "anna", Role: model.SystemUserRoleId}

	item, _, appErr := a.GetItemForTableByID(context.Background(), "ws-a", "t-open", "task-1", user)
	if appErr != nil {
		t.Fatalf("open: %v", appErr)
	}

	if got, _ := item["locked_fields"].([]string); !slices.Equal(got, []string{"amount"}) {
		t.Errorf("locked_fields = %v, want [amount]", item["locked_fields"])
	}
}

type lockOnMoveStore struct {
	*hiddenRowStore
	locked []string
}

func (l *lockOnMoveStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) { return nil, nil }

func (l *lockOnMoveStore) LockRowFields(context.Context, string, string, string, []string) error {
	l.locked = []string{"amount", "due_date"}
	return nil
}

func (l *lockOnMoveStore) GetLockedFieldsForRows(context.Context, string, []string) (map[string][]string, error) {
	return map[string][]string{"task-1": l.locked}, nil
}

func (l *lockOnMoveStore) ClosedDocumentRows(context.Context, string, []string) (map[string]string, error) {
	return nil, nil
}

func (l *lockOnMoveStore) GetTaskNameByID(string, string, string) (*string, error) {
	name := "Task"
	return &name, nil
}

func (l *lockOnMoveStore) GetTaskAssigneeID(string, string) (string, error) { return "", nil }

func (l *lockOnMoveStore) GetLinkedTableID(string, string) (string, error) { return "t-status", nil }

func (l *lockOnMoveStore) GetStatusNameByID(string, string) (string, error) { return "To do", nil }

// The grid that made a locking move shows the locks from the answer, not
// only after a reload.
func TestAStatusMoveThatLocksAnswersWithTheLocks(t *testing.T) {
	a, ws := taskWriteApp()
	fake := &lockOnMoveStore{hiddenRowStore: &hiddenRowStore{fakeTaskWriteStore: ws}}
	a.Store.Workspace = fake
	a.Store.Activity = &fakeFormActivityStore{}
	a.Store.User = &fakeFormUserStore{}
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{FromStatus: "", ToStatus: "todo", LocksRow: true}}}

	updated, appErr := a.UpdateWorkspaceTask(context.Background(), "ws", "t-a", "task-1", "status", "todo", workspaceAdmin, "", false)
	if appErr != nil {
		t.Fatalf("UpdateWorkspaceTask: %v", appErr)
	}
	if got, _ := (*updated)["locked_fields"].([]string); !slices.Equal(got, []string{"amount", "due_date"}) {
		t.Errorf("answer locked_fields = %v, want the row's new locks", (*updated)["locked_fields"])
	}
}
