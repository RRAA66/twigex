// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

var testAppUser = &model.User{ID: "u1"}

type linkCall struct {
	tableID, taskID, field string
	add                    []string
}

type fakeAppSubmitStore struct {
	store.WorkspaceStore
	app              *model.WorkspaceApp
	appByTokenErr    error
	workspaceMembers map[string]bool
	appMembers       map[string]int
	mainScopes       []model.AppSessionScope
	rows             []map[string]interface{}
	submissions      []*model.WorkspaceAppSubmission
	linkCalls        []linkCall
	insertErrTable   string
	sessions         []*model.WorkspaceAppSession
	attachments      []model.WorkspaceAttachment
	appPerms         []model.AppPermission
	// Workspaces the user is not a member of, whatever workspaceMembers says.
	outsideWorkspaces map[string]bool
	linkedRowsAccess  []model.SQLFilter
	linkTables        []model.FormLinkTable
	autoNumber        int64
	headerMeta        *model.TableHeaderMeta
	options           []string
	optionNames       map[string]string
	tableWorkspaces   map[string]string
	// Rows of a linked table, by id, for fetch-from.
	records map[string]map[string]interface{}
	// The fields each written row locks, by row id.
	locks map[string][]string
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

// Writes all of a submission or, for insertErrTable, none of it, as the
// store's transaction does.
func (f *fakeAppSubmitStore) CreateAppSession(_ context.Context, write model.AppSessionWrite) error {
	for _, row := range write.Rows {
		if row.TableName == f.insertErrTable {
			return errors.New("insert failed")
		}
	}

	for _, row := range write.Rows {
		if row.AutoNumber != nil {
			f.autoNumber++
			row.Values[row.AutoNumber.Field] = row.AutoNumber.Format(f.autoNumber)
			if row.AutoNumber.Name {
				row.Values["name"] = row.AutoNumber.Format(f.autoNumber)
			}
		}

		stored := map[string]interface{}{"_table": row.TableName, "_id": row.ID}
		for k, v := range row.Values {
			stored[k] = v
		}
		f.rows = append(f.rows, stored)
		if f.locks == nil {
			f.locks = map[string][]string{}
		}
		f.locks[row.ID] = row.LockFields

		for field, ids := range row.Links {
			f.linkCalls = append(f.linkCalls, linkCall{tableID: row.TableID, taskID: row.ID, field: field, add: ids})
		}
		f.attachments = append(f.attachments, row.Attachments...)
	}

	for i := range write.Submissions {
		f.submissions = append(f.submissions, &write.Submissions[i])
	}
	f.sessions = append(f.sessions, &write.Session)

	return nil
}

func (f *fakeAppSubmitStore) GetAppByToken(context.Context, string) (*model.WorkspaceApp, error) {
	if f.appByTokenErr != nil {
		return nil, f.appByTokenErr
	}
	if f.app == nil {
		return nil, nil
	}
	app := *f.app
	app.Sections = slices.Clone(f.app.Sections)
	return &app, nil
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

func (f *fakeAppSubmitStore) GetAppSectionRow(_ context.Context, _, id string) (map[string]interface{}, error) {
	return map[string]interface{}{"id": id}, nil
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

func (f *fakeAppSubmitStore) GetAppPermissionsForRoles(context.Context, []string, string) ([]model.AppPermission, error) {
	return f.appPerms, nil
}

func (f *fakeAppSubmitStore) GetAppSessionsBySubmitter(_ context.Context, _, userID string, _ int, visible []model.AppSessionScope) ([]model.WorkspaceAppSession, error) {
	f.mainScopes = visible
	var mine []model.WorkspaceAppSession
	for _, session := range f.sessions {
		if session.SubmittedBy == userID {
			mine = append(mine, *session)
		}
	}
	return mine, nil
}

func (f *fakeAppSubmitStore) GetAppSessionSubmitter(_ context.Context, sessionID, _ string, visible []model.AppSessionScope) (string, error) {
	f.mainScopes = visible
	for _, session := range f.sessions {
		if session.ID == sessionID {
			return session.SubmittedBy, nil
		}
	}
	return "", nil
}

func (f *fakeAppSubmitStore) GetAppLinkTables(context.Context, string) ([]model.FormLinkTable, error) {
	return f.linkTables, nil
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

func (f *fakeAppSubmitStore) IsAppMember(_ context.Context, _ string, userID string) (bool, int, error) {
	level, ok := f.appMembers[userID]
	return ok, level, nil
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

func TestSubmitPublicApp_CreateDisabledSection(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: false},
		},
	}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "x"}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil {
		t.Fatal("expected an error for a section with AllowCreate false")
	}
	if appErr.ID != "workspace.app_submit_create_disabled" || appErr.Status != http.StatusForbidden {
		t.Errorf("got %q/%d, want workspace.app_submit_create_disabled/%d", appErr.ID, appErr.Status, http.StatusForbidden)
	}
}

func TestSubmitPublicApp_RestrictedSectionWritesNothing(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{ID: "sec-lines", AppID: "app1", TableID: "t-line", SectionType: "repeating", AllowCreate: true, PermLevel: 1},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "x"}},
			{SectionID: "sec-lines", TableID: "t-line", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "y"}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil || appErr.ID != "workspace.app_submit_invalid" {
		t.Fatalf("got %v, want workspace.app_submit_invalid", appErr)
	}
	if len(fake.rows) != 0 {
		t.Errorf("expected no row to be created, got %d", len(fake.rows))
	}
}

func TestSubmitPublicApp_HoneypotFilledIsSilentlyDropped(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Honeypot: "I am a bot",
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "x"}},
		},
	}
	sessionID, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr != nil {
		t.Fatalf("expected no error (fake success) for a filled honeypot, got %v", appErr)
	}
	if sessionID == "" || len(fake.sessions) != 0 {
		t.Errorf("answered %q with %d sessions, want a made-up id and none stored", sessionID, len(fake.sessions))
	}
	if len(fake.rows) != 0 {
		t.Errorf("expected no row to be created, got %d", len(fake.rows))
	}
}

func TestSubmitPublicApp_NumbersTheRowWhenAutoNumberIsSet(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			AutoNumberEnabled: true, AutoNumberField: "number", AutoNumberPrefix: "INV-", AutoNumberPadding: 4,
			Fields: []model.WorkspaceAppSectionField{
				{HeaderName: "number", Visible: true},
				{HeaderName: "amount", Visible: true},
			},
		}},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}, autoNumber: 6}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{
		SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1",
		Fields: map[string]interface{}{"amount": "10", "number": "typed by hand"},
	}}}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("SubmitPublicApp: %v", appErr)
	}

	if len(ws.rows) != 1 || ws.rows[0]["number"] != "INV-0007" || ws.rows[0]["name"] != "INV-0007" {
		t.Errorf("want the row numbered INV-0007 and named after it, got %v", ws.rows)
	}
}

func TestSubmitPublicApp_RequiredFieldMissing(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "amount", Visible: true, Required: true},
				},
			},
		},
	}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil {
		t.Fatal("expected an error for a missing required field")
	}
	if appErr.ID != "workspace.app_submit_required_field" || appErr.Status != http.StatusBadRequest {
		t.Errorf("got %q/%d, want workspace.app_submit_required_field/%d", appErr.ID, appErr.Status, http.StatusBadRequest)
	}
}

