// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type fakeChangeUserStore struct {
	store.UserStore
	users map[string]model.User
}

func (f fakeChangeUserStore) GetByIDs(ids []string) ([]model.User, error) {
	out := make([]model.User, 0, len(ids))
	for _, id := range ids {
		if u, ok := f.users[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

type fakeChangeWorkspaceStore struct {
	fakeAccessWorkspaceStore
	members map[string]bool
}

func (f *fakeChangeWorkspaceStore) IsMember(_, userID string) (bool, error) {
	return f.members[userID], nil
}

func (f *fakeChangeWorkspaceStore) GetMemberUserIDs(_ context.Context, _ string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if f.members[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// changeRoles hides tables from, makes them assigned-only for, or limits the
// records of, the users named in each map.
type changeRoles struct {
	hidden       map[string]bool
	assignedOnly map[string]bool
	limits       map[string]map[string][]string
	restricted   map[string]map[string]string
	hiddenTables map[string]map[string]bool
}

func (r changeRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	return changeAccess{roles: r, user: in.Roles}
}

type changeAccess struct {
	openAccess
	roles changeRoles
	user  []model.ProjectWorkspaceRole
}

func (a changeAccess) name() string {
	if len(a.user) == 0 {
		return ""
	}
	return a.user[0].DisplayName
}

func (a changeAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	if a.roles.hidden[a.name()] {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(tables), func(t model.WorkspaceTable) bool { return a.roles.hiddenTables[a.name()][t.ID] })
}

func (a changeAccess) RestrictedFields(string) map[string]string { return a.roles.restricted[a.name()] }

func (a changeAccess) RowScopes(string) []model.RowScope {
	if a.roles.assignedOnly[a.name()] {
		return []model.RowScope{{OwnerColumn: "assignee"}}
	}
	if limits := a.roles.limits[a.name()]; limits != nil {
		return []model.RowScope{{RecordLimits: limits}}
	}
	return nil
}

// perUserRoleStore gives each user a role whose display name is their id, so
// changeAccess can tell them apart.
type perUserRoleStore struct {
	*fakeChangeWorkspaceStore
}

func (s perUserRoleStore) GetUserByUserID(userID, _ string) (*model.WorkspaceMember, error) {
	return &model.WorkspaceMember{Role: "role-" + userID}, nil
}

func (s perUserRoleStore) GetRoleNamesForUsers(_ context.Context, _ string, userIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(userIDs))
	for _, id := range userIDs {
		out[id] = []string{"role-" + id}
	}
	return out, nil
}

func (s perUserRoleStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	out := make([]model.ProjectWorkspaceRole, 0, len(names))
	for _, n := range names {
		role := model.ProjectWorkspaceRole{Name: n, DisplayName: n[len("role-"):]}
		if role.DisplayName == workspaceAdmin.ID {
			role.Permissions = model.MakeDefaultProjectWorkspaceRoles()[model.ProjectWorkspaceAdminRoleID].Permissions
		}
		out = append(out, role)
	}
	return out, nil
}

func changeApp(connected []string, roles changeRoles) (*App, map[string]*Client) {
	users := map[string]model.User{
		"admin":    workspaceAdmin,
		"member":   {ID: "member", Role: model.SystemUserRoleId},
		"hidden":   {ID: "hidden", Role: model.SystemUserRoleId},
		"assigned": {ID: "assigned", Role: model.SystemUserRoleId},
		"outsider": {ID: "outsider", Role: model.SystemUserRoleId},
	}
	ws := &fakeChangeWorkspaceStore{members: map[string]bool{"admin": true, "member": true, "hidden": true, "assigned": true}}
	hub := &Hub{clients: map[*Client]bool{}}
	clients := map[string]*Client{}
	for _, id := range connected {
		c := &Client{hub: hub, user: id, send: make(chan []byte, 4)}
		hub.clients[c] = true
		clients[id] = c
	}
	a := readAccessApp(&fakeReadAccessStore{})
	a.Store = store.Store{Workspace: perUserRoleStore{ws}, User: fakeChangeUserStore{users: users}}
	a.Server.NotificationHub = hub
	a.WorkspaceRoles = roles
	return a, clients
}

func received(c *Client) map[string]any {
	select {
	case msg := <-c.send:
		var event model.WebsocketEvent
		_ = json.Unmarshal(msg, &event)
		return event.Data
	default:
		return nil
	}
}

type fakeTaskRowStore struct {
	perUserRoleStore
	singleSelect map[string]bool
	rows         map[string]map[string]interface{}
	locked       map[string][]string
}

func (f fakeTaskRowStore) GetLockedFieldsForRows(context.Context, string, []string) (map[string][]string, error) {
	return f.locked, nil
}

func (f fakeTaskRowStore) ClosedDocumentRows(context.Context, string, []string) (map[string]string, error) {
	return nil, nil
}

func (f fakeTaskRowStore) GetRollupParents(context.Context, string, []string) (map[string][]string, error) {
	return nil, nil
}

func (f fakeTaskRowStore) GetTableMeta(tableID string) (string, bool, error) {
	return "tbl_" + tableID, f.singleSelect[tableID], nil
}

func (f fakeTaskRowStore) GetTableRowByID(_, itemID string) (map[string]interface{}, error) {
	return f.rows[itemID], nil
}

func (f fakeTaskRowStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, nil
}

func TestPublishTaskRowSendsTasksAndOptionsToTheRightPeople(t *testing.T) {
	everyone := []string{"member", "assigned"}
	roles := changeRoles{assignedOnly: map[string]bool{"assigned": true}}

	for _, tc := range []struct {
		name         string
		table        string
		singleSelect bool
		wantAssigned bool
		wantKey      string
	}{
		{"task in a task table", "t-tasks", false, false, "task"},
		{"option in a status table", "t-status", true, true, "row"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, clients := changeApp(everyone, roles)
			ws := a.Store.Workspace.(perUserRoleStore)
			a.Store.Workspace = fakeTaskRowStore{
				perUserRoleStore: ws,
				singleSelect:     map[string]bool{tc.table: tc.singleSelect},
				rows:             map[string]map[string]interface{}{"row-1": {"id": "row-1", "assignee": "member", "name": "Row"}},
			}
			a.publishTaskRow(context.Background(), "task_updated", "ws-a", tc.table, "row-1")

			data := received(clients["member"])
			if data == nil {
				t.Fatal("member received nothing")
			}
			if row, _ := data[tc.wantKey].(map[string]any); row["id"] != "row-1" {
				t.Errorf("member data = %v, want the row under %q", data, tc.wantKey)
			}
			if got := received(clients["assigned"]) != nil; got != tc.wantAssigned {
				t.Errorf("assigned-only user received = %v, want %v", got, tc.wantAssigned)
			}
		})
	}
}

// A row locked by a status move or an app shows its locks in every open
// grid at once, not after a reload.
func TestPublishTaskRowCarriesTheRowsLocks(t *testing.T) {
	a, clients := changeApp([]string{"member"}, changeRoles{})
	ws := a.Store.Workspace.(perUserRoleStore)
	a.Store.Workspace = fakeTaskRowStore{
		perUserRoleStore: ws,
		rows:             map[string]map[string]interface{}{"row-1": {"id": "row-1", "name": "Row"}},
		locked:           map[string][]string{"row-1": {"amount", "due_date"}},
	}
	a.publishTaskRow(context.Background(), "task_updated", "ws-a", "t-tasks", "row-1")

	data := received(clients["member"])
	row, _ := data["task"].(map[string]any)
	if got, _ := json.Marshal(row["locked_fields"]); string(got) != `["amount","due_date"]` {
		t.Errorf("locked_fields = %s, want [amount due_date]", got)
	}
}

// fakeScopedTaskStore cannot run SQL, so RowsMatching answers from a fixed set
// of the task ids every limited user sees.
type fakeScopedTaskStore struct {
	fakeTaskRowStore
	visible map[string]bool
}

func (fakeScopedTaskStore) GetTableName(tableID string) (string, error) { return "tbl_" + tableID, nil }

func (fakeScopedTaskStore) IsTableSingleSelect(string) (bool, error) { return false, nil }

func (f fakeScopedTaskStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if f.visible[id] {
			out[id] = true
		}
	}
	return out, nil
}

func scopedChangeApp(connected []string, roles changeRoles, visible map[string]bool) (*App, map[string]*Client) {
	a, clients := changeApp(connected, roles)
	a.Store.Workspace = fakeScopedTaskStore{
		fakeTaskRowStore: fakeTaskRowStore{
			perUserRoleStore: a.Store.Workspace.(perUserRoleStore),
			rows:             map[string]map[string]interface{}{"row-1": {"id": "row-1", "assignee": "hidden"}},
		},
		visible: visible,
	}
	return a, clients
}

func receivedKinds(t *testing.T, c *Client) []any {
	t.Helper()
	var out []any
	for data := received(c); data != nil; data = received(c) {
		out = append(out, data["type"])
		if data["type"] == "task_unassigned" && data["task_id"] != "row-1" {
			t.Errorf("task_unassigned = %v, want task_id row-1", data)
		}
	}
	return out
}

// Each case has one limited user, as the fake store answers alike for all.
func TestATaskMovingBetweenWhatLimitedUsersSeeIsDroppedOrSent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		roles changeRoles
	}{
		{"assigned-only", changeRoles{assignedOnly: map[string]bool{"assigned": true}}},
		{"record limit", changeRoles{limits: map[string]map[string][]string{"assigned": {"t-tasks": {"row-1"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, clients := scopedChangeApp([]string{"member", "assigned"}, tc.roles, map[string]bool{})
			a.publishTaskUpdate(context.Background(), "ws-a", "t-tasks", "row-1", map[string]bool{"assigned": true})
			if got := receivedKinds(t, clients["assigned"]); !slices.Equal(got, []any{"task_unassigned"}) {
				t.Errorf("leaving: limited user received %v, want only task_unassigned", got)
			}
			if got := receivedKinds(t, clients["member"]); !slices.Equal(got, []any{"task_updated"}) {
				t.Errorf("leaving: member received %v, want task_updated", got)
			}

			a, clients = scopedChangeApp([]string{"assigned"}, tc.roles, map[string]bool{"row-1": true})
			a.Store.Workspace.(fakeScopedTaskStore).rows["row-1"]["assignee"] = "assigned"
			a.publishTaskUpdate(context.Background(), "ws-a", "t-tasks", "row-1", nil)
			if got := receivedKinds(t, clients["assigned"]); !slices.Equal(got, []any{"task_updated", "task_created"}) {
				t.Errorf("entering: limited user received %v, want task_updated and task_created", got)
			}
		})
	}
}

func TestATaskChangeOutsideARecordLimitIsNotSent(t *testing.T) {
	roles := changeRoles{limits: map[string]map[string][]string{"assigned": {"t-tasks": {"row-1"}}}}
	a, clients := scopedChangeApp([]string{"member", "assigned"}, roles, map[string]bool{"row-1": true})

	a.publishProjectChange(context.Background(), projectChange{kind: "task_updated", workspaceID: "ws-a", tableID: "t-tasks",
		task: map[string]any{"id": "row-2", "assignee": "assigned"}})

	if received(clients["assigned"]) != nil {
		t.Error("a user limited to row-1 was sent a change to row-2")
	}
	if received(clients["member"]) == nil {
		t.Error("member received nothing")
	}
}

func TestATaskChangeHidesLinksToRecordsOutsideALimit(t *testing.T) {
	roles := changeRoles{limits: map[string]map[string][]string{"assigned": {"t-linked": {"ok"}}}}
	a, clients := scopedChangeApp([]string{"assigned"}, roles, map[string]bool{"ok": true})

	a.publishProjectChange(context.Background(), projectChange{
		kind: "task_updated", workspaceID: "ws-a", tableID: "t-tasks",
		task:    map[string]any{"id": "task-1", "links": []model.LinkedItem{{ID: "ok", Name: "Allowed"}, {ID: "other", Name: "Not allowed"}}},
		headers: []model.WorkspaceHeaders{{Name: "links", LinkedID: "j", ParentTableID: "t-linked"}},
	})

	task, _ := received(clients["assigned"])["task"].(map[string]any)
	links, _ := task["links"].([]any)
	var names []any
	for _, link := range links {
		names = append(names, link.(map[string]any)["name"])
	}
	if !slices.Equal(names, []any{"Allowed", ""}) {
		t.Errorf("limited user saw links %v, want the record outside the limit unnamed", names)
	}
}

type fakeFieldDeleteStore struct {
	perUserRoleStore
}

func (fakeFieldDeleteStore) GetFieldParentInfo(string) (string, string, error) {
	return "field-in-other-table", "t-other", nil
}

func (fakeFieldDeleteStore) DeleteTableField(_ context.Context, _, _, _, _ string) error { return nil }

func (fakeFieldDeleteStore) GetRollupTables(context.Context, string) ([]string, error) {
	return nil, nil
}

func TestDeletingAFieldPublishesItsIDNotAnyRows(t *testing.T) {
	a, clients := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeFieldDeleteStore{a.Store.Workspace.(perUserRoleStore)}
	admin := workspaceAdmin

	if _, appErr := a.DeleteWorkspaceTableField(context.Background(), "ws-a", "t-a", "field-1", true, "", admin); appErr != nil {
		t.Fatalf("DeleteWorkspaceTableField: %v", appErr)
	}
	data := received(clients["member"])
	linked, _ := data["linked_data"].(map[string]any)
	if data["type"] != "DELETE_FIELD" || data["field_id"] != "field-1" || linked["parent_field_id"] != "field-in-other-table" || linked["table_id"] != "t-other" {
		t.Errorf("published %v", data)
	}
	if _, carriesRows := data["data"]; carriesRows {
		t.Errorf("the change carries data it should not: %v", data["data"])
	}
}

type fakeFieldReadersStore struct{ fakeFieldDeleteStore }

func (fakeFieldReadersStore) GetRollupTables(_ context.Context, tableID string) ([]string, error) {
	if tableID == "t-a" {
		return []string{"t-parent"}, nil
	}

	return nil, nil
}

func TestDeletingAFieldRefreshesTheTablesWhoseRollupsOrLookupsReadIt(t *testing.T) {
	a, clients := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeFieldReadersStore{fakeFieldDeleteStore{a.Store.Workspace.(perUserRoleStore)}}

	if _, appErr := a.DeleteWorkspaceTableField(context.Background(), "ws-a", "t-a", "field-1", false, "", workspaceAdmin); appErr != nil {
		t.Fatalf("DeleteWorkspaceTableField: %v", appErr)
	}

	var refreshed []any
	for data := received(clients["member"]); data != nil; data = received(clients["member"]) {
		if data["type"] == "stored_values_refreshed" {
			refreshed = append(refreshed, data["table_id"])
		}
	}

	if !slices.Contains(refreshed, any("t-parent")) {
		t.Errorf("refreshed tables %v, want t-parent whose rollup read the deleted field", refreshed)
	}
}

type fakeFormulaStore struct{ perUserRoleStore }

func (fakeFormulaStore) UpdateFieldFormula(context.Context, string, string, string, *model.FormulaSpec) error {
	return nil
}

func (fakeFormulaStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{}}, nil
}

// fakeRefreshStore holds a table whose c2 reads c1, and c3 neither, with a
// due date set from c2; it gives the rows in three batches.
type fakeRefreshStore struct {
	fakeFormulaStore
	fields [][]string
	after  []string
}

func (f *fakeRefreshStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
		"qty": {FieldType: "number"},
		"c1":  {FieldType: "calculations", Formula: expression("[qty] * 2")},
		"c2":  {FieldType: "calculations", Formula: expression("[c1] + 1")},
		"c3":  {FieldType: "calculations", Formula: expression("[qty] - 1")},
	}}, nil
}

