// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

type fakeDocumentStore struct {
	fakeAccessWorkspaceStore
	meta *model.TableHeaderMeta
}

func (f *fakeDocumentStore) GetTableHeaderMeta(string) (*model.TableHeaderMeta, error) {
	return f.meta, nil
}

func (f *fakeDocumentStore) GetSingleSelectOptions(_ context.Context, _ string, ids []string) (map[string]*model.TaskOrderField, error) {
	out := map[string]*model.TaskOrderField{}
	for _, id := range ids {
		out[id] = &model.TaskOrderField{ID: id, Name: map[string]string{"opt-vat": "21"}[id]}
	}

	return out, nil
}

func expression(source string) *model.FormulaSpec {
	return &model.FormulaSpec{Type: "expression", Source: source}
}

func TestADocumentRowsCalculationsAreWorkedOutFromTheSavedRow(t *testing.T) {
	ws := &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"qty":    {FieldType: "decimal"},
			"rate":   {FieldType: "decimal"},
			"vat":    {FieldType: "single select"},
			"amount": {FieldType: "calculations", Formula: expression("[qty] * [rate]")},
			"gross":  {FieldType: "calculations", Formula: expression("[amount] * (1 + [vat] / 100)")},
		},
		Links:        map[string]string{"vat": "t-vat"},
		LinkedTables: map[string]model.LinkedTableMeta{"t-vat": {SingleSelect: true}},
	}}
	a := &App{}
	a.Store.Workspace = ws

	got := documentRules{a}.Calculate(context.Background(), "t-items", []map[string]any{
		{"id": "l1", "qty": "2.00", "rate": "10.50", "vat": "opt-vat", "amount": "stale"},
	})

	if len(got) != 1 || got[0]["amount"] != "21" || got[0]["gross"] != "25.41" {
		t.Errorf("calculated %v, want amount 21 and gross 25.41, gross reading amount and the option's name", got)
	}
}

func TestADocumentsTotalIsAnAppsTotal(t *testing.T) {
	r := documentRules{}
	if got := r.Total("SUM", []any{"10.50", "2,25", nil}); got != "12.75" {
		t.Errorf("SUM = %s, want 12.75", got)
	}

	if got := r.Total("AVERAGE", []any{"1", "2"}); got != "1.5" {
		t.Errorf("AVERAGE = %s, want 1.5", got)
	}

	if got := r.Total("SUM", nil); got != "0" {
		t.Errorf("SUM of no lines = %s, want 0", got)
	}
}

func TestASavedDayIsReadAsADay(t *testing.T) {
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	if got := calculationValue(day, "date"); got != "2026-12-03" {
		t.Errorf("day read as %v", got)
	}

	if got := calculationValue("12.5", "decimal"); got != "12.50" {
		t.Errorf("decimal read as %v, want 12.50 as its column keeps it", got)
	}
}

type fakeGuardedWriteStore struct {
	*fakeTaskWriteStore
	err   error
	guard model.RowWriteGuard
}

func (f *fakeGuardedWriteStore) UpdateTaskTx(_, _, _, _, _ string, _ interface{}, _, _, _ bool, guard model.RowWriteGuard) (*map[string]interface{}, error) {
	f.guard = guard
	return nil, f.err
}

func (f *fakeGuardedWriteStore) GetTableRowByID(string, string) (map[string]interface{}, error) {
	return map[string]interface{}{"status": "open"}, nil
}

func TestARowsSaveRefusalReachesTheUser(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		id     string
	}{
		{model.ErrFieldKeptByRules, http.StatusConflict, "workspace.field_kept_by_rules"},
		{model.ErrRowChanged, http.StatusConflict, "workspace.row_changed"},
		{model.ErrFieldLocked, http.StatusForbidden, "workspace.field_locked"},
		{model.ErrValueRejected, http.StatusBadRequest, "request.invalid"},
	} {
		a, base := taskWriteApp()
		ws := &fakeGuardedWriteStore{fakeTaskWriteStore: base, err: tc.err}
		a.Store.Workspace = ws

		_, appErr := a.UpdateWorkspaceTask(context.Background(), "ws", "t-a", "task-1", "name", "Renamed", workspaceAdmin, "", false)
		if appErr == nil || appErr.Status != tc.status || appErr.ID != tc.id {
			t.Errorf("%v: got %v, want %d %s", tc.err, appErr, tc.status, tc.id)
		}

		if !ws.guard.RespectLocks {
			t.Errorf("%v: an edit without override must respect the locks once the row is locked", tc.err)
		}
	}
}

func TestAStatusMoveIsCheckedAgainFromTheStatusItWasAllowedFrom(t *testing.T) {
	a, base := taskWriteApp()
	ws := &fakeGuardedWriteStore{fakeTaskWriteStore: base, err: errors.New("stop after the write")}
	a.Store.Workspace = ws

	_, _ = a.UpdateWorkspaceTask(context.Background(), "ws", "t-a", "task-1", "status", "todo", workspaceAdmin, "", false)
	if ws.guard.StatusFrom == nil || *ws.guard.StatusFrom != "open" {
		t.Fatalf("a status move hands the store %v to check again, want the row's status open", ws.guard.StatusFrom)
	}
}

type fakeRulesStore struct {
	fakeAccessWorkspaceStore
	rules []model.WorkspaceTableRules
}

func (f *fakeRulesStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return f.rules, nil
}

func TestTheGridShowsTheFieldsADocumentsRulesKeepReadOnly(t *testing.T) {
	a := &App{}
	ws := &fakeRulesStore{rules: markedRules()}
	a.Store.Workspace = ws

	got := a.withKeptFields(context.Background(), "t-inv", map[string]string{"grand": model.FieldAccessHidden, "notes": model.FieldAccessReadOnly})
	want := map[string]string{"number": model.FieldAccessReadOnly, "grand": model.FieldAccessHidden, "notes": model.FieldAccessReadOnly}
	if !maps.Equal(got, want) {
		t.Errorf("restricted %v, want %v", got, want)
	}

	ws.rules = []model.WorkspaceTableRules{{TableID: "t-inv", Rules: markedRules()[1].Rules}}
	if got := a.withKeptFields(context.Background(), "t-inv", nil); len(got) != 0 {
		t.Errorf("a table holding no lines keeps %v, want nothing: its rules do not apply", got)
	}
}