func TestVisibilityRuleMet(t *testing.T) {
	cases := []struct {
		name   string
		rule   *model.AppVisibilityRule
		fields map[string]interface{}
		want   bool
	}{
		{name: "nil rule always holds", rule: nil, fields: map[string]interface{}{}, want: true},
		{
			name: "equals, matches", want: true,
			rule:   &model.AppVisibilityRule{TriggerField: "status", Operator: "equals", Value: "approved"},
			fields: map[string]interface{}{"status": "approved"},
		},
		{
			name: "equals, does not match", want: false,
			rule:   &model.AppVisibilityRule{TriggerField: "status", Operator: "equals", Value: "approved"},
			fields: map[string]interface{}{"status": "pending"},
		},
		{
			name: "not_equals, holds when different", want: true,
			rule:   &model.AppVisibilityRule{TriggerField: "status", Operator: "not_equals", Value: "approved"},
			fields: map[string]interface{}{"status": "pending"},
		},
		{
			name: "contains", want: true,
			rule:   &model.AppVisibilityRule{TriggerField: "notes", Operator: "contains", Value: "urgent"},
			fields: map[string]interface{}{"notes": "this is urgent, please review"},
		},
		{
			name: "is_empty, holds for missing field", want: true,
			rule:   &model.AppVisibilityRule{TriggerField: "notes", Operator: "is_empty"},
			fields: map[string]interface{}{},
		},
		{
			name: "is_empty, fails when present", want: false,
			rule:   &model.AppVisibilityRule{TriggerField: "notes", Operator: "is_empty"},
			fields: map[string]interface{}{"notes": "x"},
		},
		{
			name: "is_not_empty, holds when present", want: true,
			rule:   &model.AppVisibilityRule{TriggerField: "notes", Operator: "is_not_empty"},
			fields: map[string]interface{}{"notes": "x"},
		},
		{
			name: "unknown operator defaults to true", want: true,
			rule:   &model.AppVisibilityRule{TriggerField: "status", Operator: "bogus", Value: "x"},
			fields: map[string]interface{}{"status": "y"},
		},
		{
			name: "AND, all conditions hold", want: true,
			rule: &model.AppVisibilityRule{Combinator: "and", Conditions: []model.VisibilityCondition{
				{TriggerField: "status", Operator: "equals", Value: "approved"},
				{TriggerField: "amount", Operator: "is_not_empty"},
			}},
			fields: map[string]interface{}{"status": "approved", "amount": "100"},
		},
		{
			name: "AND, one condition fails", want: false,
			rule: &model.AppVisibilityRule{Combinator: "and", Conditions: []model.VisibilityCondition{
				{TriggerField: "status", Operator: "equals", Value: "approved"},
				{TriggerField: "amount", Operator: "is_not_empty"},
			}},
			fields: map[string]interface{}{"status": "approved", "amount": ""},
		},
		{
			name: "OR, one condition holds", want: true,
			rule: &model.AppVisibilityRule{Combinator: "or", Conditions: []model.VisibilityCondition{
				{TriggerField: "status", Operator: "equals", Value: "approved"},
				{TriggerField: "status", Operator: "equals", Value: "rejected"},
			}},
			fields: map[string]interface{}{"status": "rejected"},
		},
		{
			name: "OR, no condition holds", want: false,
			rule: &model.AppVisibilityRule{Combinator: "or", Conditions: []model.VisibilityCondition{
				{TriggerField: "status", Operator: "equals", Value: "approved"},
				{TriggerField: "status", Operator: "equals", Value: "rejected"},
			}},
			fields: map[string]interface{}{"status": "pending"},
		},
		{
			name: "empty combinator on a multi-condition rule defaults to AND", want: false,
			rule: &model.AppVisibilityRule{Conditions: []model.VisibilityCondition{
				{TriggerField: "status", Operator: "equals", Value: "approved"},
				{TriggerField: "amount", Operator: "is_not_empty"},
			}},
			fields: map[string]interface{}{"status": "approved", "amount": ""},
		},
		{
			name: "non-empty Conditions takes priority over the legacy single fields", want: true,
			rule: &model.AppVisibilityRule{
				TriggerField: "status", Operator: "equals", Value: "never-matches",
				Conditions: []model.VisibilityCondition{{TriggerField: "amount", Operator: "is_not_empty"}},
			},
			fields: map[string]interface{}{"amount": "100"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := visibilityRuleMet(c.rule, c.fields); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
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

func TestSubmitPublicApp_ConditionallyRequiredField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "status", Visible: true},
					{
						HeaderName: "rejection_reason", Visible: true, Required: true,
						VisibilityRule: &model.AppVisibilityRule{
							TriggerField: "status", Operator: "equals", Value: "rejected",
						},
					},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	t.Run("not required when the condition is false", func(t *testing.T) {
		req := model.AppSubmitRequest{
			Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"status": "approved"}},
			},
		}
		if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}
	})

	t.Run("required and enforced when the condition is true", func(t *testing.T) {
		req := model.AppSubmitRequest{
			Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"status": "rejected"}},
			},
		}
		_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
		if appErr == nil || appErr.ID != "workspace.app_submit_required_field" {
			t.Fatalf("expected workspace.app_submit_required_field, got %+v", appErr)
		}
	})

	t.Run("a client cannot bypass by lying about the trigger field in a separate request", func(t *testing.T) {
		// Proves the check is a real gate, not always-pass or always-fail.
		req := model.AppSubmitRequest{
			Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{
					"status": "rejected", "rejection_reason": "missing documents",
				}},
			},
		}
		if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}
	})
}

func TestSubmitPublicApp_ParentTaskIDLinking(t *testing.T) {
	oneFormSection := []model.WorkspaceAppSection{
		{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
		{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
	}
	twoFormSections := []model.WorkspaceAppSection{
		{ID: "sec-form-1", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
		{ID: "sec-form-2", AppID: "app1", TableID: "t-customer", SectionType: "form", AllowCreate: true},
		{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
	}

	t.Run("single form section sets the repeating row's parent", func(t *testing.T) {
		app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: oneFormSection}
		ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
		a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

		req := model.AppSubmitRequest{
			Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
				{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
			},
		}
		if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}

		var formTaskID, repeatingParent string
		for _, sub := range ws.submissions {
			switch sub.SectionID {
			case "sec-form":
				formTaskID = sub.TaskID
			case "sec-rep":
				repeatingParent = sub.ParentTaskID
			}
		}
		if formTaskID == "" {
			t.Fatal("form section row was never inserted")
		}
		if repeatingParent != formTaskID {
			t.Errorf("repeating row's ParentTaskID = %q, want the form row's task id %q", repeatingParent, formTaskID)
		}
	})

	t.Run("two form sections leave the repeating row's parent empty", func(t *testing.T) {
		app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", Sections: twoFormSections}
		ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
		a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

		req := model.AppSubmitRequest{
			Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form-1", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
				{SectionID: "sec-form-2", TableID: "t-customer", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Cust 1"}},
				{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
			},
		}
		if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}

		for _, sub := range ws.submissions {
			if sub.SectionID == "sec-rep" && sub.ParentTaskID != "" {
				t.Errorf("ambiguous parent (2 form sections): ParentTaskID should stay empty, got %q", sub.ParentTaskID)
			}
		}
	})
}

// The client cannot send this link: the parent row is created by the same
// request.
func TestSubmitPublicApp_AutoLinksRepeatingRowToParent(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "order", Visible: true, LinkedID: "link-tbl-order", ParentTableID: "t-order", SingleSelect: false},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	var formTaskID string
	for _, sub := range ws.submissions {
		if sub.SectionID == "sec-form" {
			formTaskID = sub.TaskID
		}
	}
	if formTaskID == "" {
		t.Fatal("form section row was never inserted")
	}

	var found *linkCall
	for i, lc := range ws.linkCalls {
		if lc.field == "order" {
			found = &ws.linkCalls[i]
		}
	}
	if found == nil {
		t.Fatal("no ChangeTaskLinks call was made for the repeating row's \"order\" field")
	}
	if found.tableID != "t-items" {
		t.Errorf("linked table = %q, want t-items (the repeating row's own table)", found.tableID)
	}
	if len(found.add) != 1 || found.add[0] != formTaskID {
		t.Errorf("add = %v, want [%q] (the parent order's task id)", found.add, formTaskID)
	}
}

// Visible controls what the form shows, not whether the link is tracked.
func TestSubmitPublicApp_AutoLinksHiddenField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "order", Visible: false, LinkedID: "link-tbl-order", ParentTableID: "t-order", SingleSelect: false},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	var found *linkCall
	for i, lc := range ws.linkCalls {
		if lc.field == "order" {
			found = &ws.linkCalls[i]
		}
	}
	if found == nil {
		t.Fatal("hidden auto-link field was not linked — Visible:false should not block auto-linking")
	}
}

// The server links the row itself, so the app does not ask for the link and
// what the client sent for it does not count.
func TestSubmitPublicApp_RequiredParentLinkIsFilledNotAsked(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "order", Visible: true, Required: true, LinkedID: "link-tbl-order", ParentTableID: "t-order"},
				},
			},
		},
	}

	cases := map[string]map[string]interface{}{
		"left empty":         {"name": "Item 1"},
		"sent another order": {"name": "Item 1", "order": "other-order"},
	}
	for name, fields := range cases {
		t.Run(name, func(t *testing.T) {
			ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
			a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

			req := model.AppSubmitRequest{
				Sections: []model.AppSectionSubmit{
					{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
					{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: fields},
				},
			}
			if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			var orderID string
			for _, sub := range ws.submissions {
				if sub.SectionID == "sec-form" {
					orderID = sub.TaskID
				}
			}

			var links [][]string
			for _, lc := range ws.linkCalls {
				if lc.field == "order" {
					links = append(links, lc.add)
				}
			}
			if len(links) != 1 || len(links[0]) != 1 || links[0][0] != orderID {
				t.Errorf("order links %v, want only [[%s]], the new order", links, orderID)
			}
		})
	}
}

// With two forms on the order table the parent is not plain, so nothing is
// filled in and the requirement stands.
func TestSubmitPublicApp_RequiredLinkStandsWithTwoForms(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{ID: "sec-form2", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "order", Visible: true, Required: true, LinkedID: "link-tbl-order", ParentTableID: "t-order"},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-form2", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 2"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil || appErr.ID != "workspace.app_submit_required_field" {
		t.Errorf("got %v, want workspace.app_submit_required_field", appErr)
	}
}

