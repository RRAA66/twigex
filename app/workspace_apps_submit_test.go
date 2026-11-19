// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type fakeAppSubmitStore struct {
	store.WorkspaceStore
	app              *model.WorkspaceApp
	workspaceMembers map[string]bool
	appMembers       map[string]int
	rows             []map[string]interface{}
	// Workspaces the user is not a member of, whatever workspaceMembers says.
	outsideWorkspaces map[string]bool
	headerMeta        *model.TableHeaderMeta
	options           []string
	tableWorkspaces   map[string]string
	// Rows of a linked table, by id, for fetch-from.
	records map[string]map[string]interface{}
}

func (f *fakeAppSubmitStore) GetTableRowsFiltered(_ context.Context, _ string, filter model.SQLFilter) ([]map[string]interface{}, error) {
	if len(filter.Args) == 0 {
		return nil, nil
	}

	id, _ := filter.Args[0].(string)
	if row, ok := f.records[id]; ok {
		return []map[string]interface{}{row}, nil
	}

	return nil, nil
}

func (f *fakeAppSubmitStore) GetTableName(tableID string) (string, error) {
	return tableID, nil
}

// Reached by publishTaskRow after an insert; GetTableColumnTypes errors
// below, so loadTaskRow only needs to get this far.
func (f *fakeAppSubmitStore) GetTableMeta(tableID string) (string, bool, error) {
	return tableID, false, nil
}

func (f *fakeAppSubmitStore) GetTableRowByID(tableName, taskID string) (map[string]interface{}, error) {
	for _, row := range f.rows {
		if row["_table"] == tableName && row["_id"] == taskID {
			return row, nil
		}
	}
	return nil, nil
}

// Erroring skips the row hydration these tests don't exercise.
func (f *fakeAppSubmitStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("not implemented in test fake")
}

// Reached asynchronously by the creator notification in every test.
func (f *fakeAppSubmitStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetUserByUserID(userID, workspaceID string) (*model.WorkspaceMember, error) {
	if f.workspaceMembers != nil && !f.workspaceMembers[userID] || f.outsideWorkspaces[workspaceID] {
		return nil, nil
	}
	// The workspace's id is a role name too, for tests telling workspaces
	// apart.
	return &model.WorkspaceMember{Role: "member " + workspaceID}, nil
}

func (f *fakeAppSubmitStore) GetGroupRolesForUser(string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	roles := make([]model.ProjectWorkspaceRole, 0, len(names))
	for _, name := range names {
		permissions := model.MakeDefaultProjectWorkspaceRoles()[model.ProjectWorkspaceUserRoleID].Permissions
		roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name, Permissions: permissions})
	}
	return roles, nil
}

func (f *fakeAppSubmitStore) GetTableWorkspaceID(_ context.Context, tableID string) (string, error) {
	if ws, ok := f.tableWorkspaces[tableID]; ok {
		return ws, nil
	}
	for _, sec := range f.app.Sections {
		if sec.TableID == tableID && sec.WorkspaceID != "" {
			return sec.WorkspaceID, nil
		}
	}
	return f.app.WorkspaceID, nil
}

func (f *fakeAppSubmitStore) GetAllTablesBasic(string) ([]model.WorkspaceTable, error) {
	var tables []model.WorkspaceTable
	for _, sec := range f.app.Sections {
		tables = append(tables, model.WorkspaceTable{ID: sec.TableID})
	}
	return tables, nil
}

func (f *fakeAppSubmitStore) UserHasAnyGroupAccess(string, string) (bool, error) {
	return false, nil
}

// A nil workspaceMembers makes every user a workspace member, for the tests
// that are not about who may open the app.
func (f *fakeAppSubmitStore) IsMember(workspaceID string, userID string) (bool, error) {
	if f.outsideWorkspaces[workspaceID] {
		return false, nil
	}
	if f.workspaceMembers == nil {
		return true, nil
	}
	return f.workspaceMembers[userID], nil
}

func (f *fakeAppSubmitStore) IsAppMember(_ context.Context, _ string, userID string) (bool, bool, int, error) {
	level, ok := f.appMembers[userID]
	return ok, false, level, nil
}

type fakeAuthCounter struct {
	store.AuthStore
	counts map[string]int64
}

func (f *fakeAuthCounter) Incr(key string, _ time.Duration) (int64, error) {
	if f.counts == nil {
		f.counts = map[string]int64{}
	}
	f.counts[key]++
	return f.counts[key], nil
}

func (f *fakeAuthCounter) Delete(string) error { return nil }

// Serves the notifications a submission sends, with no users to find here.
type fakeAppSubmitUserStore struct {
	store.UserStore
}

func (fakeAppSubmitUserStore) GetByIDs([]string) ([]model.User, error) {
	return nil, nil
}

func (fakeAppSubmitUserStore) Get(string) (*model.User, error) {
	return nil, nil
}

