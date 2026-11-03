// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

var testFormUser = &model.User{ID: "u1"}

type fakeFormSubmitStore struct {
	store.WorkspaceStore
	form       *model.WorkspaceFormWithFields
	rows       []map[string]interface{}
	nextTaskID int
}

func (f *fakeFormSubmitStore) GetFormByToken(context.Context, string) (*model.WorkspaceFormWithFields, error) {
	return f.form, nil
}

func (f *fakeFormSubmitStore) GetMembers(string) ([]model.WorkspaceMember, error) {
	return nil, nil
}

func (f *fakeFormSubmitStore) GetLinkTables(context.Context, string, string) ([]model.FormLinkTable, error) {
	return nil, nil
}

func (f *fakeFormSubmitStore) InsertFormTask(_ context.Context, _, tableName, taskID string, formData []model.WorkspaceHeaders, _ string) (*map[string]interface{}, error) {
	f.nextTaskID++
	row := map[string]interface{}{"_table": tableName, "_id": taskID}
	for _, h := range formData {
		row[h.Name] = h.Value
	}
	f.rows = append(f.rows, row)
	return &row, nil
}

func (f *fakeFormSubmitStore) UpdateFormTaskLinks(context.Context, string, string, string, []model.WorkspaceHeaders) error {
	return nil
}

// GetTableMeta, GetTableRowByID and GetTableColumnTypes are reached by
// publishTaskRow's live notification after a successful insert.
// GetTableColumnTypes deliberately errors to skip the rest of that
// hydration, which isn't exercised by these tests.
func (f *fakeFormSubmitStore) GetTableMeta(tableID string) (string, bool, error) {
	return tableID, false, nil
}

func (f *fakeFormSubmitStore) GetTableRowByID(tableName, taskID string) (map[string]interface{}, error) {
	for _, row := range f.rows {
		if row["_table"] == tableName && row["_id"] == taskID {
			return row, nil
		}
	}
	return nil, nil
}

func (f *fakeFormSubmitStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("not implemented in test fake")
}

func (f *fakeFormSubmitStore) SyncFormTaskKanban(context.Context, string, string, map[string]interface{}, map[string]string) error {
	return nil
}

func (f *fakeFormSubmitStore) CreateFormSubmission(context.Context, model.WorkspaceFormSubmission) error {
	return nil
}

type fakeFormAuthCounter struct {
	store.AuthStore
	counts map[string]int64
}

func (f *fakeFormAuthCounter) Incr(key string, _ time.Duration) (int64, error) {
	if f.counts == nil {
		f.counts = map[string]int64{}
	}
	f.counts[key]++
	return f.counts[key], nil
}

func (f *fakeFormAuthCounter) Delete(string) error { return nil }

func newSubmitFormTestApp(ws *fakeFormSubmitStore, auth *fakeFormAuthCounter) *App {
	return &App{
		Store: store.Store{Workspace: ws, Auth: auth},
		ConfigStore: config.ConfigStore{
			Config: &model.ServerConfig{
				SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)},
			},
		},
	}
}

func TestSubmitForm_RequiredFieldMissing(t *testing.T) {
	form := &model.WorkspaceFormWithFields{
		WorkspaceForm: model.WorkspaceForm{ID: "form1", WorkspaceID: "ws1", TableID: "t-order", Active: true},
		Fields: []model.WorkspaceFormField{
			{HeaderName: "amount", Visible: true, Required: true},
		},
	}
	a := newSubmitFormTestApp(&fakeFormSubmitStore{form: form}, &fakeFormAuthCounter{})

	formData := []model.WorkspaceHeaders{
		{Name: "amount", Value: ""},
	}
	_, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4")
	if appErr == nil {
		t.Fatal("expected an error for a missing required field")
	}
	if appErr.ID != "workspace.form_submit_required_field" || appErr.Status != http.StatusBadRequest {
		t.Errorf("got %q/%d, want workspace.form_submit_required_field/%d", appErr.ID, appErr.Status, http.StatusBadRequest)
	}
}