// Each form adds a row to its own table, so a repeating row's link to one of
// those tables can only mean that form's row.
func TestSubmitPublicApp_ParentLinkWithSeveralForms(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-client", AppID: "app1", TableID: "t-client", SectionType: "form", AllowCreate: true},
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "order", Visible: true, Required: true, LinkedID: "link-tbl-order", ParentTableID: "t-order"},
					{HeaderName: "vendor", Visible: true, LinkedID: "link-tbl-vendor", ParentTableID: "t-vendor"},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-client", TableID: "t-client", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Client 1"}},
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	var orderID, parent string
	for _, sub := range ws.submissions {
		switch sub.SectionID {
		case "sec-form":
			orderID = sub.TaskID
		case "sec-rep":
			parent = sub.ParentTaskID
		}
	}

	if orderID == "" || parent != orderID {
		t.Errorf("item's parent %q, want the order %q", parent, orderID)
	}

	links := map[string][]string{}
	for _, lc := range ws.linkCalls {
		links[lc.field] = append(links[lc.field], lc.add...)
	}

	if !slices.Equal(links["order"], []string{orderID}) || len(links["vendor"]) != 0 {
		t.Errorf("item links %v, want only the order %s", links, orderID)
	}
}

func TestSubmitPublicApp_DoesNotAutoLinkUnrelatedField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "vendor", Visible: true, LinkedID: "link-tbl-vendor", ParentTableID: "t-vendor", SingleSelect: false},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	for _, lc := range ws.linkCalls {
		if lc.field == "vendor" {
			t.Errorf("unrelated linked field was auto-linked: %+v", lc)
		}
	}
}

// A single_link field is still backed by a junction table, so it must go
// through ChangeTaskLinks or the submitted value is dropped.
func TestSubmitPublicApp_WritesLinkForSingleLinkConstrainedField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{
						HeaderName: "client", Visible: true, FieldType: "link",
						LinkedID: "link-tbl-client", ParentTableID: "t-clients", SingleSelect: true,
					},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{
				SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1",
				Fields: map[string]interface{}{"name": "Order 1", "client": "client-123"},
			},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	for _, lc := range ws.linkCalls {
		if lc.field == "client" && len(lc.add) == 1 && lc.add[0] == "client-123" {
			return
		}
	}
	t.Errorf("expected a ChangeTaskLinks call adding client-123 to field \"client\", got calls: %+v", ws.linkCalls)
}

// A status field also has LinkedID set but is a plain column.
func TestSubmitPublicApp_DoesNotWriteLinkForStatusField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{
						HeaderName: "status", Visible: true, FieldType: "status",
						LinkedID: "status-options-tbl", SingleSelect: true,
					},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{
				SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1",
				Fields: map[string]interface{}{"name": "Order 1", "status": "open"},
			},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	for _, lc := range ws.linkCalls {
		if lc.field == "status" {
			t.Errorf("a dedicated status field must not go through ChangeTaskLinks, got: %+v", lc)
		}
	}
}

// Otherwise a direct API call could submit any total it wants.
func TestSubmitPublicApp_ServerRecomputesAggregationSum(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				AggregationRules: []model.AggregationRule{
					{TargetField: "grand_total", SourceSectionID: "sec-rep", SourceField: "line_total", Op: "SUM"},
				},
			},
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"grand_total": "999"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"line_total": "10"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"line_total": "5.5"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	var orderRow map[string]interface{}
	for _, row := range ws.rows {
		if row["_table"] == "t-order" {
			orderRow = row
		}
	}
	if orderRow == nil {
		t.Fatal("order row was never inserted")
	}
	if orderRow["grand_total"] != "15.5" {
		t.Errorf("grand_total = %v, want the server-computed 15.5 (not the client-submitted 999)", orderRow["grand_total"])
	}
}

func TestSubmitPublicApp_ServerRecomputesAggregationOps(t *testing.T) {
	cases := []struct {
		op   string
		want string
	}{
		{op: "AVERAGE", want: "7.5"},
		{op: "MIN", want: "5"},
		{op: "MAX", want: "10"},
		{op: "", want: "15"}, // unknown/empty op falls back to SUM
	}
	for _, c := range cases {
		t.Run(c.op, func(t *testing.T) {
			app := &model.WorkspaceApp{
				ID: "app1", WorkspaceID: "ws1",
				Sections: []model.WorkspaceAppSection{
					{
						ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
						AggregationRules: []model.AggregationRule{
							{TargetField: "result", SourceSectionID: "sec-rep", SourceField: "line_total", Op: c.op},
						},
					},
					{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
				},
			}
			ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
			a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

			req := model.AppSubmitRequest{
				Sections: []model.AppSectionSubmit{
					{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{}},
					{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"line_total": "10"}},
					{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"line_total": "5"}},
				},
			}
			if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			var orderRow map[string]interface{}
			for _, row := range ws.rows {
				if row["_table"] == "t-order" {
					orderRow = row
				}
			}
			if orderRow == nil {
				t.Fatal("order row was never inserted")
			}
			if orderRow["result"] != c.want {
				t.Errorf("op %q: result = %v, want %v", c.op, orderRow["result"], c.want)
			}
		})
	}
}

// The submission locks what it recorded but not the status, as a status move
// that locks a row leaves it, so the row keeps moving through the workflow.
func TestSubmitPublicApp_LeavesTheStatusOutOfTheLocks(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "name", Visible: true, FieldType: "text"},
					{
						HeaderName: "status", Visible: true, FieldType: "status",
						LinkedID: "status-options-tbl", SingleSelect: true,
					},
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{
				SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1",
				Fields: map[string]interface{}{"name": "Order 1", "status": "open"},
			},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(ws.rows) != 1 {
		t.Fatalf("wrote %d rows, want 1", len(ws.rows))
	}

	locks := ws.locks[ws.rows[0]["_id"].(string)]
	if !slices.Contains(locks, "name") || slices.Contains(locks, "status") {
		t.Errorf("locked %v, want name and not status", locks)
	}
}

func TestSubmitPublicApp_RepeatingRowsOverFiftyRejected(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	var sections []model.AppSectionSubmit
	for i := 0; i < 51; i++ {
		sections = append(sections, model.AppSectionSubmit{
			SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1",
			Fields: map[string]interface{}{"name": fmt.Sprintf("Item %d", i)},
		})
	}
	req := model.AppSubmitRequest{Sections: sections}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil {
		t.Fatal("expected an error for more than 50 rows in a repeating section")
	}
	if appErr.ID != "workspace.app_submit_too_many_rows" || appErr.Status != http.StatusBadRequest {
		t.Errorf("got %q/%d, want workspace.app_submit_too_many_rows/%d", appErr.ID, appErr.Status, http.StatusBadRequest)
	}
	if len(ws.rows) != 0 {
		t.Errorf("rejected submission inserted %d rows, want none (validated before any insert)", len(ws.rows))
	}
}

func TestSubmitPublicApp_RepeatingRowsAtFiftyAccepted(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	var sections []model.AppSectionSubmit
	for i := 0; i < 50; i++ {
		sections = append(sections, model.AppSectionSubmit{
			SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1",
			Fields: map[string]interface{}{"name": fmt.Sprintf("Item %d", i)},
		})
	}
	req := model.AppSubmitRequest{Sections: sections}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error at exactly the 50-row limit: %+v", appErr)
	}

	inserted := 0
	for _, row := range ws.rows {
		if row["_table"] == "t-items" {
			inserted++
		}
	}
	if inserted != 50 {
		t.Errorf("inserted %d repeating rows, want all 50", inserted)
	}
}

func TestSubmitPublicApp_RateLimited(t *testing.T) {
	app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, &fakeAuthCounter{})

	var lastErr *model.AppError
	for i := 0; i < 21; i++ {
		_, lastErr = a.SubmitPublicApp(context.Background(), "tok", model.AppSubmitRequest{}, testAppUser, "9.9.9.9")
	}
	if lastErr == nil || lastErr.ID != "link.rate_limited" {
		t.Fatalf("expected link.rate_limited on the 21st call within a minute, got %+v", lastErr)
	}
	if lastErr.Status != http.StatusTooManyRequests {
		t.Errorf("got status %d, want %d", lastErr.Status, http.StatusTooManyRequests)
	}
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

func TestSubmitPublicApp_CheckboxFieldCoercedToZeroOrOne(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "is_paid", Visible: true, FieldType: "checkbox"},
				},
			},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"is_paid": "false"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(fake.rows) != 1 {
		t.Fatalf("expected one row to be inserted, got %d", len(fake.rows))
	}
	if got := fake.rows[0]["is_paid"]; got != 0 {
		t.Errorf("got is_paid %#v, want 0 (checkbox fields must store 0/1, not the raw submitted string)", got)
	}
}

func TestSubmitPublicApp_RowsRecordSubmitterAsCreator(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1", "created_by": "someone-else"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(fake.rows) != 2 {
		t.Fatalf("expected two rows to be inserted, got %d", len(fake.rows))
	}
	for _, row := range fake.rows {
		if got := row["created_by"]; got != testAppUser.ID {
			t.Errorf("row in %v has created_by %#v, want %q", row["_table"], got, testAppUser.ID)
		}
	}
}