func newSubmitAppTestApp(ws *fakeAppSubmitStore, auth *fakeAuthCounter) *App {
	return &App{
		Store: store.Store{Workspace: ws, Auth: auth, User: fakeAppSubmitUserStore{}, Activity: &fakeFormActivityStore{}},
		ConfigStore: config.ConfigStore{
			Config: &model.ServerConfig{
				SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)},
			},
		},
	}
}

// json.Unmarshal does not fold "triggerField" onto "trigger_field", so a
// camelCase payload would silently drop the rule.
func TestVisibilityRule_JSONRoundTrip(t *testing.T) {
	t.Run("legacy single-condition shape", func(t *testing.T) {
		raw := `{"trigger_field":"status","operator":"equals","value":"approved"}`
		var rule model.AppVisibilityRule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if rule.TriggerField != "status" || rule.Operator != "equals" || rule.Value != "approved" {
			t.Errorf("got %+v, want trigger_field/operator/value populated from snake_case JSON", rule)
		}
	})

	t.Run("multi-condition shape", func(t *testing.T) {
		raw := `{"combinator":"or","conditions":[
			{"trigger_field":"status","operator":"equals","value":"approved"},
			{"trigger_field":"status","operator":"equals","value":"rejected"}
		]}`
		var rule model.AppVisibilityRule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if rule.Combinator != "or" || len(rule.Conditions) != 2 {
			t.Fatalf("got %+v, want combinator=or and 2 conditions", rule)
		}
		if rule.Conditions[0].TriggerField != "status" || rule.Conditions[1].Value != "rejected" {
			t.Errorf("condition fields not populated correctly: %+v", rule.Conditions)
		}
	})

	t.Run("a camelCase payload silently loses the field", func(t *testing.T) {
		raw := `{"triggerField":"status","operator":"equals","value":"approved"}`
		var rule model.AppVisibilityRule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if rule.TriggerField != "" {
			t.Fatalf("expected camelCase \"triggerField\" to NOT bind to the trigger_field tag (got %q) — "+
				"if this starts failing, Go's json matching changed and the frontend's snake_case "+
				"requirement may have relaxed; re-check before changing anything on the frontend side", rule.TriggerField)
		}
	})
}

func TestEnforceAppAccessAndLevel(t *testing.T) {
	user := &model.User{ID: "u1"}
	cases := []struct {
		name        string
		user        *model.User
		isWSMember  bool
		isAppMember bool
		appLevel    int
		wantLevel   int
		wantErrID   string
		wantStatus  int
	}{
		{name: "anonymous", wantErrID: "workspace.forbidden", wantStatus: http.StatusUnauthorized},
		{name: "logged-in outsider", user: user, wantErrID: "workspace.forbidden", wantStatus: http.StatusForbidden},
		{name: "workspace member not on the app list", user: user, isWSMember: true, wantLevel: 0},
		{name: "workspace member with elevated app level", user: user, isWSMember: true, isAppMember: true, appLevel: 5, wantLevel: 5},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ws := &fakeAppSubmitStore{workspaceMembers: map[string]bool{}, appMembers: map[string]int{}}
			if c.isWSMember {
				ws.workspaceMembers[user.ID] = true
			}
			if c.isAppMember {
				ws.appMembers[user.ID] = c.appLevel
			}
			a := newSubmitAppTestApp(ws, &fakeAuthCounter{})
			app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}

			level, appErr := a.enforceAppAccessAndLevel(context.Background(), app, c.user)
			if c.wantErrID != "" {
				if appErr == nil {
					t.Fatalf("expected error %q, got none (level=%d)", c.wantErrID, level)
				}
				if appErr.ID != c.wantErrID || appErr.Status != c.wantStatus {
					t.Errorf("got %q/%d, want %q/%d", appErr.ID, appErr.Status, c.wantErrID, c.wantStatus)
				}
				return
			}
			if appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if level != c.wantLevel {
				t.Errorf("got level %d, want %d", level, c.wantLevel)
			}
		})
	}
}

type restrictedFieldsAccess struct {
	openAccess
	fields map[string]string
}

func (r restrictedFieldsAccess) RestrictedFields(string) map[string]string { return r.fields }

func (f *fakeAppSubmitStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

func (f *fakeAppSubmitStore) GetTableHeaderMeta(string) (*model.TableHeaderMeta, error) {
	if f.headerMeta != nil {
		return f.headerMeta, nil
	}
	return &model.TableHeaderMeta{}, nil
}

func (f *fakeAppSubmitStore) GetSingleSelectOptions(_ context.Context, _ string, ids []string) (map[string]*model.TaskOrderField, error) {
	found := map[string]*model.TaskOrderField{}
	for _, id := range ids {
		if slices.Contains(f.options, id) {
			found[id] = &model.TaskOrderField{ID: id}
		}
	}
	return found, nil
}

func (f *fakeAppSubmitStore) GetMemberUserIDs(_ context.Context, _ string, ids []string) ([]string, error) {
	var members []string
	for _, id := range ids {
		if f.workspaceMembers == nil || f.workspaceMembers[id] {
			members = append(members, id)
		}
	}
	return members, nil
}

func (f *fakeAppSubmitStore) GetMainViewByTableID(string, string) (string, error) {
	return "view-1", nil
}
