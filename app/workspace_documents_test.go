// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

type fakeDocumentStore struct {
	fakeAccessWorkspaceStore
	meta *model.TableHeaderMeta
}

func (f *fakeDocumentStore) TableClock(context.Context, string) (string, int64, error) {
	return model.ClockRead, 0, nil
}

func (f *fakeDocumentStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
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

type saveCtxKey struct{}

// saveCtxStore notes each read made without the save's context, which
// carries the transaction the read must go through.
type saveCtxStore struct {
	fakeDocumentStore
	missed []string
}

func (f *saveCtxStore) GetTableHeaderMeta(ctx context.Context, tableID string) (*model.TableHeaderMeta, error) {
	if ctx.Value(saveCtxKey{}) == nil {
		f.missed = append(f.missed, "fields of "+tableID)
	}

	return f.fakeDocumentStore.GetTableHeaderMeta(ctx, tableID)
}

func (f *saveCtxStore) GetSingleSelectOptions(ctx context.Context, linkedID string, ids []string) (map[string]*model.TaskOrderField, error) {
	if ctx.Value(saveCtxKey{}) == nil {
		f.missed = append(f.missed, "options of "+linkedID)
	}

	return f.fakeDocumentStore.GetSingleSelectOptions(ctx, linkedID, ids)
}

func TestTheRulesReadWithTheSavesContext(t *testing.T) {
	ws := &saveCtxStore{fakeDocumentStore: fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"vat":   {FieldType: "single select"},
			"gross": {FieldType: "calculations", Formula: expression("100 * (1 + [vat] / 100)")},
		},
		Links:        map[string]string{"vat": "t-vat"},
		LinkedTables: map[string]model.LinkedTableMeta{"t-vat": {SingleSelect: true}},
	}}}
	a := &App{}
	a.Store.Workspace = ws
	ctx := context.WithValue(context.Background(), saveCtxKey{}, true)
	rows := []map[string]any{{"id": "l1", "vat": "opt-vat"}}
	rules := documentRules{a}

	rules.RowFormulas(ctx, "t-items")
	rules.Calculate(ctx, "t-items", rows)
	rules.SetFields(ctx, "t-items", []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: "[vat]"}}}, rows)

	if len(ws.missed) > 0 {
		t.Errorf("read without the save's context: %v", ws.missed)
	}
}

func TestAStoredCalculationKeepsFifteenDigitsAsTheBrowserShowsIt(t *testing.T) {
	ws := &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"qty":   {FieldType: "decimal"},
			"rate":  {FieldType: "decimal"},
			"total": {FieldType: "calculations", Formula: expression("[qty] * [rate]")},
			"product": {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "PRODUCT", Args: []model.FormulaArg{
				{Type: "field", Value: "qty"}, {Type: "field", Value: "rate"},
			}}},
		},
	}}
	a := &App{}
	a.Store.Workspace = ws

	for _, c := range []struct{ qty, rate, want string }{{"3.5", "1.21", "4.235"}, {"0.1", "3", "0.3"}} {
		got := documentRules{a}.Calculate(context.Background(), "t-items", []map[string]any{{"id": "l1", "qty": c.qty, "rate": c.rate}})
		if got[0]["total"] != c.want || got[0]["product"] != c.want {
			t.Errorf("%s * %s stored as %q and %q, want %q", c.qty, c.rate, got[0]["total"], got[0]["product"], c.want)
		}
	}
}