func TestSubmitPublicApp_FailedWriteLeavesNothing(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}, insertErrTable: "t-items"}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Item 1"}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil || appErr.ID != "workspace.app_submit_failed" {
		t.Fatalf("got %+v, want workspace.app_submit_failed", appErr)
	}
	if len(fake.rows) != 0 || len(fake.sessions) != 0 || len(fake.submissions) != 0 {
		t.Errorf("got %d rows, %d sessions and %d submission records, want none", len(fake.rows), len(fake.sessions), len(fake.submissions))
	}
}

func TestSubmitPublicApp_RejectedSubmissionCreatesNoSession(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-unknown", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order 1"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr == nil {
		t.Fatal("expected an unknown section to be rejected")
	}
	if len(fake.sessions) != 0 {
		t.Errorf("got %d sessions, want none for a rejected submission", len(fake.sessions))
	}
}

func TestSubmitPublicApp_StartDateKeptAsDateString(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "start_date", Visible: true, FieldType: "date"},
				},
			},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"start_date": "2026-10-30"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(fake.rows) != 1 {
		t.Fatalf("expected one row to be inserted, got %d", len(fake.rows))
	}
	if got := fake.rows[0]["start_date"]; got != "2026-10-30" {
		t.Errorf("got start_date %#v, want \"2026-10-30\" (the column is SQL DATE and rejects a Unix timestamp)", got)
	}
}

func TestSubmitPublicApp_NameFillFromLinkedFieldUsesDisplayName(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				NameFillSectionID: "sec-form", NameFillField: "company",
			},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{
				SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1",
				Fields: map[string]interface{}{"company": map[string]interface{}{"id": "c1", "name": "Acme"}},
			},
			{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(fake.rows) != 2 {
		t.Fatalf("expected two rows to be inserted, got %d", len(fake.rows))
	}
	if got := fake.rows[1]["name"]; got != "Acme" {
		t.Errorf("got name %#v, want \"Acme\" (a linked field's picked object must not be stringified as-is)", got)
	}
}

func TestLoadPublicApp_StoreFailureIsA500NotA404(t *testing.T) {
	ws := &fakeAppSubmitStore{appByTokenErr: errors.New("connection lost")}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	_, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr == nil {
		t.Fatal("expected an error when the store call fails")
	}
	if appErr.Status != http.StatusInternalServerError {
		t.Errorf("got status %d, want %d (a DB failure must not be reported as 404 not found)", appErr.Status, http.StatusInternalServerError)
	}
}

func TestSubmitPublicApp_RequiredMultiSelectCannotBeSatisfiedByEmptyArray(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "tags", Visible: true, Required: true},
				},
			},
		},
	}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"tags": []interface{}{}}},
		},
	}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr == nil {
		t.Fatal("expected an error: an empty array must not satisfy a required multi-select/link field")
	}
	if appErr.ID != "workspace.app_submit_required_field" || appErr.Status != http.StatusBadRequest {
		t.Errorf("got %q/%d, want workspace.app_submit_required_field/%d", appErr.ID, appErr.Status, http.StatusBadRequest)
	}
}

type restrictedFieldsAccess struct {
	openAccess
	fields map[string]string
}

func (r restrictedFieldsAccess) RestrictedFields(string) map[string]string { return r.fields }

func TestSubmitPublicApp_LeavesOutLinksTheRoleRestricts(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "order", Visible: false, FieldType: "link", LinkedID: "l-order", ParentTableID: "t-order"},
					{HeaderName: "vendor", Visible: true, FieldType: "link", LinkedID: "l-vendor", ParentTableID: "t-vendor"},
				},
			},
		},
	}
	for _, access := range []string{model.FieldAccessHidden, model.FieldAccessReadOnly} {
		t.Run(access, func(t *testing.T) {
			ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
			a := newSubmitAppTestApp(ws, &fakeAuthCounter{})
			a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"order": access, "vendor": access}}}

			req := model.AppSubmitRequest{
				Sections: []model.AppSectionSubmit{
					{SectionID: "sec-form", Fields: map[string]interface{}{"name": "Order 1"}},
					{SectionID: "sec-rep", Fields: map[string]interface{}{"name": "Item 1", "vendor": "v1", "order": "o9"}},
				},
			}
			if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if len(ws.linkCalls) != 0 {
				t.Errorf("wrote links %+v, want none for fields the role restricts", ws.linkCalls)
			}
		})
	}
}

func TestSubmitPublicApp_AnswersTheSessionID(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: "sec-form", Fields: map[string]interface{}{"name": "x"}}}}
	sessionID, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(fake.sessions) != 1 || fake.sessions[0].ID != sessionID {
		t.Errorf("answered %q, want the stored session's id", sessionID)
	}
}

func ruleApp(fields ...model.WorkspaceAppSectionField) (*App, *fakeAppSubmitStore) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true, Fields: fields},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}

	return newSubmitAppTestApp(ws, &fakeAuthCounter{}), ws
}

func submitForm(a *App, fields map[string]interface{}) *model.AppError {
	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: "sec-form", Fields: fields}}}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")

	return appErr
}

func TestSubmitPublicApp_DropsAnswersARuleHides(t *testing.T) {
	shownWhen := func(trigger, value string) *model.AppVisibilityRule {
		return &model.AppVisibilityRule{TriggerField: trigger, Operator: "equals", Value: value}
	}
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "kind", Visible: true},
		model.WorkspaceAppSectionField{HeaderName: "reason", Visible: true, VisibilityRule: shownWhen("kind", "other")},
		model.WorkspaceAppSectionField{HeaderName: "detail", Visible: true, VisibilityRule: shownWhen("reason", "late")},
	)

	if appErr := submitForm(a, map[string]interface{}{"kind": "normal", "reason": "late", "detail": "an hour"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	row := ws.rows[0]
	if _, ok := row["reason"]; ok {
		t.Errorf("stored reason %v, which its rule hides", row["reason"])
	}
	if _, ok := row["detail"]; ok {
		t.Errorf("stored detail %v, whose rule watches a hidden field", row["detail"])
	}
	if row["kind"] != "normal" {
		t.Errorf("kind = %v, want normal", row["kind"])
	}
}

func TestSubmitPublicApp_SpacesDoNotAnswerARequiredField(t *testing.T) {
	a, ws := ruleApp(model.WorkspaceAppSectionField{HeaderName: "amount", Visible: true, Required: true})

	appErr := submitForm(a, map[string]interface{}{"amount": "   "})
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", appErr)
	}

	if len(ws.rows) != 0 {
		t.Errorf("wrote %d rows, want none", len(ws.rows))
	}
}

func TestSubmitPublicApp_SpacesAreNotStored(t *testing.T) {
	a, ws := ruleApp(model.WorkspaceAppSectionField{HeaderName: "note", Visible: true})

	if appErr := submitForm(a, map[string]interface{}{"name": "x", "note": "  "}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if note, ok := ws.rows[0]["note"]; ok {
		t.Errorf("stored note %q, want none", note)
	}
}

func calcField(name string, formula interface{}) model.WorkspaceAppSectionField {
	return model.WorkspaceAppSectionField{HeaderName: name, Visible: true, FieldType: "calculations", Formula: formula}
}

func TestSubmitPublicApp_WorksCalculationsOutFromShownAnswers(t *testing.T) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "qty", Visible: true},
		model.WorkspaceAppSectionField{HeaderName: "bonus", Visible: true, VisibilityRule: &model.AppVisibilityRule{TriggerField: "qty", Operator: "equals", Value: "100"}},
		calcField("total", formula("SUM", fieldArg("qty"), fieldArg("bonus"))),
		calcField("later", map[string]interface{}{"type": "expression", "source": "[qty] * 2"}),
	)

	if appErr := submitForm(a, map[string]interface{}{"qty": "3", "bonus": "1000", "total": "999", "later": "999"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	row := ws.rows[0]
	if row["total"] != "3" {
		t.Errorf("total = %v, want 3 from the shown qty only", row["total"])
	}
	if row["later"] != "6" {
		t.Errorf("later = %v, want 6 from the advanced formula", row["later"])
	}
}

func TestSubmitPublicApp_CalculationsReadFieldsByIDNotLabel(t *testing.T) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "c_price", Label: "Price", Visible: true},
		model.WorkspaceAppSectionField{HeaderName: "c_price_usd", Label: "Price", Visible: true},
		model.WorkspaceAppSectionField{HeaderName: "c_qty", Label: "Renamed", Visible: true},
		calcField("total", formula("PRODUCT", fieldArg("c_price_usd"), fieldArg("c_qty"))),
	)

	if appErr := submitForm(a, map[string]interface{}{"c_price": "100", "c_price_usd": "2", "c_qty": "3"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got := ws.rows[0]["total"]; got != "6" {
		t.Errorf("total = %v, want 6 from c_price_usd and c_qty", got)
	}
}

func TestSubmitPublicApp_WorksOutCalculationsTheRoleRestricts(t *testing.T) {
	for _, access := range []string{model.FieldAccessReadOnly, model.FieldAccessHidden} {
		t.Run(access, func(t *testing.T) {
			a, ws := ruleApp(
				model.WorkspaceAppSectionField{HeaderName: "qty", Visible: true},
				calcField("total", formula("SUM", fieldArg("qty"))),
			)
			a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"total": access}}}

			if appErr := submitForm(a, map[string]interface{}{"qty": "3", "total": "999"}); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if total := ws.rows[0]["total"]; total != "3" {
				t.Errorf("total = %v, want the server's 3", total)
			}
		})
	}
}