func (f *fakeRefreshStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return []model.WorkspaceTableRules{{TableID: "t-a", Rules: model.TableRules{SetFields: []model.TableSetField{
		{Field: "due_date", Formula: *expression("[c2]")},
		{Field: "start_date", Formula: *expression("[c3]")},
	}}}}, nil
}

func (f *fakeRefreshStore) GetRollupTables(context.Context, string) ([]string, error) {
	return nil, nil
}

func (f *fakeRefreshStore) RefreshStoredValues(_ context.Context, _ string, fields []string, after string, _ int) (string, error) {
	f.fields = append(f.fields, fields)
	f.after = append(f.after, after)

	return map[string]string{"": "r500", "r500": "r1000"}[after], nil
}

func TestChangingAFormulaStoresTheValuesAgain(t *testing.T) {
	a, clients := changeApp([]string{"member"}, changeRoles{})
	ws := &fakeRefreshStore{fakeFormulaStore: fakeFormulaStore{a.Store.Workspace.(perUserRoleStore)}}
	a.Store.Workspace = ws

	if appErr := a.UpdateCalculationsField(context.Background(), "ws-a", "t-a", "c1", expression("[qty] * 3"), workspaceAdmin); appErr != nil {
		t.Fatalf("UpdateCalculationsField: %v", appErr)
	}

	if !slices.Equal(ws.after, []string{"", "r500", "r1000"}) {
		t.Errorf("batches after %q, want every row read once in order", ws.after)
	}

	for _, fields := range ws.fields {
		if !slices.Equal(fields, []string{"c1", "c2", "due_date"}) {
			t.Errorf("stored again %v, want c1, c2 and the due date, which read it", fields)
		}
	}

	received(clients["member"])
	if data := received(clients["member"]); data["type"] != "stored_values_refreshed" {
		t.Errorf("published %v once done, want stored_values_refreshed", data)
	}
}