func TestADocumentRowsDateFunctionsAreStoredWithTheSave(t *testing.T) {
	ws := &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"due": {FieldType: "date"},
			"days": {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "DATEDIF", Args: []model.FormulaArg{
				{Type: "const", Value: "2026-03-28"}, {Type: "field", Value: "due"}, {Type: "const", Value: `"D"`},
			}}},
			"year": {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "YEAR", Args: []model.FormulaArg{{Type: "field", Value: "due"}}}},
		},
	}}
	a := &App{}
	a.Store.Workspace = ws

	got := documentRules{a}.Calculate(context.Background(), "t-lines", []map[string]any{{"id": "l1", "due": "2026-03-30"}})

	if got[0]["days"] != "2" || got[0]["year"] != "2026" {
		t.Errorf("calculated %v, want days 2 and year 2026", got)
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

func TestALineTotalReadsEachLineAsTheBrowserDoes(t *testing.T) {
	r := documentRules{}
	cases := []struct {
		line string
		want string
	}{
		{"1,5,6", "1.56"},
		{"1.2.3", "1.2"},
		{"12 EUR", "12"},
		{"-3.5", "-3.5"},
		{"abc", "0"},
		{"-", "0"},
	}

	for _, c := range cases {
		if got := r.Total("SUM", []any{c.line}); got != c.want {
			t.Errorf("SUM of %q = %s, want %s", c.line, got, c.want)
		}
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

func (f *fakeGuardedWriteStore) UpdateTaskTx(_ context.Context, _, _, _, _, _ string, _ interface{}, _, _, _ bool, guard model.RowWriteGuard, _ string) (*map[string]interface{}, error) {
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
	want = map[string]string{"number": model.FieldAccessReadOnly}
	if got := a.withKeptFields(context.Background(), "t-inv", nil); !maps.Equal(got, want) {
		t.Errorf("a table holding no lines keeps %v, want %v: its numbering, not totals over no lines", got, want)
	}
}

func TestTheGridSaysWhichRuleFillsAKeptField(t *testing.T) {
	a := &App{}
	rules := markedRules()
	rules[1].Rules.SetFields = []model.TableSetField{dueRule("[net]")}
	a.Store.Workspace = &fakeRulesStore{rules: rules}

	headers := []model.WorkspaceHeaders{{Name: "number"}, {Name: "grand"}, {Name: "due_date"}, {Name: "notes"}, {Name: "net"}}
	got := a.markKeptHeaders(context.Background(), "t-inv", headers, map[string]string{"notes": model.FieldAccessReadOnly})

	want := map[string]string{"number": "numbering", "grand": "calculated", "due_date": "calculated", "notes": "", "net": ""}
	for _, h := range got {
		if h.FilledBy != want[h.Name] || h.ReadOnly != (h.Name != "net") {
			t.Errorf("%s: read-only %v, filled by %q; want filled by %q", h.Name, h.ReadOnly, h.FilledBy, want[h.Name])
		}
	}

	lines := a.markKeptHeaders(context.Background(), "t-items", []model.WorkspaceHeaders{{Name: "rate"}, {Name: "qty"}}, nil)
	if lines[0].FilledBy != "fetch" || lines[0].FilledFrom != "product" || !lines[0].ReadOnly || lines[1].ReadOnly {
		t.Errorf("lines headers %+v, want rate fetched through product, qty editable", lines)
	}
}

func TestTheGridMarksTheLinkOfALineToItsDocument(t *testing.T) {
	a := &App{}
	a.Store.Workspace = &fakeRulesStore{rules: markedRules()}

	got := a.markLinesParent(context.Background(), "t-items", []model.WorkspaceHeaders{{Name: "invoice"}, {Name: "product"}})
	if !got[0].LinesParent || got[1].LinesParent {
		t.Errorf("headers %+v, want the invoice link marked as the line's document, not the product", got)
	}

	if got := a.markLinesParent(context.Background(), "t-inv", []model.WorkspaceHeaders{{Name: "invoice"}}); got[0].LinesParent {
		t.Errorf("a table that holds no lines marks %+v", got)
	}
}

type fakeDocumentStateStore struct {
	*fakeTaskWriteStore
	err    error
	to     string
	locked bool
}

func (f *fakeDocumentStateStore) AnyRowLocked(context.Context, string, []string) (bool, error) {
	return f.locked, nil
}

func (f *fakeDocumentStateStore) SetDocumentState(_ context.Context, _, _, to, _ string) (*model.DocumentState, error) {
	f.to = to
	if f.err != nil {
		return nil, f.err
	}

	return &model.DocumentState{Kind: "document", State: to}, nil
}

func TestADocumentsMoveRefusalReachesTheUser(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		id     string
	}{
		{model.ErrNotADocument, http.StatusBadRequest, "workspace.not_a_document"},
		{model.ErrDocumentStateMove, http.StatusConflict, "workspace.document_state_move"},
		{model.ErrDocumentClosed, http.StatusConflict, "workspace.document_closed"},
	} {
		a, base := taskWriteApp()
		a.Store.Workspace = &fakeDocumentStateStore{fakeTaskWriteStore: base, err: tc.err}
		a.Store.Storage = &fakeFormStorageStore{}

		_, appErr := a.MoveDocument(context.Background(), "ws", "t-a", "task-1", model.DocumentSubmitted, workspaceAdmin)
		if appErr == nil || appErr.Status != tc.status || appErr.ID != tc.id {
			t.Errorf("%v: got %v, want %d %s", tc.err, appErr, tc.status, tc.id)
		}
	}

	a, base := taskWriteApp()
	ws := &fakeDocumentStateStore{fakeTaskWriteStore: base}
	a.Store.Workspace = ws
	if _, appErr := a.MoveDocument(context.Background(), "ws", "t-a", "task-1", model.DocumentDraft, workspaceAdmin); appErr == nil || appErr.Status != http.StatusBadRequest || ws.to != "" {
		t.Errorf("a move back to draft: %v, want 400 before the store", appErr)
	}

	if _, appErr := a.MoveDocument(context.Background(), "ws", "t-a", "task-1", model.DocumentCancelled, workspaceAdmin); appErr != nil || ws.to != model.DocumentCancelled {
		t.Errorf("cancel: %v, store asked %q", appErr, ws.to)
	}
}

func TestALockedDocumentMovesForWhoMayEditTheRow(t *testing.T) {
	member := model.User{ID: "member", Role: model.SystemUserRoleId}
	for _, tc := range []struct {
		name        string
		permissions []string
		ok          bool
	}{
		{"no update rights", []string{model.PermissionViewGrid}, false},
		{"update rights alone", []string{model.PermissionUpdateTask}, true},
		{"the grant to edit locked fields", []string{model.PermissionUpdateTask, model.PermissionEditLockedFields}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, base := taskWriteApp()
			base.fakeAccessWorkspaceStore = fakeAccessWorkspaceStore{
				memberRoleName: "member",
				roles:          []model.ProjectWorkspaceRole{{Name: "member", Permissions: tc.permissions}},
			}
			ws := &fakeDocumentStateStore{fakeTaskWriteStore: base, locked: true}
			a.Store.Workspace = ws

			_, appErr := a.MoveDocument(context.Background(), "ws", "t-a", "task-1", model.DocumentCancelled, member)
			if tc.ok && (appErr != nil || ws.to != model.DocumentCancelled) {
				t.Fatalf("got %v, store asked %q; want the document cancelled", appErr, ws.to)
			}

			if !tc.ok && (appErr == nil || appErr.ID != "workspace.forbidden" || ws.to != "") {
				t.Fatalf("got %v, store asked %q; want workspace.forbidden before the store", appErr, ws.to)
			}
		})
	}
}

func (f *fakeDocumentStateStore) AmendDocument(_ context.Context, _, _, _, _ string, _ model.AttachmentCopier) (*model.DocumentRef, error) {
	if f.err != nil {
		return nil, f.err
	}

	return &model.DocumentRef{ID: "copy-1", Name: "INV-1-1"}, nil
}

func TestAnAmendmentsRefusalReachesTheUser(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		id     string
	}{
		{model.ErrNotADocument, http.StatusBadRequest, "workspace.not_a_document"},
		{model.ErrDocumentNotCancelled, http.StatusConflict, "workspace.document_not_cancelled"},
	} {
		a, base := taskWriteApp()
		a.Store.Workspace = &fakeDocumentStateStore{fakeTaskWriteStore: base, err: tc.err}
		a.Store.Storage = &fakeFormStorageStore{}

		_, appErr := a.AmendDocument(context.Background(), "ws", "t-a", "task-1", workspaceAdmin)
		if appErr == nil || appErr.Status != tc.status || appErr.ID != tc.id {
			t.Errorf("%v: got %v, want %d %s", tc.err, appErr, tc.status, tc.id)
		}
	}

	a, base := taskWriteApp()
	a.Store.Workspace = &fakeDocumentStateStore{fakeTaskWriteStore: base}
	a.Store.Storage = &fakeFormStorageStore{}
	if got, appErr := a.AmendDocument(context.Background(), "ws", "t-a", "task-1", workspaceAdmin); appErr != nil || got.Name != "INV-1-1" {
		t.Errorf("amend: %v, %v", got, appErr)
	}
}