func TestSubmitPublicApp_TotalsIntoAFieldTheRoleRestricts(t *testing.T) {
	for _, access := range []string{model.FieldAccessReadOnly, model.FieldAccessHidden} {
		t.Run(access, func(t *testing.T) {
			app := &model.WorkspaceApp{
				ID: "app1", WorkspaceID: "ws1",
				Sections: []model.WorkspaceAppSection{
					{
						ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
						AggregationRules: []model.AggregationRule{{TargetField: "grand_total", SourceSectionID: "sec-rep", SourceField: "qty", Op: "SUM"}},
					},
					{
						ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
						Fields: []model.WorkspaceAppSectionField{{HeaderName: "qty", Visible: true}},
					},
				},
			}
			ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
			a := newSubmitAppTestApp(ws, &fakeAuthCounter{})
			a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"grand_total": access}}}

			req := model.AppSubmitRequest{
				Sections: []model.AppSectionSubmit{
					{SectionID: "sec-form", Fields: map[string]interface{}{"grand_total": "1000"}},
					{SectionID: "sec-rep", Fields: map[string]interface{}{"qty": "2"}},
					{SectionID: "sec-rep", Fields: map[string]interface{}{"qty": "3"}},
				},
			}
			if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if got := ws.rows[0]["grand_total"]; got != "5" {
				t.Errorf("grand_total = %v, want the server's 5", got)
			}
		})
	}
}

func fetchFromApp(restricted map[string]string) (*App, *fakeAppSubmitStore) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "client", Visible: true, FieldType: "link", LinkedID: "link-tbl-client", ParentTableID: "t-clients"},
		model.WorkspaceAppSectionField{HeaderName: "city", Visible: true, FetchFromField: "client", FetchFromCol: "town"},
	)
	ws.records = map[string]map[string]interface{}{
		"c1": {"id": "c1", "town": "Riga"},
		"c2": {"id": "c2", "town": "Cesis"},
	}
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: restricted}}

	return a, ws
}

func TestSubmitPublicApp_FetchesIntoAFieldTheRoleRestricts(t *testing.T) {
	for _, access := range []string{model.FieldAccessReadOnly, model.FieldAccessHidden} {
		t.Run(access, func(t *testing.T) {
			a, ws := fetchFromApp(map[string]string{"city": access})

			if appErr := submitForm(a, map[string]interface{}{"client": "c2,c1", "city": "typed"}); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if got := ws.rows[0]["city"]; got != "Riga" {
				t.Errorf("city = %v, want Riga fetched from the last picked client", got)
			}
		})
	}
}

func TestSubmitPublicApp_FetchesNothingTheRoleHidesInTheLinkedTable(t *testing.T) {
	a, ws := fetchFromApp(map[string]string{"city": model.FieldAccessReadOnly, "town": model.FieldAccessHidden})

	if appErr := submitForm(a, map[string]interface{}{"client": "c1"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got, ok := ws.rows[0]["city"]; ok {
		t.Errorf("city = %v, want nothing fetched from a column the role hides", got)
	}
}

func TestSubmitPublicApp_KeepsTheTypedValueOfAnOpenFetchField(t *testing.T) {
	a, ws := fetchFromApp(nil)

	if appErr := submitForm(a, map[string]interface{}{"client": "c1", "city": "Jurmala"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got := ws.rows[0]["city"]; got != "Jurmala" {
		t.Errorf("city = %v, want the submitter's own Jurmala", got)
	}
}

func TestSubmitPublicApp_TotalsServerWorkedCalculations(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				AggregationRules: []model.AggregationRule{{TargetField: "grand_total", SourceSectionID: "sec-rep", SourceField: "line_total", Op: "SUM"}},
			},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "qty", Visible: true},
					{HeaderName: "price", Visible: true},
					calcField("line_total", formula("PRODUCT", fieldArg("qty"), fieldArg("price"))),
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", Fields: map[string]interface{}{}},
			{SectionID: "sec-rep", Fields: map[string]interface{}{"qty": "2", "price": "5", "line_total": "1000"}},
			{SectionID: "sec-rep", Fields: map[string]interface{}{"qty": "1", "price": "3", "line_total": "1000"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got := ws.rows[0]["grand_total"]; got != "13" {
		t.Errorf("grand_total = %v, want 13 from the lines' own qty and price", got)
	}
}

func TestSubmitPublicApp_TotalsAdvancedFormulaCalculations(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				AggregationRules: []model.AggregationRule{{TargetField: "amount", SourceSectionID: "sec-rep", SourceField: "line_total", Op: "SUM"}},
			},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "qty", Visible: true},
					{HeaderName: "price", Visible: true},
					calcField("line_total", map[string]interface{}{"type": "expression", "source": "[qty] * [price]"}),
				},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", Fields: map[string]interface{}{}},
			{SectionID: "sec-rep", Fields: map[string]interface{}{"qty": "2", "price": "7,25"}},
			{SectionID: "sec-rep", Fields: map[string]interface{}{"qty": "1", "price": "€10"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got := ws.rows[0]["amount"]; got != "24.5" {
		t.Errorf("amount = %v, want 24.5 from the lines' advanced formula", got)
	}
	if got := ws.rows[1]["line_total"]; got != "14.5" {
		t.Errorf("line_total = %v, want 14.5", got)
	}
}

func TestSubmitPublicApp_SingleLinkTakesOneRecord(t *testing.T) {
	a, ws := ruleApp(model.WorkspaceAppSectionField{
		HeaderName: "client", Visible: true, FieldType: "link",
		LinkedID: "link-tbl-client", ParentTableID: "t-clients", SingleSelect: true,
	})

	appErr := submitForm(a, map[string]interface{}{"name": "Order 1", "client": "c1,c2"})
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", appErr)
	}

	if len(ws.rows) != 0 {
		t.Errorf("wrote %d rows, want none", len(ws.rows))
	}
}

type fakeRowLockStore struct {
	*fakeAppSubmitStore
	lockedRows []string
}

func (f *fakeRowLockStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, nil
}

func (f *fakeRowLockStore) LockRowFields(_ context.Context, _, _, rowID string, _ []string) error {
	f.lockedRows = append(f.lockedRows, rowID)
	return nil
}

func (f *fakeRowLockStore) GetLockedFieldsForRows(context.Context, string, []string) (map[string][]string, error) {
	return nil, nil
}

func TestSubmitPublicApp_StatusThatLocksLocksTheWholeRow(t *testing.T) {
	a, ws := ruleApp(model.WorkspaceAppSectionField{HeaderName: "status", Visible: true, FieldType: "status"})
	locks := &fakeRowLockStore{fakeAppSubmitStore: ws}
	a.Store.Workspace = locks
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{ToStatus: "approved", LocksRow: true}}}

	if appErr := submitForm(a, map[string]interface{}{"name": "x", "status": "approved"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(locks.lockedRows) != 1 || locks.lockedRows[0] != ws.rows[0]["_id"] {
		t.Errorf("locked rows %v, want the new row %v", locks.lockedRows, ws.rows[0]["_id"])
	}
}

type fakeLockThenLoadStore struct {
	*fakeRowLockStore
	calls []string
}

func (f *fakeLockThenLoadStore) LockRowFields(ctx context.Context, ws, table, rowID string, fields []string) error {
	f.calls = append(f.calls, "lock")
	return f.fakeRowLockStore.LockRowFields(ctx, ws, table, rowID, fields)
}

func (f *fakeLockThenLoadStore) GetTableMeta(string) (string, bool, error) {
	f.calls = append(f.calls, "load")
	return "", false, errors.New("not needed")
}

// Open grids hear of the row again once its status move has locked it, so
// they show the locks without a reload.
func TestSubmitPublicApp_ALockedRowIsSentAgainWithItsLocks(t *testing.T) {
	a, ws := ruleApp(model.WorkspaceAppSectionField{HeaderName: "status", Visible: true, FieldType: "status"})
	store := &fakeLockThenLoadStore{fakeRowLockStore: &fakeRowLockStore{fakeAppSubmitStore: ws}}
	a.Store.Workspace = store
	a.WorkspaceRoles = statusMoveRoles{moves: []model.StatusMove{{ToStatus: "approved", LocksRow: true}}}

	if appErr := submitForm(a, map[string]interface{}{"name": "x", "status": "approved"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	lock := slices.Index(store.calls, "lock")
	if lock == -1 || !slices.Contains(store.calls[lock:], "load") {
		t.Errorf("calls %v, want the row loaded to be sent after it was locked", store.calls)
	}
}

type fakePickedRecordStore struct {
	*fakeAppSubmitStore
	visible map[string]bool
	links   []model.WorkspaceAppSubmissionLink
}

func (f *fakePickedRecordStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	matching := map[string]bool{}
	for _, id := range ids {
		matching[id] = f.visible[id]
	}
	return matching, nil
}

func (f *fakePickedRecordStore) CreateAppSession(ctx context.Context, write model.AppSessionWrite) error {
	f.links = write.Links
	return f.fakeAppSubmitStore.CreateAppSession(ctx, write)
}

func TestSubmitPublicApp_KeepsOnlyPickedRecordsTheUserMaySee(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{ID: "sec-list", AppID: "app1", TableID: "t-clients", SectionType: "list"}},
	}
	ws := &fakePickedRecordStore{fakeAppSubmitStore: &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, visible: map[string]bool{"mine": true}}
	a := newSubmitAppTestApp(ws.fakeAppSubmitStore, &fakeAuthCounter{})
	a.Store.Workspace = ws

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: "sec-list", LinkedItems: []string{"mine", "theirs"}}}}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(ws.links) != 1 || ws.links[0].RecordID != "mine" {
		t.Errorf("linked %+v, want only the record the user may see", ws.links)
	}
}

