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
	"testing"
	"time"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

var testAppUser = &model.User{ID: "u1"}

type linkCall struct {
	tableID, taskID, field string
	add, remove            []string
}

type fakeAppSubmitStore struct {
	store.WorkspaceStore
	app              *model.WorkspaceApp
	appByTokenErr    error
	workspaceMembers map[string]bool
	appMembers       map[string]int
	rows             []map[string]interface{}
	submissions      []*model.WorkspaceAppSubmission
	linkCalls        []linkCall
	nextTaskID       int
	insertErrTable   string
	sessions         []*model.WorkspaceAppSession
	deletedTaskIDs   []string
	appPerms         []model.AppPermission
}

func (f *fakeAppSubmitStore) GetAppByToken(context.Context, string) (*model.WorkspaceApp, error) {
	if f.appByTokenErr != nil {
		return nil, f.appByTokenErr
	}
	return f.app, nil
}

func (f *fakeAppSubmitStore) CreateAppSession(_ context.Context, session *model.WorkspaceAppSession) error {
	f.sessions = append(f.sessions, session)
	return nil
}

func (f *fakeAppSubmitStore) GetTableName(tableID string) (string, error) {
	return tableID, nil
}

// GetTableMeta and GetTableRowByID are reached by publishTaskRow's live
// notification after a successful insert; GetTableColumnTypes below already
// deliberately errors to skip the rest of that hydration, so these only need
// to get loadTaskRow that far without panicking on an unimplemented method.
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

func (f *fakeAppSubmitStore) CreateAppSectionRow(_ context.Context, tableName string, fields map[string]interface{}) (string, error) {
	if tableName == f.insertErrTable {
		return "", errors.New("insert failed")
	}
	f.nextTaskID++
	id := fmt.Sprintf("task-%d", f.nextTaskID)
	row := map[string]interface{}{"_table": tableName, "_id": id}
	for k, v := range fields {
		row[k] = v
	}
	f.rows = append(f.rows, row)
	return id, nil
}

func (f *fakeAppSubmitStore) DeleteTaskTx(_ string, _ bool, taskIDs []string, _ []model.DeleteCascade) (bool, error) {
	f.deletedTaskIDs = append(f.deletedTaskIDs, taskIDs...)
	return true, nil
}