func TestChangingAFormulaReachesThoseWhoSeeTheTable(t *testing.T) {
	a, clients := changeApp([]string{"member", "hidden"}, changeRoles{hidden: map[string]bool{"hidden": true}})
	a.Store.Workspace = fakeFormulaStore{a.Store.Workspace.(perUserRoleStore)}
	admin := workspaceAdmin

	formula := &model.FormulaSpec{Name: "MAX"}
	if appErr := a.UpdateCalculationsField(context.Background(), "ws-a", "t-a", "c1", formula, admin); appErr != nil {
		t.Fatalf("UpdateCalculationsField: %v", appErr)
	}

	data := received(clients["member"])
	if data["type"] != "field_formula_updated" || data["field_name"] != "c1" || data["formula"] == nil {
		t.Errorf("published %v", data)
	}

	if leaked := received(clients["hidden"]); leaked != nil {
		t.Errorf("someone who cannot see the table was sent %v", leaked)
	}
}

type fakeViewVisibilityStore struct {
	perUserRoleStore
	public map[string]bool
	shared map[string][]string
}

func (f fakeViewVisibilityStore) GetViewVisibility(_ context.Context, viewID string) (bool, string, error) {
	return f.public[viewID], "member", nil
}

func (f fakeViewVisibilityStore) GetViewSharedUserIDs(viewID string) ([]string, error) {
	return f.shared[viewID], nil
}