func (f *fakeAppSubmitStore) GetAppLinkedTableInfo(context.Context, string) (string, bool, error) {
	return "linked", false, nil
}

func (f *fakeAppSubmitStore) GetAppLinkedTableRows(_ context.Context, _ string, _ bool, _ string, _, _ int, _ []string, access model.SQLFilter) ([]map[string]interface{}, int, error) {
	f.linkedRowsAccess = append(f.linkedRowsAccess, access)
	return nil, 0, nil
}

func crossWorkspaceApp() *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-other", AppID: "app1", WorkspaceID: "ws2", TableID: "t-other", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "client", Visible: true, FieldType: "link", LinkedID: "l-client", ParentTableID: "t-clients"}},
			},
			{ID: "sec-list", AppID: "app1", WorkspaceID: "ws2", TableID: "t-listed", SectionType: "list"},
		},
	}
}

func TestPublicApp_SectionOfAWorkspaceTheUserIsNotInIsLeftOut(t *testing.T) {
	fake := &fakeAppSubmitStore{app: crossWorkspaceApp(), workspaceMembers: map[string]bool{"u1": true}, outsideWorkspaces: map[string]bool{"ws2": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	app, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if got := sectionIDs(app); len(got) != 1 || got[0] != "sec-form" {
		t.Errorf("sections = %v, want only sec-form", got)
	}

	if _, appErr := a.GetPublicAppListSection(context.Background(), "tok", "sec-list", testAppUser, 1, 10, ""); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("list of the other workspace's section: got %v, want 404", appErr)
	}

	if _, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("picker of the other workspace's section: got %v, want 404", appErr)
	}

	for _, sec := range []model.AppSectionSubmit{
		{SectionID: "sec-other", Fields: map[string]interface{}{"name": "x"}},
		{SectionID: "sec-list", LinkedItems: []string{"r1"}},
	} {
		req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{sec}}
		if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("submit to the other workspace's %s: got %v, want 403", sec.SectionID, appErr)
		}
	}
	if len(fake.rows) != 0 {
		t.Errorf("wrote %d rows, want none", len(fake.rows))
	}
}

func TestPublicApp_PickerScopesRowsByTheSectionsWorkspace(t *testing.T) {
	fake := &fakeAppSubmitStore{
		app: crossWorkspaceApp(), workspaceMembers: map[string]bool{"u1": true},
		tableWorkspaces: map[string]string{"t-clients": "ws2"},
	}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = workspaceScopedRoles{ownOnlyIn: "ws2"}

	if _, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(fake.linkedRowsAccess) != 1 || fake.linkedRowsAccess[0].SQL == "" {
		t.Errorf("picker read rows with %+v, want ws2's own-rows scope", fake.linkedRowsAccess)
	}
}

// Resolves the user as assigned-only in one workspace, told apart by the
// role names that workspace's member row gives.
type workspaceScopedRoles struct{ ownOnlyIn string }

func (w workspaceScopedRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	for _, r := range in.Roles {
		if r.Name == w.ownOnlyIn {
			return stubAppAccess{ownOnly: "t-clients"}
		}
	}
	return openAccess{}
}

func (f *fakeAppSubmitStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

func TestGetPublicApp_OffersTheVisibleTablesToAMasterLinkField(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "source", Visible: true, FieldType: "master link"}},
		}},
	}
	fake := &fakeAppSubmitStore{
		app: app, workspaceMembers: map[string]bool{"u1": true},
		linkTables: []model.FormLinkTable{{ID: "t-clients", Name: "clients"}, {ID: "t-secret", Name: "secret"}},
	}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-secret"}}

	got, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(got.LinkTables) != 1 || got.LinkTables[0].ID != "t-clients" {
		t.Errorf("link tables = %+v, want only t-clients", got.LinkTables)
	}
}

func TestGetPublicApp_OffersOnlyTheStatusesANewRowMayStartIn(t *testing.T) {
	statusField := model.WorkspaceAppSectionField{HeaderName: "status", Visible: true, FieldType: "status", LinkedID: "t-status"}
	moves := []model.StatusMove{
		{FromStatus: "", ToStatus: "draft"},
		{FromStatus: "", ToStatus: "draft", LocksRow: true},
		{FromStatus: "draft", ToStatus: "submitted"},
	}

	cases := []struct {
		name  string
		roles interfaces.WorkspaceRoles
		want  *[]string
	}{
		{"without status move rules", nil, nil},
		{"with status move rules", statusMoveRoles{moves: moves}, &[]string{"draft"}},
		{"with none from a new row", statusMoveRoles{moves: moves[2:]}, &[]string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws := ruleApp(statusField)
			ws.workspaceMembers = map[string]bool{"u1": true}
			a.WorkspaceRoles = c.roles

			got, appErr := a.GetPublicApp(context.Background(), "tok", testAppUser)
			if appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if statuses := got.Sections[0].NewRowStatuses; !reflect.DeepEqual(statuses, c.want) {
				t.Errorf("new row statuses %v, want %v", statusList(statuses), statusList(c.want))
			}
		})
	}
}

func statusList(s *[]string) any {
	if s == nil {
		return nil
	}

	return *s
}

type fakeListSectionStore struct {
	*fakeAppSubmitStore
	access []model.SQLFilter
}

func (f *fakeListSectionStore) GetAppListSectionRows(_ context.Context, _ string, _ []string, _, _ int, _ string, access model.SQLFilter) ([]map[string]interface{}, int, error) {
	f.access = append(f.access, access)
	return nil, 0, nil
}

func TestGetPublicAppListSection_ReadsOnlyRowsInTheUsersScope(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-list", AppID: "app1", TableID: "t-clients", SectionType: "list",
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "name", Visible: true}},
		}},
	}
	ws := &fakeListSectionStore{fakeAppSubmitStore: &fakeAppSubmitStore{app: app, workspaceMembers: map[string]bool{"u1": true}}}
	a := newSubmitAppTestApp(ws.fakeAppSubmitStore, &fakeAuthCounter{})
	a.Store.Workspace = ws
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{ownOnly: "t-clients"}}

	if _, appErr := a.GetPublicAppListSection(context.Background(), "tok", "sec-list", testAppUser, 1, 10, ""); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(ws.access) != 1 || ws.access[0].SQL == "" {
		t.Errorf("read the list with %+v, want the user's own-rows scope", ws.access)
	}
}

func TestSubmitPublicApp_TotalsNeverWriteAServerKeptColumn(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				AggregationRules: []model.AggregationRule{{TargetField: "deleted_at", SourceSectionID: "sec-rep", SourceField: "n", Op: "SUM"}},
			},
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: "sec-form", Fields: map[string]interface{}{}},
		{SectionID: "sec-rep", Fields: map[string]interface{}{"n": "5"}},
	}}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if v, ok := ws.rows[0]["deleted_at"]; ok {
		t.Errorf("wrote deleted_at = %v", v)
	}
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
			found[id] = &model.TaskOrderField{ID: id, Name: f.optionNames[id]}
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