func (f *fakeAppSubmitStore) GetJunctionTablesForLinkedTable(string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetJunctionTablesForMainTable(string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetTaskAssigneeID(string, string) (string, error) {
	return "", nil
}

func (f *fakeAppSubmitStore) ChangeTaskLinks(_ context.Context, _, tableID, taskID, field string, add, remove []string) (*map[string]interface{}, error) {
	f.linkCalls = append(f.linkCalls, linkCall{tableID: tableID, taskID: taskID, field: field, add: add, remove: remove})
	return nil, nil
}

func (f *fakeAppSubmitStore) CreateAppSubmission(_ context.Context, submission *model.WorkspaceAppSubmission) error {
	f.submissions = append(f.submissions, submission)
	return nil
}

func (f *fakeAppSubmitStore) GetAppSectionRow(_ context.Context, _, id string) (map[string]interface{}, error) {
	return map[string]interface{}{"id": id}, nil
}

// Returning an error here deliberately skips the optimistic-push hydration
// step (header/link/attachment lookups) in SubmitPublicApp, which isn't
// exercised by these tests.
func (f *fakeAppSubmitStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("not implemented in test fake")
}

// GetMembers is reached asynchronously by SubmitPublicApp's best-effort
// creator notification (app/notifications.go); every test hits this
// regardless of what it's actually checking.
func (f *fakeAppSubmitStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetUserByUserID(userID, _ string) (*model.WorkspaceMember, error) {
	if !f.workspaceMembers[userID] {
		return nil, nil
	}
	return &model.WorkspaceMember{Role: "member"}, nil
}

func (f *fakeAppSubmitStore) GetGroupRolesForUser(string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	roles := make([]model.ProjectWorkspaceRole, 0, len(names))
	for _, name := range names {
		roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name})
	}
	return roles, nil
}

func (f *fakeAppSubmitStore) GetAppPermissionsForRoles([]string, string) ([]model.AppPermission, error) {
	return f.appPerms, nil
}

func (f *fakeAppSubmitStore) GetAppSessionsBySubmitter(_ context.Context, _, userID string, _ int) ([]model.WorkspaceAppSession, error) {
	var mine []model.WorkspaceAppSession
	for _, session := range f.sessions {
		if session.SubmittedBy == userID {
			mine = append(mine, *session)
		}
	}
	return mine, nil
}

func (f *fakeAppSubmitStore) GetAppSessionSubmitter(_ context.Context, sessionID, _ string) (string, error) {
	for _, session := range f.sessions {
		if session.ID == sessionID {
			return session.SubmittedBy, nil
		}
	}
	return "", nil
}

func (f *fakeAppSubmitStore) GetAppLinkTables(context.Context, string) ([]model.FormLinkTable, error) {
	return nil, nil
}

func (f *fakeAppSubmitStore) GetTableWorkspaceID(context.Context, string) (string, error) {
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
func (f *fakeAppSubmitStore) IsMember(_ string, userID string) (bool, error) {
	if f.workspaceMembers == nil {
		return true, nil
	}
	return f.workspaceMembers[userID], nil
}

func (f *fakeAppSubmitStore) IsAppMember(_ context.Context, _ string, userID string) (bool, bool, int, error) {
	level, ok := f.appMembers[userID]
	return ok, false, level, nil
}

func (f *fakeAppSubmitStore) LockRowFields(context.Context, string, string, string, []string) error {
	return nil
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

// fakeAppSubmitUserStore only needs to satisfy the best-effort creator
// notification SubmitPublicApp fires off asynchronously on success; with no
// workspace members (fakeAppSubmitStore.GetMembers returns none), it's
// called with an empty id list in every test here.
type fakeAppSubmitUserStore struct {
	store.UserStore
}

func (fakeAppSubmitUserStore) GetByIDs([]string) ([]model.User, error) {
	return nil, nil
}

func newSubmitAppTestApp(ws *fakeAppSubmitStore, auth *fakeAuthCounter) *App {
	return &App{
		Store: store.Store{Workspace: ws, Auth: auth, User: fakeAppSubmitUserStore{}},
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
	created, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
	if appErr != nil {
		t.Fatalf("expected no error (fake success) for a filled honeypot, got %v", appErr)
	}
	if created != nil {
		t.Errorf("expected no rows to be returned, got %v", created)
	}
	if len(fake.rows) != 0 {
		t.Errorf("expected no row to be created, got %d", len(fake.rows))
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

// A save payload must use snake_case keys matching these JSON tags exactly:
// Go's json.Unmarshal does not fold "triggerField" onto "trigger_field"
// (case-insensitive matching does not cross a case-style boundary like
// that) — a camelCase payload silently unmarshals to an empty TriggerField
// instead of an error, defeating the rule without failing loudly anywhere.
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

// A field's own Required flag should only be enforced when its
// visibility_rule (if any) currently holds against the same submission.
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
		// Submitting status=rejected with rejection_reason filled must succeed,
		// proving the check is a real gate and not always-pass/always-fail.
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

// A repeating row's parent is only unambiguous when the app has exactly one
// form section; see app/workspace_apps.go's repeatingParentTaskID comment.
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

// When a repeating section has a multi-select linked field pointing at the
// (single, unambiguous) parent form section's table, the repeating row
// should be connected to the just-created parent row via the junction-table
// mechanism — the client can never supply this id itself, since the parent
// row doesn't exist until this same request creates it.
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

// A hidden auto-link field (the admin doesn't want the submitter to see or
// fill it in themselves) must still get auto-linked — Visible only controls
// what the public form renders/accepts, not whether this field is tracked.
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

// A linked field that targets some other table (not the sibling form
// section's) must not be touched by the auto-link logic.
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

// A "link" field constrained to one record (single_link) is still backed by
// a junction table, same as an unconstrained one — SingleSelect is folded
// true for it too (see loadSectionFields), which must not be mistaken for
// "this is a plain column, skip ChangeTaskLinks": doing so drops the
// submitted value entirely instead of writing it.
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

// The counterpart: a true dedicated "status" field also has LinkedID set
// (its own small built-in options table) but is NOT a junction-table link —
// it must never go through ChangeTaskLinks.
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

// The aggregation sum must be computed server-side from the submitted
// repeating rows, not trusted from whatever the client put in the target
// field — otherwise a direct API call can submit any total it wants.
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
			// Client claims the total is 999, but the real line items sum to 15.5.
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
		_, lastErr = a.SubmitPublicApp(context.Background(), "tok", model.AppSubmitRequest{}, nil, "9.9.9.9")
	}
	if lastErr == nil || lastErr.ID != "link.rate_limited" {
		t.Fatalf("expected link.rate_limited on the 21st call within a minute, got %+v", lastErr)
	}
	if lastErr.Status != http.StatusTooManyRequests {
		t.Errorf("got status %d, want %d", lastErr.Status, http.StatusTooManyRequests)
	}
}

func TestEnforceAccessModeAndLevel(t *testing.T) {
	user := &model.User{ID: "u1"}
	cases := []struct {
		name        string
		accessMode  string
		user        *model.User
		isWSMember  bool
		isAppMember bool
		appLevel    int
		wantLevel   int
		wantErrID   string
		wantStatus  int
	}{
		{name: "workspace mode, anonymous", accessMode: "workspace", wantErrID: "workspace.forbidden", wantStatus: http.StatusUnauthorized},
		{name: "workspace mode, non-member", accessMode: "workspace", user: user, wantErrID: "workspace.forbidden", wantStatus: http.StatusForbidden},
		{name: "workspace mode, member only", accessMode: "workspace", user: user, isWSMember: true, wantLevel: 0},
		{name: "workspace mode, member with elevated app level", accessMode: "workspace", user: user, isWSMember: true, isAppMember: true, appLevel: 3, wantLevel: 3},
		{name: "members_only, anonymous", accessMode: "members_only", wantErrID: "workspace.forbidden", wantStatus: http.StatusUnauthorized},
		{name: "members_only, non-member", accessMode: "members_only", user: user, wantErrID: "workspace.forbidden", wantStatus: http.StatusForbidden},
		{name: "members_only, workspace member not on the app list", accessMode: "members_only", user: user, isWSMember: true, wantLevel: 0},
		{name: "members_only, workspace member with elevated app level", accessMode: "members_only", user: user, isWSMember: true, isAppMember: true, appLevel: 2, wantLevel: 2},
		{name: "public, anonymous", accessMode: "public", wantErrID: "workspace.forbidden", wantStatus: http.StatusUnauthorized},
		{name: "public, logged-in outsider", accessMode: "public", user: user, wantErrID: "workspace.forbidden", wantStatus: http.StatusForbidden},
		{name: "public, workspace member", accessMode: "public", user: user, isWSMember: true, wantLevel: 0},
		{name: "public, workspace member with elevated app level", accessMode: "public", user: user, isWSMember: true, isAppMember: true, appLevel: 5, wantLevel: 5},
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
			app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1", AccessMode: c.accessMode}

			level, appErr := a.enforceAccessModeAndLevel(context.Background(), app, c.user)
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

func TestSubmitPublicApp_FailedInsertDiscardsEarlierRows(t *testing.T) {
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
	if len(fake.rows) != 1 {
		t.Fatalf("expected the form row to have been inserted before the failure, got %d rows", len(fake.rows))
	}
	if len(fake.deletedTaskIDs) != 1 || fake.deletedTaskIDs[0] != fake.rows[0]["_id"] {
		t.Errorf("deleted %v, want only the form row %v", fake.deletedTaskIDs, fake.rows[0]["_id"])
	}
	if len(fake.sessions) != 0 || len(fake.submissions) != 0 {
		t.Errorf("got %d sessions and %d submission records, want none for a failed submission", len(fake.sessions), len(fake.submissions))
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