func TestSubmitForm_RequiredFieldPresent(t *testing.T) {
	form := &model.WorkspaceFormWithFields{
		WorkspaceForm: model.WorkspaceForm{ID: "form1", WorkspaceID: "ws1", TableID: "t-order", Active: true},
		Fields: []model.WorkspaceFormField{
			{HeaderName: "amount", Visible: true, Required: true},
		},
	}
	ws := &fakeFormSubmitStore{form: form}
	a := newSubmitFormTestApp(ws, &fakeFormAuthCounter{})

	formData := []model.WorkspaceHeaders{
		{Name: "amount", Value: "42"},
	}
	if _, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(ws.rows) != 1 {
		t.Fatalf("expected one row to be inserted, got %d", len(ws.rows))
	}
}

func TestSubmitForm_HiddenRequiredFieldNotEnforced(t *testing.T) {
	form := &model.WorkspaceFormWithFields{
		WorkspaceForm: model.WorkspaceForm{ID: "form1", WorkspaceID: "ws1", TableID: "t-order", Active: true},
		Fields: []model.WorkspaceFormField{
			// Required but hidden: a field the builder hid from the public form
			// must not block submission just because it's also marked required.
			{HeaderName: "internal_note", Visible: false, Required: true},
		},
	}
	ws := &fakeFormSubmitStore{form: form}
	a := newSubmitFormTestApp(ws, &fakeFormAuthCounter{})

	formData := []model.WorkspaceHeaders{}
	if _, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4"); appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
}

func TestSubmitForm_HoneypotFilledIsSilentlyDropped(t *testing.T) {
	form := &model.WorkspaceFormWithFields{
		WorkspaceForm: model.WorkspaceForm{ID: "form1", WorkspaceID: "ws1", TableID: "t-order", Active: true},
	}
	ws := &fakeFormSubmitStore{form: form}
	a := newSubmitFormTestApp(ws, &fakeFormAuthCounter{})

	formData := []model.WorkspaceHeaders{{Name: "name", Value: "Order 1"}}
	created, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "I am a bot", "1.2.3.4")
	if appErr != nil {
		t.Fatalf("expected no error (fake success) for a filled honeypot, got %v", appErr)
	}
	if created != nil {
		t.Errorf("expected no row to be returned, got %v", created)
	}
	if len(ws.rows) != 0 {
		t.Errorf("expected no row to be created, got %d", len(ws.rows))
	}
}