func (f fakeViewVisibilityStore) GetView(_ context.Context, viewID string) (*model.WorkspaceView, error) {
	return &model.WorkspaceView{ID: viewID, ViewType: "kanban", CreatedBy: "member"}, nil
}

func TestChangingWhoSeesAViewAddsOrRemovesItForThem(t *testing.T) {
	everyone := []string{"member", "assigned", "hidden"}
	ownerOnly := map[string]bool{"member": true}

	for _, tc := range []struct {
		name   string
		public bool
		shared []string
		before map[string]bool
		want   map[string]any
	}{
		{"shared with another member", false, []string{"assigned"}, ownerOnly, map[string]any{"member": "VIEW_VISIBILITY", "assigned": "VIEW_CREATED"}},
		{"share removed", false, nil, map[string]bool{"member": true, "assigned": true}, map[string]any{"member": "VIEW_VISIBILITY", "assigned": "DELETE_VIEW"}},
		{"made public", true, nil, ownerOnly, map[string]any{"member": "VIEW_VISIBILITY", "assigned": "VIEW_CREATED", "hidden": "VIEW_CREATED"}},
		{"made private", false, nil, nil, map[string]any{"member": "VIEW_VISIBILITY", "assigned": "DELETE_VIEW", "hidden": "DELETE_VIEW"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, clients := changeApp(everyone, changeRoles{})
			a.Store.Workspace = fakeViewVisibilityStore{a.Store.Workspace.(perUserRoleStore),
				map[string]bool{"v": tc.public}, map[string][]string{"v": tc.shared}}

			a.publishViewAccessChange(context.Background(), "ws-a", "t-a", "v", tc.before)

			for _, id := range everyone {
				data := received(clients[id])
				if got := data["type"]; got != tc.want[id] {
					t.Errorf("%s received %v, want %v", id, got, tc.want[id])
				}
				if data["type"] == "VIEW_VISIBILITY" {
					if data["view_id"] != "v" || data["is_public"] != tc.public {
						t.Errorf("%s got %v, want view v public=%v", id, data, tc.public)
					}
					continue
				}
				if data != nil && data["delete_id"] != "v" {
					if view, _ := data["data"].(map[string]any); view["id"] != "v" {
						t.Errorf("%s got %v, want view v", id, data)
					}
				}
			}
		})
	}
}