func typedFieldsApp() (*App, *fakeAppSubmitStore) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "site", Visible: true, FieldType: "url"},
		model.WorkspaceAppSectionField{HeaderName: "assignee", Visible: true},
		model.WorkspaceAppSectionField{HeaderName: "stage", Visible: true, FieldType: "single select", LinkedID: "o-stage", SingleSelect: true},
		model.WorkspaceAppSectionField{HeaderName: "source", Visible: true, FieldType: "master link"},
	)
	ws.headerMeta = &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"site":   {Name: "site", FieldType: "url"},
			"stage":  {Name: "stage", FieldType: "single select"},
			"source": {Name: "source", FieldType: "master link"},
		},
		Links:        map[string]string{"stage": "o-stage"},
		LinkedTables: map[string]model.LinkedTableMeta{"o-stage": {SingleSelect: true}},
	}
	ws.options = []string{"opt-open"}
	ws.workspaceMembers = map[string]bool{"u1": true, "u2": true}
	ws.linkTables = []model.FormLinkTable{{ID: "t-clients"}}

	return a, ws
}

// A rule on a select field compares the option's name, as the app page and
// the builder's picker do, never the option's id.
func TestSubmitPublicApp_ARuleOnASelectFieldReadsTheOptionsName(t *testing.T) {
	cases := []struct {
		name, operator, value string
	}{
		{"equals the name", "equals", "Custom terms"},
		{"contains part of the name", "contains", "Custom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ws := typedFieldsApp()
			ws.app.Sections[0].Fields = append(ws.app.Sections[0].Fields, model.WorkspaceAppSectionField{
				HeaderName: "po", Visible: true, Required: true,
				VisibilityRule: &model.AppVisibilityRule{TriggerField: "stage", Operator: tc.operator, Value: tc.value},
			})
			ws.optionNames = map[string]string{"opt-open": "Custom terms"}

			appErr := submitForm(a, map[string]interface{}{"stage": "opt-open"})
			if appErr == nil || appErr.ID != "workspace.app_submit_required_field" {
				t.Fatalf("got %v, want po required: its rule holds for the option's name", appErr)
			}

			if appErr := submitForm(a, map[string]interface{}{"stage": "opt-open", "po": "PO-1"}); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}
			if got := ws.rows[len(ws.rows)-1]["po"]; got != "PO-1" {
				t.Errorf("po = %v, want it kept: the rule shows it", got)
			}
		})
	}
}

func TestSubmitPublicApp_TakesValuesEachFieldAccepts(t *testing.T) {
	a, ws := typedFieldsApp()

	appErr := submitForm(a, map[string]interface{}{
		"site": "https://example.com", "assignee": "u2", "stage": "opt-open", "source": "t-clients",
	})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if len(ws.rows) != 1 || ws.rows[0]["site"] != "https://example.com" || ws.rows[0]["assignee"] != "u2" ||
		ws.rows[0]["stage"] != "opt-open" || ws.rows[0]["source"] != "t-clients" {
		t.Errorf("rows = %v, want every value written", ws.rows)
	}
}

func TestSubmitPublicApp_RefusesValuesAFieldWouldNotTake(t *testing.T) {
	cases := []struct {
		name  string
		field string
		value interface{}
	}{
		{"script link", "site", "javascript:alert(1)"},
		{"data link", "site", "data:text/html,hi"},
		{"assignee outside the workspace", "assignee", "outsider"},
		{"option the field lacks", "stage", "opt-gone"},
		{"table a master link cannot name", "source", "t-secret"},
		{"value that is not plain", "site", []interface{}{"https://example.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ws := typedFieldsApp()

			appErr := submitForm(a, map[string]interface{}{tc.field: tc.value})
			if appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Fatalf("want 400, got %v", appErr)
			}

			if len(ws.rows) != 0 {
				t.Errorf("wrote %v", ws.rows)
			}
		})
	}
}

func pickerApp(visible bool) *model.WorkspaceApp {
	return &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "client", Visible: visible, FieldType: "link", LinkedID: "l-client", ParentTableID: "t-clients"}},
		}},
	}
}

func TestGetPublicAppLinkedItems_HidesATableTheRoleHides(t *testing.T) {
	fake := &fakeAppSubmitStore{app: pickerApp(true), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-clients"}}

	_, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}

	if len(fake.linkedRowsAccess) != 0 {
		t.Errorf("read the hidden table's rows")
	}
}

func TestGetPublicAppLinkedItems_IgnoresAFieldTheAppHides(t *testing.T) {
	fake := &fakeAppSubmitStore{app: pickerApp(false), workspaceMembers: map[string]bool{"u1": true}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	_, appErr := a.GetPublicAppLinkedItems(context.Background(), "tok", "t-clients", testAppUser, "", 1, 10)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}

	if len(fake.linkedRowsAccess) != 0 {
		t.Errorf("read the rows of a hidden field's table")
	}
}

func autoNumberApp(field string) (*App, *fakeAppSubmitStore) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			AutoNumberEnabled: true, AutoNumberField: field, AutoNumberPrefix: "INV-", AutoNumberPadding: 4,
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "amount", Visible: true}},
		}},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}

	return newSubmitAppTestApp(ws, &fakeAuthCounter{}), ws
}

func TestSubmitPublicApp_NumbersAFieldTheRoleRestricts(t *testing.T) {
	a, ws := autoNumberApp("number")
	a.WorkspaceRoles = fixedRoles{restrictedFieldsAccess{fields: map[string]string{"number": model.FieldAccessReadOnly}}}

	if appErr := submitForm(a, map[string]interface{}{"amount": "10", "number": "typed by hand"}); appErr != nil {
		t.Fatalf("SubmitPublicApp: %v", appErr)
	}

	if v := ws.rows[0]["number"]; v != "INV-0001" {
		t.Errorf("number = %v, want the server's INV-0001", v)
	}
}

func TestSubmitPublicApp_DoesNotNumberAColumnTheServerKeeps(t *testing.T) {
	a, ws := autoNumberApp("deleted_at")

	if appErr := submitForm(a, map[string]interface{}{"amount": "10"}); appErr != nil {
		t.Fatalf("SubmitPublicApp: %v", appErr)
	}

	if v, ok := ws.rows[0]["deleted_at"]; ok {
		t.Errorf("wrote deleted_at = %v", v)
	}
}

func TestSubmitPublicApp_RateLimitCountsPerUserAndApp(t *testing.T) {
	app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	auth := &fakeAuthCounter{}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, auth)

	var lastErr *model.AppError
	for i := range 21 {
		_, lastErr = a.SubmitPublicApp(context.Background(), fmt.Sprintf("tok-%d", i), model.AppSubmitRequest{}, testAppUser, fmt.Sprintf("10.0.0.%d", i))
	}

	if lastErr == nil || lastErr.Status != http.StatusTooManyRequests {
		t.Fatalf("21st submit to one app from new tokens and addresses: want 429, got %v", lastErr)
	}

	if len(auth.counts) != 1 {
		t.Errorf("counted under %d keys, want one", len(auth.counts))
	}
}

func TestSubmitPublicApp_UnknownTokenAddsNoRateLimitKey(t *testing.T) {
	auth := &fakeAuthCounter{}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{}, auth)

	if _, appErr := a.SubmitPublicApp(context.Background(), "made-up", model.AppSubmitRequest{}, testAppUser, "9.9.9.9"); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}

	if len(auth.counts) != 0 {
		t.Errorf("counted %v for a token that is no app", auth.counts)
	}
}

func (f *fakeAppSubmitStore) GetMainViewByTableID(string, string) (string, error) {
	return "view-1", nil
}

func TestSubmitPublicApp_RecordsEachRowCreatedAsTheGridDoes(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{{HeaderName: "qty", Visible: true}},
			},
		},
	}
	ws := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})
	activity := a.Store.Activity.(*fakeFormActivityStore)

	req := model.AppSubmitRequest{
		Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", Fields: map[string]interface{}{"name": "Order 1"}},
			{SectionID: "sec-rep", Fields: map[string]interface{}{"name": "Line 1", "qty": "2"}},
			{SectionID: "sec-rep", Fields: map[string]interface{}{"name": "Line 2", "qty": "3"}},
		},
	}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("SubmitPublicApp: %v", appErr)
	}

	created := "u1 " + model.ActivityTaskCreated
	if want := []string{created, created, created}; !slices.Equal(activity.actions, want) {
		t.Errorf("recorded %v, want %v: one per row the app created", activity.actions, want)
	}
}

func hiddenLinkApp() (*App, *fakeAppSubmitStore) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "client", Visible: true, Required: true, FieldType: "link", LinkedID: "link-tbl-client", ParentTableID: "t-clients"},
		model.WorkspaceAppSectionField{HeaderName: "notes", Visible: true},
	)
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hiddenTable: "t-clients"}}

	return a, ws
}

func TestAppHidesALinkFieldToATableTheUserCannotSee(t *testing.T) {
	a, ws := hiddenLinkApp()

	sections, _ := a.sectionsForUser(context.Background(), testAppUser, ws.app, ws.app.Sections)
	if len(sections) != 1 {
		t.Fatalf("got %d sections, want the form", len(sections))
	}
	for _, f := range sections[0].Fields {
		if f.HeaderName == "client" {
			t.Errorf("the app shows the link to a table the role hides")
		}
	}
}

