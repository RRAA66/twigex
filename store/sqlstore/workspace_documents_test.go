// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// sumRules totals by adding up and works out one calculation: a line's
// "doubled" is twice its amount.
type sumRules struct{ calculated *int }

func (r sumRules) Total(_ string, values []any) string {
	var sum float64
	for _, v := range values {
		if v != nil {
			f, _ := strconv.ParseFloat(fmt.Sprint(v), 64)
			sum += f
		}
	}

	return strconv.FormatFloat(sum, 'f', -1, 64)
}

func (r sumRules) Calculate(_ context.Context, tableID string, rows []map[string]any) []map[string]string {
	out := make([]map[string]string, len(rows))
	for i, row := range rows {
		out[i] = map[string]string{}
		if tableID != "t-items" {
			continue
		}

		*r.calculated++
		amount, _ := strconv.ParseFloat(fmt.Sprint(row["amount"]), 64)
		out[i]["doubled"] = strconv.FormatFloat(amount*2, 'f', -1, 64)
	}

	return out
}

func (r sumRules) RowFormulas(context.Context, string) []string {
	return nil
}

// MoveDocument, AmendDocument and AmendActivities allow the moves and keep
// the entries the App Builder's rules do.
func (r sumRules) MoveDocument(from, to string, closed bool) (string, error) {
	if from == model.DocumentDraft && closed {
		return "", model.ErrDocumentClosed
	}

	switch {
	case from == model.DocumentDraft && to == model.DocumentSubmitted:
		return model.ActivityDocumentSubmitted, nil
	case from == model.DocumentSubmitted && to == model.DocumentCancelled:
		return model.ActivityDocumentCancelled, nil
	}

	return "", model.ErrDocumentStateMove
}

func (r sumRules) AmendDocument(state string) error {
	if state != model.DocumentCancelled {
		return model.ErrDocumentNotCancelled
	}

	return nil
}

func (r sumRules) AmendActivities(from, into model.DocumentRef) []model.DocumentActivity {
	return []model.DocumentActivity{
		{ItemID: into.ID, Kind: model.ActivityDocumentAmended, Param: "from", Value: from.Name},
		{ItemID: from.ID, Kind: model.ActivityDocumentAmendedInto, Param: "to", Value: into.Name},
	}
}

// SetFields reads a rule's formula as the field whose number of days after
// 2026-01-01 is the date; a blank gives none.
func (r sumRules) SaveActivities(rows []model.SavedRow) ([]model.SaveActivity, error) {
	var entries []model.SaveActivity
	for _, row := range rows {
		changes := row.Changes
		if row.Added || len(changes.Fields) == 0 && len(changes.LinesAdded) == 0 && len(changes.LinesRemoved) == 0 {
			continue
		}

		parameters, err := json.Marshal(changes)
		if err != nil {
			return nil, err
		}

		entries = append(entries, model.SaveActivity{TableID: row.TableID, ItemID: row.ID, Kind: model.ActivityTaskChanged, Parameters: string(parameters)})
	}

	return entries, nil
}

func (r sumRules) SetFields(_ context.Context, _ string, rules []model.TableSetField, rows []map[string]any) []map[string]any {
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		out[i] = map[string]any{}
		for _, rule := range rules {
			days, err := strconv.ParseFloat(fmt.Sprint(row[rule.Formula.Source]), 64)
			if err != nil {
				out[i][rule.Field] = nil
				continue
			}

			out[i][rule.Field] = time.Date(2026, 1, 1+int(days), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		}
	}

	return out
}

// setupDocuments is setupInvoiceLines with invoices totalling their lines'
// amounts into net and numbering themselves, and l1, l2 lines of p1.
func setupDocuments(t *testing.T, mark bool) (*workspaceRepository, *int) {
	t.Helper()
	w := setupInvoiceLines(t, mark)
	cleanTables(t, "workspace_field_sequences", "workspace_row_locks", "workspace_document_states")
	mustExec(t, "ALTER TABLE zz_inv ADD COLUMN number TEXT NULL")
	mustExec(t, "ALTER TABLE zz_items ADD COLUMN doubled TEXT NULL")

	calculated := 0
	w.SetDocumentRules(sumRules{&calculated})

	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-inv", WorkspaceID: "ws", Rules: model.TableRules{
		Totals:     []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}},
		AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "INV-", Padding: 4},
	}})
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range []string{"l1", "l2"} {
		if err := linkLine(w, line, []string{"p1"}, nil); err != nil {
			t.Fatalf("link %s: %v", line, err)
		}
	}

	return w, &calculated
}