func TestPrivateViewsAndFiltersReachOnlyThoseWhoMaySeeThem(t *testing.T) {
	everyone := []string{"member", "assigned"}

	for _, tc := range []struct {
		name    string
		publish func(a *App)
		shared  bool
	}{
		{"private saved filter", func(a *App) {
			a.publishSavedFilter(context.Background(), "FILTER_CREATED", "ws-a", "t-a", "v-private", "s1", "f1", "Mine", model.FilterPayload{}, true, false, "member")
		}, false},
		{"public saved filter", func(a *App) {
			a.publishSavedFilter(context.Background(), "FILTER_CREATED", "ws-a", "t-a", "v-public", "s1", "f1", "Ours", model.FilterPayload{}, false, false, "member")
		}, true},
		{"private view", func(a *App) {
			a.publishKanbanColumns(context.Background(), "ws-a", "t-a", "v-private", "{}")
		}, false},
		{"public view", func(a *App) {
			a.publishKanbanColumns(context.Background(), "ws-a", "t-a", "v-public", "{}")
		}, true},
		{"private view shared with the other member", func(a *App) {
			a.publishKanbanColumns(context.Background(), "ws-a", "t-a", "v-shared", "{}")
		}, true},
		{"public filter on a private view", func(a *App) {
			a.publishSavedFilter(context.Background(), "FILTER_CREATED", "ws-a", "t-a", "v-private", "s1", "f1", "Ours", model.FilterPayload{}, false, false, "member")
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, clients := changeApp(everyone, changeRoles{})
			a.Store.Workspace = fakeViewVisibilityStore{a.Store.Workspace.(perUserRoleStore), map[string]bool{"v-public": true},
				map[string][]string{"v-shared": {"assigned"}}}
			tc.publish(a)

			if received(clients["member"]) == nil {
				t.Error("the owner received nothing")
			}
			if got := received(clients["assigned"]) != nil; got != tc.shared {
				t.Errorf("another member received = %v, want %v", got, tc.shared)
			}
		})
	}
}

type fakeRenameStore struct {
	perUserRoleStore
}

func (fakeRenameStore) UpdateTable(_, _, name string) (*string, error) { return &name, nil }

func (fakeRenameStore) UpdateFolder(_, _, _ string) (bool, error) { return true, nil }

func (fakeRenameStore) UpdateTableIcon(context.Context, string, string, string) error { return nil }

func TestTableChangesFollowTableVisibilityAndFolderChangesDoNot(t *testing.T) {
	everyone := []string{"member", "hidden"}
	roles := changeRoles{hidden: map[string]bool{"hidden": true}}
	admin := workspaceAdmin

	for _, tc := range []struct {
		name       string
		rename     func(a *App) *model.AppError
		kind       string
		wantHidden bool
	}{
		{"table rename", func(a *App) *model.AppError {
			_, err := a.UpdateWorkspaceTable(context.Background(), "ws-a", "t-a", "Renamed", admin)
			return err
		}, "UPDATE_TABLE_NAME", false},
		{"folder rename", func(a *App) *model.AppError {
			_, err := a.UpdateWorkspaceFolder(context.Background(), "ws-a", "folder-1", "Renamed", admin)
			return err
		}, "UPDATE_FOLDER_NAME", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, clients := changeApp(everyone, roles)
			a.Store.Workspace = fakeRenameStore{a.Store.Workspace.(perUserRoleStore)}
			if appErr := tc.rename(a); appErr != nil {
				t.Fatalf("rename: %v", appErr)
			}

			data := received(clients["member"])
			renamed, _ := data["data"].(map[string]any)
			if data["type"] != tc.kind || renamed["name"] != "Renamed" {
				t.Errorf("member got %v", data)
			}
			if got := received(clients["hidden"]) != nil; got != tc.wantHidden {
				t.Errorf("user who cannot see the table received = %v, want %v", got, tc.wantHidden)
			}
		})
	}
}

func TestProjectChangesReachOnlyThoseWhoMaySeeThem(t *testing.T) {
	everyone := []string{"admin", "member", "hidden", "assigned", "outsider"}
	roles := changeRoles{hidden: map[string]bool{"hidden": true}, assignedOnly: map[string]bool{"assigned": true}}

	for _, tc := range []struct {
		name string
		task map[string]any
		want map[string]bool
	}{
		{"change to someone else's task", map[string]any{"id": "t1", "assignee": "member"}, map[string]bool{"admin": true, "member": true}},
		{"change to the assigned-only user's task", map[string]any{"id": "t1", "assignee": "assigned"}, map[string]bool{"admin": true, "member": true, "assigned": true}},
		{"change that is not about one task", nil, map[string]bool{"admin": true, "member": true, "assigned": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, clients := changeApp(everyone, roles)
			ctx := WithOriginClient(context.Background(), "tab-1")
			a.publishProjectChange(ctx, projectChange{kind: "task_updated", workspaceID: "ws-a", tableID: "t-a", task: tc.task})

			for _, id := range everyone {
				data := received(clients[id])
				if got := data != nil; got != tc.want[id] {
					t.Errorf("%s received = %v, want %v", id, got, tc.want[id])
					continue
				}
				if data != nil && (data["type"] != "task_updated" || data["workspace_id"] != "ws-a" || data["table_id"] != "t-a" || data["origin_client_id"] != "tab-1") {
					t.Errorf("%s got %v", id, data)
				}
			}
		})
	}
}

type fakeLinkOwnersStore struct {
	perUserRoleStore
}

func (fakeLinkOwnersStore) GetTableName(tableID string) (string, error) {
	return "tbl_" + tableID, nil
}