func TestAClosedDocumentsEditIsRefusedWithItsReason(t *testing.T) {
	a, base := taskWriteApp()
	a.Store.Workspace = &fakeGuardedWriteStore{fakeTaskWriteStore: base, err: model.ErrDocumentClosed}

	_, appErr := a.UpdateWorkspaceTask(context.Background(), "ws", "t-a", "task-1", "name", "Renamed", workspaceAdmin, "", false)
	if appErr == nil || appErr.Status != http.StatusConflict || appErr.ID != "workspace.document_closed" {
		t.Errorf("got %v, want 409 workspace.document_closed", appErr)
	}
}

func TestARowsHistoryNamesItsFieldsAndOptions(t *testing.T) {
	ws := &fakeAppSubmitStore{
		headerMeta: &model.TableHeaderMeta{
			Fields: map[string]model.WorkspaceFieldData{
				"cqty":    {Name: "cqty", DisplayName: "Qty", FieldType: "number"},
				"cstage":  {Name: "cstage", DisplayName: "Stage", FieldType: "single select"},
				"cstatus": {Name: "cstatus", DisplayName: "Status", FieldType: "status"},
			},
			Links: map[string]string{"cstage": "l-stage", "cstatus": "l-status"},
		},
		options:     []string{"o-new", "o-paid"},
		optionNames: map[string]string{"o-new": "New", "o-paid": "Paid"},
	}
	a := newSubmitAppTestApp(ws, &fakeAuthCounter{})

	comments := []model.TaskComment{
		{ActivityType: model.ActivityTaskCreated},
		{ActivityType: model.ActivityTaskChanged, Changes: &model.RowChanges{Fields: []model.FieldChange{
			{Field: "cqty", Old: "10", New: "20"},
			{Field: "cstage", Old: "o-new", New: "o-paid"},
			{Field: "cstatus", Old: nil, New: "o-gone"},
			{Field: "cdropped", Old: "a", New: "b"},
		}}},
	}
	a.nameChangedFields(context.Background(), "t-a", comments)

	var got []string
	for _, c := range comments[1].Changes.Fields {
		got = append(got, fmt.Sprintf("%s: %v → %v", c.Name, c.Old, c.New))
	}

	want := []string{"Qty: 10 → 20", "Stage: New → Paid", "Status: <nil> → o-gone", "cdropped: a → b"}
	if !slices.Equal(got, want) {
		t.Errorf("history %q, want %q", got, want)
	}
}