func cell(t *testing.T, table, id, field string) string {
	t.Helper()
	var v *string
	if err := testDB.QueryRow("SELECT `"+field+"` FROM `"+table+"` WHERE id = ?", id).Scan(&v); err != nil {
		t.Fatal(err)
	}

	if v == nil {
		return ""
	}

	return *v
}

func setAmount(w *workspaceRepository, line, amount string) error {
	_, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", line, "amount", amount, amount, true, false, false, model.RowWriteGuard{}, "")
	return err
}

func TestALineEditSavesItsParent(t *testing.T) {
	w, _ := setupDocuments(t, true)

	if got := cell(t, "zz_inv", "p1", "net"); got != "30" {
		t.Fatalf("net after linking l1, l2 is %q, want 30", got)
	}

	if err := setAmount(w, "l1", "15"); err != nil {
		t.Fatalf("edit: %v", err)
	}

	if got := cell(t, "zz_inv", "p1", "net"); got != "35" {
		t.Errorf("net after l1 = 15 is %q, want 35", got)
	}

	if got := cell(t, "zz_items", "l1", "doubled"); got != "30" {
		t.Errorf("l1 doubled %q, want 30: its calculation is stored on save", got)
	}

	if got := cell(t, "zz_inv", "p2", "net"); got != "" {
		t.Errorf("p2 net %q, want it untouched", got)
	}
}

func TestDeletingALineSavesItsParent(t *testing.T) {
	w, _ := setupDocuments(t, true)

	if _, err := w.DeleteTaskTx(context.Background(), "t-items", "zz_items", "", false, []string{"l2"}, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}

	if got := cell(t, "zz_inv", "p1", "net"); got != "10" {
		t.Errorf("net after deleting l2 is %q, want 10", got)
	}
}

func TestAFieldTheRulesKeepIsRefused(t *testing.T) {
	w, _ := setupDocuments(t, true)

	for _, field := range []string{"net", "number"} {
		_, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p1", field, "5", "5", true, false, false, model.RowWriteGuard{}, "")
		if !errors.Is(err, model.ErrFieldKeptByRules) {
			t.Errorf("edit of %s: %v, want ErrFieldKeptByRules", field, err)
		}
	}

	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p1", "name", "Renamed", "Renamed", true, false, false, model.RowWriteGuard{}, ""); err != nil {
		t.Errorf("edit of a field the rules leave alone: %v", err)
	}
}

func TestAParentAddedInTheGridIsNumbered(t *testing.T) {
	w, _ := setupDocuments(t, true)

	for i, id := range []string{"p3", "p4"} {
		if _, err := w.CreateTask(context.Background(), "ws", "t-inv", "New", "u1", "", id, 1, nil); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}

		if got, want := cell(t, "zz_inv", id, "number"), fmt.Sprintf("INV-%04d", i+1); got != want {
			t.Errorf("%s number %q, want %q", id, got, want)
		}
	}
}

func TestAFetchRuleFillsFromTheLinkedRecordOnALinkChange(t *testing.T) {
	w, _ := setupDocuments(t, true)
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice",
		Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "number", LinkField: "invoice", Col: "name"}}}})
	if err != nil {
		t.Fatal(err)
	}

	if err := linkLine(w, "l3", []string{"p2"}, nil); err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_items", "l3", "number"); got != "Invoice p2" {
		t.Errorf("l3 number %q, want the name of the invoice it picks", got)
	}

	if got := cell(t, "zz_inv", "p2", "net"); got != "30" {
		t.Errorf("p2 net %q, want 30 once l3 is its line", got)
	}
}