func (fakeLinkOwnersStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

// RowsMatching answers for the assigned-only user, the one these tests limit.
func (fakeLinkOwnersStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	return matchingIDs(ids, "theirs"), nil
}

func TestATaskChangeHidesLinksAUserMayNotSee(t *testing.T) {
	a, clients := changeApp([]string{"member", "assigned"}, changeRoles{assignedOnly: map[string]bool{"assigned": true}})
	a.Store.Workspace = fakeLinkOwnersStore{a.Store.Workspace.(perUserRoleStore)}

	a.publishProjectChange(context.Background(), projectChange{
		kind:        "task_updated",
		workspaceID: "ws-a",
		tableID:     "t-tasks",
		task: map[string]any{
			"id":       "task-1",
			"assignee": "assigned",
			"links":    []model.LinkedItem{{ID: "theirs", Name: "Theirs"}, {ID: "others", Name: "Someone else's"}},
		},
		headers: []model.WorkspaceHeaders{{Name: "links", LinkedID: "j", ParentTableID: "t-linked"}},
	})

	names := func(data map[string]any) []any {
		task, _ := data["task"].(map[string]any)
		var out []any
		for _, link := range task["links"].([]any) {
			out = append(out, link.(map[string]any)["name"])
		}
		return out
	}
	if got := names(received(clients["member"])); !slices.Equal(got, []any{"Theirs", "Someone else's"}) {
		t.Errorf("member saw links %v, want both names", got)
	}
	if got := names(received(clients["assigned"])); !slices.Equal(got, []any{"Theirs", ""}) {
		t.Errorf("assigned-only user saw links %v, want only their own task named", got)
	}
}

func TestTableIconChangeReachesOnlyThoseWhoSeeTheTable(t *testing.T) {
	a, clients := changeApp([]string{"member", "hidden"}, changeRoles{hidden: map[string]bool{"hidden": true}})
	a.Store.Workspace = fakeRenameStore{a.Store.Workspace.(perUserRoleStore)}

	if appErr := a.UpdateTableIcon(context.Background(), "ws-a", "t-a", "StarIcon", workspaceAdmin); appErr != nil {
		t.Fatalf("UpdateTableIcon: %v", appErr)
	}

	data := received(clients["member"])
	changed, _ := data["data"].(map[string]any)
	if data["type"] != "UPDATE_TABLE_ICON" || changed["icon"] != "StarIcon" {
		t.Errorf("member got %v", data)
	}

	if received(clients["hidden"]) != nil {
		t.Error("a user who cannot see the table received the icon change")
	}
}

func TestUpdateTableIconRefusesAnUnknownIcon(t *testing.T) {
	a, _ := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeRenameStore{a.Store.Workspace.(perUserRoleStore)}

	appErr := a.UpdateTableIcon(context.Background(), "ws-a", "t-a", "NotAnIcon", workspaceAdmin)
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("got %v, want 400", appErr)
	}
}

func TestUpdateTableIconAsksWhatRenamingTheTableAsks(t *testing.T) {
	member := model.User{ID: "member", Role: model.SystemUserRoleId}

	for name, roles := range map[string]interfaces.WorkspaceRoles{"open": changeRoles{}, "no row actions": readOnlyRoles{}} {
		t.Run(name, func(t *testing.T) {
			a, _ := changeApp(nil, changeRoles{})
			a.WorkspaceRoles = roles
			a.Store.Workspace = fakeRenameStore{a.Store.Workspace.(perUserRoleStore)}

			_, renameErr := a.UpdateWorkspaceTable(context.Background(), "ws-a", "t-a", "Renamed", member)
			iconErr := a.UpdateTableIcon(context.Background(), "ws-a", "t-a", "StarIcon", member)

			if (renameErr == nil) != (iconErr == nil) {
				t.Errorf("rename %v, icon %v; want the same answer", renameErr, iconErr)
			}
		})
	}
}

func TestACardMoveSkipsThoseWhoMayNotSeeTheGroupingField(t *testing.T) {
	roles := changeRoles{restricted: map[string]map[string]string{"hidden": {"status": "hidden"}}}
	a, clients := changeApp([]string{"member", "hidden"}, roles)

	a.publishProjectChange(context.Background(), projectChange{kind: "KANBAN_CARD_MOVED", workspaceID: "ws-a", tableID: "t-a",
		task: map[string]any{"id": "t1"}, revealsField: "status", data: map[string]any{"column": "done"}})

	if received(clients["member"]) == nil {
		t.Error("member received nothing")
	}
	if leaked := received(clients["hidden"]); leaked != nil {
		t.Errorf("a user kept from the grouping field was sent %v", leaked)
	}
}

func TestAFormulaThatCannotWorkIsRefused(t *testing.T) {
	a, _ := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeFormulaStore{a.Store.Workspace.(perUserRoleStore)}

	for _, formula := range []*model.FormulaSpec{
		{},
		{Type: "expression"},
		{Type: "script", Source: "1"},
	} {
		appErr := a.UpdateCalculationsField(context.Background(), "ws-a", "t-a", "c1", formula, workspaceAdmin)
		if appErr == nil || appErr.ID != "workspace.field_formula_invalid" {
			t.Errorf("formula %+v: got %v, want workspace.field_formula_invalid", formula, appErr)
		}
	}
}