func TestVisibilityRuleMet(t *testing.T) {
	cases := []struct {
		name   string
		rule   *model.VisibilityRule
		fields map[string]interface{}
		want   bool
	}{
		{name: "nil rule always holds", rule: nil, fields: map[string]interface{}{}, want: true},
		{
			name: "equals, matches", want: true,
			rule:   &model.VisibilityRule{TriggerField: "status", Operator: "equals", Value: "approved"},
			fields: map[string]interface{}{"status": "approved"},
		},
		{
			name: "equals, does not match", want: false,
			rule:   &model.VisibilityRule{TriggerField: "status", Operator: "equals", Value: "approved"},
			fields: map[string]interface{}{"status": "pending"},
		},
		{
			name: "not_equals, holds", want: true,
			rule:   &model.VisibilityRule{TriggerField: "status", Operator: "not_equals", Value: "approved"},
			fields: map[string]interface{}{"status": "pending"},
		},
		{
			name: "contains", want: true,
			rule:   &model.VisibilityRule{TriggerField: "notes", Operator: "contains", Value: "urgent"},
			fields: map[string]interface{}{"notes": "this is urgent"},
		},
		{
			name: "is_empty, holds", want: true,
			rule:   &model.VisibilityRule{TriggerField: "notes", Operator: "is_empty"},
			fields: map[string]interface{}{},
		},
		{
			name: "is_not_empty, does not hold", want: false,
			rule:   &model.VisibilityRule{TriggerField: "notes", Operator: "is_not_empty"},
			fields: map[string]interface{}{},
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

func TestSubmitForm_ConditionallyRequiredField(t *testing.T) {
	makeForm := func() *model.WorkspaceFormWithFields {
		return &model.WorkspaceFormWithFields{
			WorkspaceForm: model.WorkspaceForm{ID: "form1", WorkspaceID: "ws1", TableID: "t-order", Active: true},
			Fields: []model.WorkspaceFormField{
				{HeaderName: "status", Visible: true},
				{
					HeaderName: "rejection_reason", Visible: true, Required: true,
					VisibilityRule: &model.VisibilityRule{TriggerField: "status", Operator: "equals", Value: "rejected"},
				},
			},
		}
	}

	t.Run("trigger not met: hidden required field doesn't block submission", func(t *testing.T) {
		a := newSubmitFormTestApp(&fakeFormSubmitStore{form: makeForm()}, &fakeFormAuthCounter{})
		formData := []model.WorkspaceHeaders{{Name: "status", Value: "approved"}}
		if _, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4"); appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}
	})

	t.Run("trigger met, field missing: submission rejected", func(t *testing.T) {
		a := newSubmitFormTestApp(&fakeFormSubmitStore{form: makeForm()}, &fakeFormAuthCounter{})
		formData := []model.WorkspaceHeaders{{Name: "status", Value: "rejected"}}
		_, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4")
		if appErr == nil || appErr.ID != "workspace.form_submit_required_field" {
			t.Fatalf("expected workspace.form_submit_required_field, got %+v", appErr)
		}
	})

	t.Run("trigger met, field present: submission accepted", func(t *testing.T) {
		a := newSubmitFormTestApp(&fakeFormSubmitStore{form: makeForm()}, &fakeFormAuthCounter{})
		formData := []model.WorkspaceHeaders{
			{Name: "status", Value: "rejected"},
			{Name: "rejection_reason", Value: "Out of stock"},
		}
		if _, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4"); appErr != nil {
			t.Fatalf("unexpected error: %+v", appErr)
		}
	})
}

func TestSubmitForm_TaskDatesStoredAsDays(t *testing.T) {
	form := &model.WorkspaceFormWithFields{
		WorkspaceForm: model.WorkspaceForm{ID: "form1", WorkspaceID: "ws1", TableID: "t-order", Active: true},
		Fields: []model.WorkspaceFormField{
			{HeaderName: "start_date", FieldType: "default_date", Visible: true},
			{HeaderName: "due_date", FieldType: "default_date", Visible: true},
		},
	}

	tests := []struct {
		name      string
		start     string
		due       string
		wantErr   string
		wantStart interface{}
		wantDue   interface{}
	}{
		{name: "days", start: "2026-11-10", due: "2026-11-15", wantStart: "2026-11-10", wantDue: "2026-11-15"},
		{name: "empty", start: "", due: "2026-11-15", wantStart: nil, wantDue: "2026-11-15"},
		{name: "not a date", start: "", due: "soon", wantErr: "request.invalid"},
		{name: "start after due", start: "2026-11-16", due: "2026-11-15", wantErr: "workspace.task_dates_reversed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := &fakeFormSubmitStore{form: form}
			a := newSubmitFormTestApp(ws, &fakeFormAuthCounter{})

			formData := []model.WorkspaceHeaders{
				{Name: "start_date", Value: tt.start},
				{Name: "due_date", Value: tt.due},
			}
			_, appErr := a.SubmitForm(context.Background(), "tok", formData, testFormUser, "", "1.2.3.4")

			if tt.wantErr != "" {
				if appErr == nil || appErr.ID != tt.wantErr || appErr.Status != http.StatusBadRequest {
					t.Fatalf("got %+v, want %s/%d", appErr, tt.wantErr, http.StatusBadRequest)
				}

				return
			}

			if appErr != nil {
				t.Fatalf("unexpected error: %+v", appErr)
			}

			row := ws.rows[0]
			if row["start_date"] != tt.wantStart || row["due_date"] != tt.wantDue {
				t.Errorf("stored start %v, due %v; want %v, %v", row["start_date"], row["due_date"], tt.wantStart, tt.wantDue)
			}
		})
	}
}