func TestARowOfATableOutsideDocumentsIsNumberedAndNamedInTheGrid(t *testing.T) {
	w, _ := setupDocuments(t, false)
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-inv", WorkspaceID: "ws", Rules: model.TableRules{
		AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "INV-", Padding: 4},
		NameFrom:   &model.TableNameFrom{Field: "number"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	for id, name := range map[string]string{"p3": "", "p4": "Typed"} {
		if _, err := w.CreateTask(context.Background(), "ws", "t-inv", name, "u1", "", id, 1, nil); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}

	if got := cell(t, "zz_inv", "p3", "name"); got != cell(t, "zz_inv", "p3", "number") || !strings.HasPrefix(got, "INV-") {
		t.Errorf("p3 name %q, want its number %q", got, cell(t, "zz_inv", "p3", "number"))
	}

	if got := cell(t, "zz_inv", "p4", "name"); got != "Typed" || cell(t, "zz_inv", "p4", "number") == "" {
		t.Errorf("p4 name %q number %q, want the typed name kept and a number", got, cell(t, "zz_inv", "p4", "number"))
	}
}

func TestAFetchAndANameFromALinkFillARowOfATableOutsideDocuments(t *testing.T) {
	w, _ := setupDocuments(t, false)
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", Rules: model.TableRules{
		FetchFrom: []model.TableFetchRule{{Field: "number", LinkField: "invoice", Col: "name"}},
		NameFrom:  &model.TableNameFrom{Field: "invoice"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.CreateTask(context.Background(), "ws", "t-items", "", "u1", "", "l5", 1, nil); err != nil {
		t.Fatal(err)
	}

	if err := linkLine(w, "l5", []string{"p2"}, nil); err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_items", "l5", "number"); got != "Invoice p2" {
		t.Errorf("l5 number %q, want the name of the invoice it picks", got)
	}

	if got := cell(t, "zz_items", "l5", "name"); got != "Invoice p2" {
		t.Errorf("l5 name %q, want the name of the invoice it links", got)
	}

	if got := cell(t, "zz_items", "l1", "name"); got != "Item 1" {
		t.Errorf("l1 name %q, want a named row left as it is", got)
	}
}

func TestATableOutsideDocumentsIsSavedAsBefore(t *testing.T) {
	w, calculated := setupDocuments(t, false)

	if err := setAmount(w, "l1", "15"); err != nil {
		t.Fatalf("edit: %v", err)
	}

	if *calculated != 0 {
		t.Errorf("worked out %d calculations on a table outside documents", *calculated)
	}

	if got := cell(t, "zz_inv", "p1", "net"); got != "" {
		t.Errorf("net %q, want no totals for unmarked lines", got)
	}

	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p1", "net", "5", "5", true, false, false, model.RowWriteGuard{}, ""); err != nil {
		t.Errorf("edit of net on an unmarked table: %v", err)
	}
}

func TestTheGuardIsCheckedWithTheRowLocked(t *testing.T) {
	w, _ := setupDocuments(t, false)
	mustExec(t, "UPDATE zz_items SET status = 'open' WHERE id = 'l1'")
	mustExec(t, "INSERT INTO workspace_row_locks (id, workspace_id, table_id, row_id, field_name, created_at) VALUES ('k1', 'ws', 't-items', 'l1', 'amount', 1)")

	_, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "amount", "1", "1", true, false, false, model.RowWriteGuard{RespectLocks: true}, "")
	if !errors.Is(err, model.ErrFieldLocked) {
		t.Errorf("edit of a locked field: %v, want ErrFieldLocked", err)
	}

	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "amount", "1", "1", true, false, false, model.RowWriteGuard{}, ""); err != nil {
		t.Errorf("edit anyway: %v", err)
	}

	from := "done"
	_, err = w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "status", "closed", "closed", true, false, false, model.RowWriteGuard{StatusFrom: &from}, "")
	if !errors.Is(err, model.ErrRowChanged) {
		t.Errorf("move from a status the row no longer has: %v, want ErrRowChanged", err)
	}

	from = "open"
	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "status", "closed", "closed", true, false, false, model.RowWriteGuard{StatusFrom: &from}, ""); err != nil {
		t.Errorf("move from the row's status: %v", err)
	}
}

func TestTwoLineEditsAtOnceLeaveTheRightTotal(t *testing.T) {
	w, _ := setupDocuments(t, true)

	errs := make(chan error, 2)
	for _, line := range []string{"l1", "l2"} {
		go func() { errs <- setAmount(w, line, "100") }()
	}

	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}

	if got := cell(t, "zz_inv", "p1", "net"); got != "200" {
		t.Errorf("net %q after both lines became 100, want 200", got)
	}
}