func TestAnExpressionThatCannotWorkIsRefusedWithWhatTheEditorSays(t *testing.T) {
	a, _ := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeFormulaStore{a.Store.Workspace.(perUserRoleStore)}

	for source, id := range map[string]string{
		"ROUND(1,":     "workspace.field_formula_ends_too_early",
		"FOO(1)":       "workspace.field_formula_unknown_function",
		"[nope] + 1":   "workspace.field_formula_unknown_field",
		"1 # 2":        "workspace.field_formula_invalid",
		"ROUND([name]": "workspace.field_formula_ends_too_early",
	} {
		formula := &model.FormulaSpec{Type: "expression", Source: source}
		appErr := a.UpdateCalculationsField(context.Background(), "ws-a", "t-a", "c1", formula, workspaceAdmin)
		if appErr == nil || appErr.ID != id || appErr.Status != http.StatusBadRequest {
			t.Errorf("%q: got %v, want %s", source, appErr, id)
		}
	}

	ok := &model.FormulaSpec{Type: "expression", Source: "ROUND([name], 2)"}
	if appErr := a.UpdateCalculationsField(context.Background(), "ws-a", "t-a", "c1", ok, workspaceAdmin); appErr != nil {
		t.Errorf("a good formula was refused: %v", appErr)
	}
}

type fakeRuledFieldDeleteStore struct{ fakeFieldDeleteStore }

func (fakeRuledFieldDeleteStore) DeleteTableField(_ context.Context, _, _, _, _ string) error {
	return fmt.Errorf("delete: %w", model.ErrFieldUsedByRules)
}

func TestDeletingAFieldATableRuleUsesIsAConflict(t *testing.T) {
	a, clients := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeRuledFieldDeleteStore{fakeFieldDeleteStore{a.Store.Workspace.(perUserRoleStore)}}

	_, appErr := a.DeleteWorkspaceTableField(context.Background(), "ws-a", "t-a", "field-1", false, "", workspaceAdmin)
	if appErr == nil || appErr.Status != http.StatusConflict || appErr.ID != "workspace.field_used_by_rules" {
		t.Fatalf("got %v, want 409 workspace.field_used_by_rules", appErr)
	}
	if data := received(clients["member"]); data != nil {
		t.Errorf("a refused delete was published: %v", data)
	}
}

type fakeMissingFieldDeleteStore struct{ fakeFieldDeleteStore }

func (fakeMissingFieldDeleteStore) DeleteTableField(_ context.Context, _, _, _, _ string) error {
	return model.ErrFieldNotFound
}

func TestDeletingAMissingFieldIsNotFound(t *testing.T) {
	a, _ := changeApp([]string{"member"}, changeRoles{})
	a.Store.Workspace = fakeMissingFieldDeleteStore{fakeFieldDeleteStore{a.Store.Workspace.(perUserRoleStore)}}

	_, appErr := a.DeleteWorkspaceTableField(context.Background(), "ws-a", "t-a", "nope", false, "", workspaceAdmin)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("got %v, want 404", appErr)
	}
}

func TestFieldMetadataEventsLeaveOutMembersWhoseRoleHidesTheField(t *testing.T) {
	a, clients := changeApp([]string{"member", "hidden"}, changeRoles{restricted: map[string]map[string]string{"hidden": {"c1": model.FieldAccessHidden}}})
	ws := &fakeRefreshStore{fakeFormulaStore: fakeFormulaStore{a.Store.Workspace.(perUserRoleStore)}}
	a.Store.Workspace = ws

	if appErr := a.UpdateCalculationsField(context.Background(), "ws-a", "t-a", "c1", expression("[qty] * 3"), workspaceAdmin); appErr != nil {
		t.Fatalf("UpdateCalculationsField: %v", appErr)
	}

	var kinds []any
	for data := received(clients["hidden"]); data != nil; data = received(clients["hidden"]) {
		kinds = append(kinds, data["type"])
		if fields, _ := data["fields"].([]any); slices.Contains(fields, any("c1")) {
			t.Errorf("%v names the hidden field c1: %v", data["type"], fields)
		}
	}

	if slices.Contains(kinds, any("field_formula_updated")) {
		t.Errorf("hidden member was sent the formula of c1: %v", kinds)
	}

	if !slices.Contains(kinds, any("stored_values_refreshed")) {
		t.Errorf("hidden member got %v, want stored_values_refreshed for the other fields", kinds)
	}

	if data := received(clients["member"]); data["type"] != "field_formula_updated" {
		t.Errorf("member got %v, want the formula change", data)
	}
}

func TestRenamingAViewReachesOnlyThoseWhoSeeIt(t *testing.T) {
	a, clients := changeApp([]string{"member", "assigned", "hidden"}, changeRoles{})
	a.Store.Workspace = fakeViewVisibilityStore{a.Store.Workspace.(perUserRoleStore),
		map[string]bool{"v": false}, map[string][]string{"v": {"assigned"}}}

	a.publishViewRenamed(context.Background(), "ws-a", "t-a", "v", "grid", "Sprint board")

	for _, id := range []string{"member", "assigned"} {
		data := received(clients[id])
		if data["type"] != "VIEW_RENAMED" || data["view_id"] != "v" || data["name"] != "Sprint board" {
			t.Errorf("%s received %v, want VIEW_RENAMED of v to Sprint board", id, data)
		}
	}

	if leaked := received(clients["hidden"]); leaked != nil {
		t.Errorf("someone who cannot see the view was sent %v", leaked)
	}
}

type fakeOptionTableStore struct {
	fakeTaskRowStore
}

func (fakeOptionTableStore) GetOptionTableField(_ context.Context, tableID string) (string, string, error) {
	if tableID == "t-status" {
		return "t-tasks", "c1", nil
	}
	return "", "", nil
}