type setFieldVector struct {
	Name   string         `json:"name"`
	Source string         `json:"source"`
	Fields map[string]any `json:"fields"`
	Want   string         `json:"want"`
}

// The vectors are shared with setFields.spec.js, which works them out as the
// app page previews them.
func TestASetFieldRuleGivesTheDayTheBrowserShows(t *testing.T) {
	raw, err := os.ReadFile("testdata/set_field_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []setFieldVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	a := &App{}
	a.Store.Workspace = &fakeDocumentStore{meta: &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
		"invoice_date": {FieldType: "date"},
		"payment_days": {FieldType: "number"},
	}}}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			rules := []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: v.Source}}}
			got := documentRules{a}.SetFields(context.Background(), "t-inv", rules, []map[string]any{v.Fields})[0]["due_date"]

			want := any(v.Want)
			if v.Want == "" {
				want = nil
			}

			if got != want {
				t.Errorf("got %#v, want %#v", got, want)
			}
		})
	}
}

type amendLinesStore struct {
	*fakeDocumentStateStore
	amended bool
}

func (f *amendLinesStore) GetLinesOf(context.Context, string, []string) ([]model.RowsDelete, error) {
	return []model.RowsDelete{{TableID: "t-items", TaskIDs: []string{"item-1"}}}, nil
}

func (f *amendLinesStore) AmendDocument(ctx context.Context, workspaceID, tableID, taskID, userID string, files model.AttachmentCopier) (*model.DocumentRef, error) {
	f.amended = true
	return f.fakeDocumentStateStore.AmendDocument(ctx, workspaceID, tableID, taskID, userID, files)
}

type noCreateOnAccess struct {
	openAccess
	table string
}

func (n noCreateOnAccess) CanPerformRowAction(tableID, _, action string) bool {
	return tableID != n.table || action != model.PermissionCreateTask
}