func TestATenThousandLineDocumentSavesFast(t *testing.T) {
	w, _ := setupDocuments(t, true)

	const n = 10000
	var lines, places strings.Builder
	for i := range n {
		sep := ","
		if i == 0 {
			sep = ""
		}

		fmt.Fprintf(&lines, "%s('big%d', 'Big %d', 1, %d, 0)", sep, i, i, i)
		fmt.Fprintf(&places, "%s('big%d', 't-items', 'p2', %d)", sep, i, i+1)
	}

	mustExec(t, "INSERT INTO zz_items (id, name, amount, created_at, deleted_at) VALUES "+lines.String())
	mustExec(t, "INSERT INTO workspace_line_positions (row_id, table_id, parent_id, position) VALUES "+places.String())

	start := time.Now()
	if err := setAmount(w, "big5", "2"); err != nil {
		t.Fatal(err)
	}

	took := time.Since(start)
	t.Logf("a line edit of a %d-line document took %v", n, took)

	if got := cell(t, "zz_inv", "p2", "net"); got != strconv.Itoa(n+1) {
		t.Errorf("net %q, want %d", got, n+1)
	}

	if took > 3*time.Second {
		t.Errorf("a line edit of a %d-line document took %v", n, took)
	}
}

func TestAnAppSubmissionStoresWhatTheSaveWorksOut(t *testing.T) {
	w, _ := setupDocuments(t, true)
	write := model.AppSessionWrite{
		Session: model.WorkspaceAppSession{ID: "s1", AppID: "app", SubmittedBy: "u1", SubmittedAt: 100},
		Rows: []model.AppRowWrite{{ID: "p9", WorkspaceID: "ws", TableID: "t-inv", TableName: "zz_inv", CreatedAt: 100,
			Values: map[string]any{"name": "New", "net": "999"}}},
	}

	for i, id := range []string{"n1", "n2"} {
		write.Rows = append(write.Rows, model.AppRowWrite{
			ID: id, WorkspaceID: "ws", TableID: "t-items", TableName: "zz_items", CreatedAt: 100,
			Values: map[string]any{"name": id, "amount": strconv.Itoa(5 * (i + 1))}, Links: map[string][]string{"invoice": {"p9"}},
		})
	}

	if err := w.CreateAppSession(context.Background(), write); err != nil {
		t.Fatalf("CreateAppSession: %v", err)
	}

	if got := cell(t, "zz_inv", "p9", "net"); got != "15" {
		t.Errorf("net %q, want 15 worked out from the lines saved, not the 999 sent", got)
	}

	if got := cell(t, "zz_items", "n2", "doubled"); got != "20" {
		t.Errorf("n2 doubled %q, want 20", got)
	}

	if got := cell(t, "zz_inv", "p9", "number"); got != "INV-0001" {
		t.Errorf("number %q, want INV-0001 from the table's rule", got)
	}
}

func TestAnAppSubmissionTotalsBlankLinesToZero(t *testing.T) {
	w, _ := setupDocuments(t, true)
	write := model.AppSessionWrite{
		Session: model.WorkspaceAppSession{ID: "s1", AppID: "app", SubmittedBy: "u1", SubmittedAt: 100},
		Rows: []model.AppRowWrite{
			{ID: "p9", WorkspaceID: "ws", TableID: "t-inv", TableName: "zz_inv", CreatedAt: 100, Values: map[string]any{"name": "New"}},
			{ID: "n1", WorkspaceID: "ws", TableID: "t-items", TableName: "zz_items", CreatedAt: 100,
				Values: map[string]any{"name": "n1"}, Links: map[string][]string{"invoice": {"p9"}}},
		},
	}

	if err := w.CreateAppSession(context.Background(), write); err != nil {
		t.Fatalf("CreateAppSession: %v", err)
	}

	if got := cell(t, "zz_inv", "p9", "net"); got != "0" {
		t.Errorf("net %q, want 0 over a line without an amount, as apps stored it", got)
	}

	if _, err := w.CreateTask(context.Background(), "ws", "t-inv", "Grid", "u1", "", "p8", 1, nil); err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_inv", "p8", "net"); got != "" {
		t.Errorf("net %q, want none for a row added without lines", got)
	}
}