func TestOptionRowChangesFollowTheVisibleTableAndFieldTheOptionBelongsTo(t *testing.T) {
	a, clients := changeApp([]string{"member", "hidden"}, changeRoles{
		hiddenTables: map[string]map[string]bool{"member": {"t-status": true}, "hidden": {"t-status": true}},
		restricted:   map[string]map[string]string{"hidden": {"c1": model.FieldAccessHidden}},
	})
	ws := a.Store.Workspace.(perUserRoleStore)
	a.Store.Workspace = fakeOptionTableStore{fakeTaskRowStore{
		perUserRoleStore: ws,
		singleSelect:     map[string]bool{"t-status": true},
		rows:             map[string]map[string]interface{}{"o1": {"id": "o1", "name": "Urgent"}},
	}}

	a.publishTaskRow(context.Background(), "task_updated", "ws-a", "t-status", "o1")

	if data := received(clients["member"]); data == nil {
		t.Error("member who sees the table and field of the option got no rename")
	}

	if data := received(clients["hidden"]); data != nil {
		t.Errorf("member whose role hides the field got %v", data)
	}
}

// sharedRoleStore gives every member the same role, and counts the reads
// that working out who hears of a change makes.
type sharedRoleStore struct {
	fakeScopedTaskStore
	reads map[string]int
}

func (s sharedRoleStore) GetRoleNamesForUsers(_ context.Context, _ string, userIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(userIDs))
	for _, id := range userIDs {
		out[id] = []string{"role-clerk"}
	}
	return out, nil
}

func (s sharedRoleStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	s.reads["rules"]++
	return nil, nil
}

func (s sharedRoleStore) RowsMatching(ctx context.Context, tableName string, ids []string, scope model.SQLFilter) (map[string]bool, error) {
	s.reads["rows"]++
	return s.fakeScopedTaskStore.RowsMatching(ctx, tableName, ids, scope)
}

// Members who hold the same role see a change alike, so the reads it takes do
// not grow with how many of them are online.
func TestATaskChangeReadsAsMuchForManyMembersOfARoleAsForOne(t *testing.T) {
	readsFor := func(online int) map[string]int {
		users := map[string]model.User{}
		members := map[string]bool{}
		hub := &Hub{clients: map[*Client]bool{}}
		var clients []*Client
		for i := range online {
			id := fmt.Sprintf("clerk-%d", i)
			users[id] = model.User{ID: id, Role: model.SystemUserRoleId}
			members[id] = true
			c := &Client{hub: hub, user: id, send: make(chan []byte, 4)}
			hub.clients[c] = true
			clients = append(clients, c)
		}

		reads := map[string]int{}
		a := readAccessApp(&fakeReadAccessStore{})
		a.Store = store.Store{User: fakeChangeUserStore{users: users}, Workspace: sharedRoleStore{
			fakeScopedTaskStore: fakeScopedTaskStore{
				fakeTaskRowStore: fakeTaskRowStore{
					perUserRoleStore: perUserRoleStore{&fakeChangeWorkspaceStore{members: members}},
					rows:             map[string]map[string]interface{}{"row-1": {"id": "row-1", "name": "Row"}},
				},
				visible: map[string]bool{"row-1": true},
			},
			reads: reads,
		}}
		a.Server.NotificationHub = hub
		a.WorkspaceRoles = changeRoles{limits: map[string]map[string][]string{"clerk": {"t-tasks": {"row-1"}}}}

		a.publishTaskRow(context.Background(), "task_updated", "ws-a", "t-tasks", "row-1")

		for _, c := range clients {
			if received(c) == nil {
				t.Errorf("%s of %d online received nothing", c.user, online)
			}
		}

		return reads
	}

	one, many := readsFor(1), readsFor(20)
	for _, kind := range []string{"rules", "rows"} {
		if many[kind] != one[kind] {
			t.Errorf("%s reads with 20 members online = %d, with one = %d", kind, many[kind], one[kind])
		}
	}
}

// gatedRoles holds every member's access until the gate opens.
type gatedRoles struct {
	changeRoles
	gate chan struct{}
}

func (g gatedRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	<-g.gate
	return g.changeRoles.Resolve(in)
}

// A write does not wait while its change is worked out for every online
// member, and the changes still reach them in the order they were saved.
func TestChangesAreSentAfterTheWritesReturnInTheOrderTheyWereSaved(t *testing.T) {
	gate := make(chan struct{})
	a, clients := changeApp([]string{"member"}, changeRoles{})
	a.WorkspaceRoles = gatedRoles{gate: gate}
	a.publishes = newPublishQueue()

	returned := make(chan struct{})
	go func() {
		for i := range 3 {
			a.publishProjectChange(context.Background(), projectChange{kind: fmt.Sprintf("change-%d", i), workspaceID: "ws-a", tableID: "t-tasks"})
		}

		close(returned)
	}()

	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the writes waited for their changes to be worked out for the members")
	}

	if data := received(clients["member"]); data != nil {
		t.Errorf("member got %v before it was worked out who may hear of it", data)
	}

	close(gate)
	a.publishes.wait()

	for i := range 3 {
		data := received(clients["member"])
		if want := fmt.Sprintf("change-%d", i); data == nil || data["type"] != want {
			t.Errorf("change %d heard = %v, want %s", i, data, want)
		}
	}
}

func (f *fakeRefreshStore) GetTableName(tableID string) (string, error) { return "t_" + tableID, nil }

func (f *fakeRefreshStore) EnsureTypedColumns(context.Context, string, []string) error { return nil }