func TestSubmitPublicApp_LinkToATableTheUserCannotSeeIsNeitherRequiredNorWritten(t *testing.T) {
	a, ws := hiddenLinkApp()

	if appErr := submitForm(a, map[string]interface{}{"notes": "hi"}); appErr != nil {
		t.Fatalf("got %v, want the submission accepted: the hidden link is not required", appErr)
	}

	if appErr := submitForm(a, map[string]interface{}{"notes": "hi", "client": "c1"}); appErr != nil {
		t.Fatalf("got %v, want the submission accepted without the hidden link", appErr)
	}

	if len(ws.linkCalls) != 0 {
		t.Errorf("linked %+v, want nothing written to a table the role hides", ws.linkCalls)
	}
}

// A submission with nothing in it records no session.
func TestSubmitPublicApp_EmptySubmissionIsRefused(t *testing.T) {
	for name, sections := range map[string][]model.AppSectionSubmit{
		"no sections": nil,
		"only blank answers": {
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "  ", "notes": nil}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeAppSubmitStore{app: roleTestApp(), workspaceMembers: map[string]bool{"u1": true}}
			a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

			_, appErr := a.SubmitPublicApp(context.Background(), "tok", model.AppSubmitRequest{Sections: sections}, testAppUser, "1.2.3.4")
			if appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Fatalf("got %+v, want 400", appErr)
			}
			if len(fake.rows) != 0 || len(fake.sessions) != 0 {
				t.Errorf("got %d rows and %d sessions, want none", len(fake.rows), len(fake.sessions))
			}
		})
	}
}

// A repeating row named from its own link field takes the name of the record
// it picked itself, not the first row's record or its id.
func TestSubmitPublicApp_NameFillFromTheSameRowsLinkUsesThatRecordsName(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true},
			{
				ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				NameFillSectionID: "sec-rep", NameFillField: "product",
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "product", Visible: true, FieldType: "link", LinkedID: "link-tbl-product", ParentTableID: "t-products"},
				},
			},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	fake.records = map[string]map[string]interface{}{
		"p1": {"id": "p1", "name": "Pine board"},
		"p2": {"id": "p2", "name": "Steel beam"},
		"p3": {"id": "p3", "name": "Consulting hour"},
	}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "INV-1"}},
	}}
	for _, id := range []string{"p1", "p2", "p3"} {
		req.Sections = append(req.Sections, model.AppSectionSubmit{
			SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"product": id},
		})
	}

	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	var names []string
	for _, row := range fake.rows[1:] {
		name, _ := row["name"].(string)
		names = append(names, name)
	}
	if want := "Pine board,Steel beam,Consulting hour"; strings.Join(names, ",") != want {
		t.Errorf("line names = %v, want %s", names, want)
	}
}

// Any field may name a row: a link by its record's name, anything else by
// its answer, from the main section or from the row itself.
func TestSubmitPublicApp_NameFillFromAnyField(t *testing.T) {
	product := model.WorkspaceAppSectionField{HeaderName: "product", Visible: true, FieldType: "link", LinkedID: "link-tbl-product", ParentTableID: "t-products"}
	customer := model.WorkspaceAppSectionField{HeaderName: "customer", Visible: true, FieldType: "link", LinkedID: "link-tbl-customer", ParentTableID: "t-customers"}

	for _, tc := range []struct {
		name        string
		fillSection string
		fillField   string
		form        map[string]interface{}
		lines       []map[string]interface{}
		want        string
	}{
		{"a link of the main section", "sec-form", "customer",
			map[string]interface{}{"customer": "c1"}, []map[string]interface{}{{"product": "p1"}, {"product": "p2"}}, "Acme,Acme"},
		{"a text of the main section", "sec-form", "ref",
			map[string]interface{}{"ref": "INV-7"}, []map[string]interface{}{{"product": "p1"}, {"product": "p2"}}, "INV-7,INV-7"},
		{"a text of the row itself", "sec-rep", "note",
			map[string]interface{}{}, []map[string]interface{}{{"note": "first"}, {"note": "second"}}, "first,second"},
		{"a link of the row itself", "sec-rep", "product",
			map[string]interface{}{}, []map[string]interface{}{{"product": "p2"}, {"product": "p1"}}, "Steel beam,Pine board"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := &model.WorkspaceApp{
				ID: "app1", WorkspaceID: "ws1",
				Sections: []model.WorkspaceAppSection{
					{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
						Fields: []model.WorkspaceAppSectionField{customer, {HeaderName: "ref", Visible: true}}},
					{
						ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
						NameFillSectionID: tc.fillSection, NameFillField: tc.fillField,
						Fields: []model.WorkspaceAppSectionField{product, {HeaderName: "note", Visible: true}},
					},
				},
			}
			fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
			fake.records = map[string]map[string]interface{}{
				"p1": {"id": "p1", "name": "Pine board"},
				"p2": {"id": "p2", "name": "Steel beam"},
				"c1": {"id": "c1", "name": "Acme"},
			}
			a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

			req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: tc.form},
			}}
			for _, line := range tc.lines {
				req.Sections = append(req.Sections, model.AppSectionSubmit{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: line})
			}

			if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			var names []string
			for _, row := range fake.rows[1:] {
				name, _ := row["name"].(string)
				names = append(names, name)
			}
			if strings.Join(names, ",") != tc.want {
				t.Errorf("line names = %v, want %s", names, tc.want)
			}
		})
	}
}

// The main section's own row may be named from one of its fields too.
func TestSubmitPublicApp_NameFillOfTheMainSection(t *testing.T) {
	customer := model.WorkspaceAppSectionField{HeaderName: "customer", Visible: true, FieldType: "link", LinkedID: "link-tbl-customer", ParentTableID: "t-customers"}

	for _, tc := range []struct {
		field string
		form  map[string]interface{}
		want  string
	}{
		{"customer", map[string]interface{}{"customer": "c1"}, "Acme"},
		{"ref", map[string]interface{}{"ref": "INV-7"}, "INV-7"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			app := &model.WorkspaceApp{
				ID: "app1", WorkspaceID: "ws1",
				Sections: []model.WorkspaceAppSection{{
					ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
					NameFillSectionID: "sec-form", NameFillField: tc.field,
					Fields: []model.WorkspaceAppSectionField{customer, {HeaderName: "ref", Visible: true}},
				}},
			}
			fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
			fake.records = map[string]map[string]interface{}{"c1": {"id": "c1", "name": "Acme"}}
			a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

			req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
				{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: tc.form},
			}}
			if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			if got := fake.rows[0]["name"]; got != tc.want {
				t.Errorf("name = %v, want %s", got, tc.want)
			}
		})
	}
}

// A Name filled from another section's Name that is itself filled from a
// field still gets that name.
func TestSubmitPublicApp_NameFillFromANameThatIsFilledToo(t *testing.T) {
	product := model.WorkspaceAppSectionField{HeaderName: "product", Visible: true, FieldType: "link", LinkedID: "link-tbl-product", ParentTableID: "t-products"}
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				NameFillSectionID: "sec-rep", NameFillField: "name"},
			{ID: "sec-rep", AppID: "app1", TableID: "t-items", SectionType: "repeating", AllowCreate: true,
				NameFillSectionID: "sec-rep", NameFillField: "product", Fields: []model.WorkspaceAppSectionField{product}},
		},
	}
	fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
	fake.records = map[string]map[string]interface{}{"p1": {"id": "p1", "name": "Pine board"}}
	a := newSubmitAppTestApp(fake, &fakeAuthCounter{})

	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
		{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{}},
		{SectionID: "sec-rep", TableID: "t-items", WorkspaceID: "ws1", Fields: map[string]interface{}{"product": "p1"}},
	}}
	if _, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got := fake.rows[0]["name"]; got != "Pine board" {
		t.Errorf("main record's name = %v, want the line's filled name Pine board", got)
	}
}

// A field the fill page hides but fetches from a picked record is still
// saved, so a calculation reading it, such as a hidden VAT rate, has it.
func TestSubmitPublicApp_SavesAHiddenFieldFetchedFromAPickedRecord(t *testing.T) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "product", Visible: true, FieldType: "link", LinkedID: "link-tbl-product", ParentTableID: "t-products"},
		model.WorkspaceAppSectionField{HeaderName: "qty", Visible: true, FieldType: "number"},
		model.WorkspaceAppSectionField{HeaderName: "price", Visible: true, FieldType: "decimal"},
		model.WorkspaceAppSectionField{HeaderName: "vat", Visible: false, FieldType: "decimal", FetchFromField: "product", FetchFromCol: "vat_rate"},
	)
	ws.records = map[string]map[string]interface{}{"p1": {"id": "p1", "vat_rate": "21"}}

	if appErr := submitForm(a, map[string]interface{}{"product": "p1", "qty": "2", "price": "3.50", "vat": "5"}); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	if got := ws.rows[0]["vat"]; got != "21" {
		t.Errorf("vat = %v, want 21 fetched from the product, not dropped or typed", got)
	}
}