func TestAFormAddingALineSavesItsParent(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_form_submissions", "workspace_forms")
	mustExec(t, `INSERT INTO workspace_forms (id, workspace_id, table_id, name, public_token, active, created_by, created_at, updated_at)
		VALUES ('form', 'ws', 't-items', 'Lines', 'tok-lines', 1, 'u1', 1, 1)`)

	task := model.FormTask{ID: "f1", CreatedAt: 1, Values: map[string]any{"name": "From a form", "amount": "7"}, Links: map[string][]string{"invoice": {"p1"}}}
	if _, err := w.CreateFormTask(context.Background(), "ws", "t-items", task, model.WorkspaceFormSubmission{ID: "fs1", FormID: "form", TaskID: "f1", SubmittedAt: 1}); err != nil {
		t.Fatalf("CreateFormTask: %v", err)
	}

	if got := cell(t, "zz_inv", "p1", "net"); got != "37" {
		t.Errorf("net %q, want 37 with the form's line", got)
	}
}

// refreshAll stores the table's values again in batches of two rows.
func refreshAll(t *testing.T, w *workspaceRepository, tableID string, fields ...string) int {
	t.Helper()
	batches := 0
	for after := ""; ; batches++ {
		next, err := w.RefreshStoredValues(context.Background(), tableID, fields, after, 2)
		if err != nil {
			t.Fatalf("refresh after %q: %v", after, err)
		}

		if next == "" {
			return batches
		}

		after = next
	}
}

func TestStoredValuesAreWorkedOutAgainButNotOfAClosedDocument(t *testing.T) {
	w, _ := setupDocuments(t, true)
	mustExec(t, "ALTER TABLE zz_inv ADD COLUMN dsum TEXT NULL")
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-inv", WorkspaceID: "ws", Rules: model.TableRules{
		Totals: []model.TableTotalRule{{TargetField: "dsum", LinesTableID: "t-items", SourceField: "doubled", Op: "SUM"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if err := linkLine(w, "l3", []string{"p2"}, nil); err != nil {
		t.Fatal(err)
	}

	mustExec(t, "UPDATE zz_items SET doubled = '1'")
	mustExec(t, "UPDATE zz_inv SET dsum = NULL")
	mustExec(t, "UPDATE zz_items SET deleted_at = 5 WHERE id = 'l4'")
	mustExec(t, "INSERT INTO workspace_document_states (row_id, table_id, state, changed_by, changed_at) VALUES ('p1', 't-inv', 'submitted', 'u1', 1)")

	if got := refreshAll(t, w, "t-items", "doubled"); got != 2 {
		t.Errorf("%d batches of two for 3 live rows, want 2", got)
	}

	for line, want := range map[string]string{"l1": "1", "l2": "1", "l3": "60", "l4": "1"} {
		if got := cell(t, "zz_items", line, "doubled"); got != want {
			t.Errorf("%s doubled %q, want %q", line, got, want)
		}
	}

	if got := cell(t, "zz_inv", "p2", "dsum"); got != "60" {
		t.Errorf("p2 dsum %q, want 60: its line changed, so its total follows", got)
	}

	if got := cell(t, "zz_inv", "p1", "dsum"); got != "" {
		t.Errorf("p1 dsum %q, want the submitted document untouched", got)
	}
}

func TestStoredValuesOfATableOutsideDocumentsAreWorkedOutAgain(t *testing.T) {
	w, _ := setupDocuments(t, false)

	refreshAll(t, w, "t-items", "doubled")

	for line, want := range map[string]string{"l1": "20", "l2": "40", "l3": "60", "l4": "80"} {
		if got := cell(t, "zz_items", line, "doubled"); got != want {
			t.Errorf("%s doubled %q, want %q", line, got, want)
		}
	}
}

// day reads a row's due date as YYYY-MM-DD.
func day(t *testing.T, table, id string) string {
	t.Helper()

	return strings.TrimSuffix(cell(t, table, id, "due_date"), "T00:00:00Z")
}

// dueFrom sets the table's rules to a due date the given field's days after
// 2026-01-01, keeping the totals and numbering of setupDocuments.
func dueFrom(t *testing.T, w *workspaceRepository, tableID, field string) {
	t.Helper()
	rules := model.TableRules{SetFields: []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: field}}}}
	if tableID == "t-inv" {
		rules.Totals = []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}}
	}

	if err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: tableID, WorkspaceID: "ws", Rules: rules}); err != nil {
		t.Fatal(err)
	}
}