func TestAnAmendmentNeedsTheRightToAddItsLines(t *testing.T) {
	a, base := taskWriteApp()
	ws := &amendLinesStore{fakeDocumentStateStore: &fakeDocumentStateStore{fakeTaskWriteStore: base}}
	a.Store.Workspace = ws
	a.Store.Storage = &fakeFormStorageStore{}
	a.WorkspaceRoles = fixedRoles{noCreateOnAccess{table: "t-items"}}

	_, appErr := a.AmendDocument(context.Background(), "ws", "t-a", "task-1", workspaceAdmin)
	if appErr == nil || appErr.Status != http.StatusForbidden || ws.amended {
		t.Errorf("got %v, amended %v; want 403 before the store copies the items", appErr, ws.amended)
	}
}

func TestADocumentIsSubmittedThenCancelledAndNothingElse(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		closed   bool
		activity string
		err      error
	}{
		{model.DocumentDraft, model.DocumentSubmitted, false, model.ActivityDocumentSubmitted, nil},
		{model.DocumentSubmitted, model.DocumentCancelled, false, model.ActivityDocumentCancelled, nil},
		{model.DocumentDraft, model.DocumentCancelled, false, "", model.ErrDocumentStateMove},
		{model.DocumentSubmitted, model.DocumentSubmitted, false, "", model.ErrDocumentStateMove},
		{model.DocumentSubmitted, model.DocumentDraft, false, "", model.ErrDocumentStateMove},
		{model.DocumentCancelled, model.DocumentDraft, false, "", model.ErrDocumentStateMove},
		{model.DocumentCancelled, model.DocumentSubmitted, false, "", model.ErrDocumentStateMove},
		{model.DocumentDraft, model.DocumentSubmitted, true, "", model.ErrDocumentClosed},
	} {
		activity, err := documentRules{}.MoveDocument(tc.from, tc.to, tc.closed)
		if activity != tc.activity || !errors.Is(err, tc.err) {
			t.Errorf("%s -> %s (closed %v): %q, %v; want %q, %v", tc.from, tc.to, tc.closed, activity, err, tc.activity, tc.err)
		}
	}
}

func TestASaveKeepsOneHistoryEntryForEachRowItChangedButNotForANewOne(t *testing.T) {
	got, err := documentRules{}.SaveActivities([]model.SavedRow{
		{TableID: "t-inv", ID: "p1", Changes: model.RowChanges{LinesAdded: []string{"L2"}}},
		{TableID: "t-items", ID: "l1", Changes: model.RowChanges{Fields: []model.FieldChange{{Field: "qty", Old: "1", New: "2"}}}},
		{TableID: "t-items", ID: "l2", Added: true, Changes: model.RowChanges{Fields: []model.FieldChange{{Field: "qty", Old: nil, New: "1"}}}},
		{TableID: "t-items", ID: "l3"},
	})
	want := []model.SaveActivity{
		{TableID: "t-inv", ItemID: "p1", Kind: model.ActivityTaskChanged, Parameters: `{"lines_added":["L2"]}`},
		{TableID: "t-items", ItemID: "l1", Kind: model.ActivityTaskChanged, Parameters: `{"fields":[{"field":"qty","old":"1","new":"2"}]}`},
	}

	if err != nil || !slices.Equal(got, want) {
		t.Errorf("history entries %+v (%v), want %+v", got, err, want)
	}
}

func TestOnlyACancelledDocumentIsAmendedKeepingBothNumbers(t *testing.T) {
	for _, state := range []string{"", model.DocumentDraft, model.DocumentSubmitted} {
		if err := (documentRules{}).AmendDocument(state); !errors.Is(err, model.ErrDocumentNotCancelled) {
			t.Errorf("amend of a document %q: %v, want ErrDocumentNotCancelled", state, err)
		}
	}

	if err := (documentRules{}).AmendDocument(model.DocumentCancelled); err != nil {
		t.Errorf("amend of a cancelled document: %v", err)
	}

	got := documentRules{}.AmendActivities(model.DocumentRef{ID: "p1", Name: "INV-1"}, model.DocumentRef{ID: "p2", Name: "INV-1-1"})
	want := []model.DocumentActivity{
		{ItemID: "p2", Kind: model.ActivityDocumentAmended, Param: "from", Value: "INV-1"},
		{ItemID: "p1", Kind: model.ActivityDocumentAmendedInto, Param: "to", Value: "INV-1-1"},
	}

	if !slices.Equal(got, want) {
		t.Errorf("amendment history %+v, want %+v", got, want)
	}
}