func TestASetFieldRuleSetsTheDateOnEverySaveOfADraft(t *testing.T) {
	w, _ := setupDocuments(t, true)
	dueFrom(t, w, "t-inv", "net")

	if err := setAmount(w, "l1", "15"); err != nil {
		t.Fatal(err)
	}

	if got := day(t, "zz_inv", "p1"); got != "2026-02-05" {
		t.Errorf("p1 due %q after its net became 35, want 2026-02-05", got)
	}

	mustExec(t, "UPDATE zz_inv SET due_date = '2020-01-01' WHERE id = 'p2'")
	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p2", "name", "Renamed", "Renamed", true, false, false, model.RowWriteGuard{}, ""); err != nil {
		t.Fatal(err)
	}

	if got := day(t, "zz_inv", "p2"); got != "" {
		t.Errorf("p2 due %q with no net, want it blank rather than a wrong date", got)
	}

	if err := linkLine(w, "l3", []string{"p2"}, nil); err != nil {
		t.Fatal(err)
	}

	if got := day(t, "zz_inv", "p2"); got != "2026-01-31" {
		t.Errorf("p2 due %q once l3 is its line, want 2026-01-31", got)
	}

	_, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p1", "due_date", "2026-05-05", "2026-05-05", true, false, false, model.RowWriteGuard{}, "")
	if !errors.Is(err, model.ErrFieldKeptByRules) {
		t.Errorf("edit of the due date a rule sets: %v, want ErrFieldKeptByRules", err)
	}

	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p1", "start_date", "2026-01-02", "2026-01-02", true, false, false, model.RowWriteGuard{}, ""); err != nil {
		t.Errorf("edit of the start date no rule sets: %v", err)
	}

	if _, err := w.SetDocumentState(context.Background(), "t-inv", "p1", model.DocumentSubmitted, "u1"); err != nil {
		t.Fatal(err)
	}

	mustExec(t, "UPDATE zz_inv SET due_date = '2020-01-01' WHERE id = 'p1'")
	mustExec(t, "UPDATE zz_inv SET net = '3' WHERE id = 'p2'")
	refreshAll(t, w, "t-inv", "due_date")

	if got := day(t, "zz_inv", "p1"); got != "2020-01-01" {
		t.Errorf("submitted p1 due %q after a fill, want it left as it is", got)
	}

	if got := day(t, "zz_inv", "p2"); got != "2026-01-04" {
		t.Errorf("draft p2 due %q after a fill, want 2026-01-04", got)
	}
}

func TestASetFieldRuleKeepsTheDateOfATableOutsideDocuments(t *testing.T) {
	w, _ := setupDocuments(t, false)
	dueFrom(t, w, "t-items", "amount")

	refreshAll(t, w, "t-items", "due_date")
	for line, want := range map[string]string{"l1": "2026-01-11", "l2": "2026-01-21", "l4": "2026-02-10"} {
		if got := day(t, "zz_items", line); got != want {
			t.Errorf("%s due %q after a fill, want %q", line, got, want)
		}
	}

	if err := setAmount(w, "l1", "1"); err != nil {
		t.Fatal(err)
	}

	if got := day(t, "zz_items", "l1"); got != "2026-01-02" {
		t.Errorf("l1 due %q after its amount became 1, want 2026-01-02", got)
	}

	if _, err := w.CreateTask(context.Background(), "ws", "t-items", "New", "u1", "", "l9", 1, map[string]any{"due_date": "2030-01-01"}); err != nil {
		t.Fatal(err)
	}

	if got := day(t, "zz_items", "l9"); got != "" {
		t.Errorf("a new row's due %q with no amount, want the rule's blank over the date sent", got)
	}

	_, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "due_date", "2026-05-05", "2026-05-05", true, false, false, model.RowWriteGuard{}, "")
	if !errors.Is(err, model.ErrFieldKeptByRules) {
		t.Errorf("edit of the due date a rule sets: %v, want ErrFieldKeptByRules", err)
	}

	state, err := w.GetDocumentState(context.Background(), "t-items", "l1")
	if err != nil || state.Kind != "" {
		t.Errorf("state %+v, %v: a table that only sets a field holds no documents", state, err)
	}
}
