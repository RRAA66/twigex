// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func linesInOrder(t *testing.T, parent string) []string {
	t.Helper()
	rows, err := testDB.Query(`SELECT row_id FROM workspace_line_positions WHERE table_id = 't-items' AND parent_id = ? ORDER BY position`, parent)
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}

		ids = append(ids, id)
	}

	rows.Close()
	amounts := make([]string, len(ids))
	for i, id := range ids {
		amounts[i] = cell(t, "zz_items", id, "amount")
	}

	return amounts
}

func TestOnlyACancelledDocumentIsAmended(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments")
	amend := func() error {
		_, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", nil)
		return err
	}

	if err := amend(); !errors.Is(err, model.ErrDocumentNotCancelled) {
		t.Errorf("amend of a draft: %v, want ErrDocumentNotCancelled", err)
	}

	if err := move(t, w, "p1", model.DocumentSubmitted); err != nil {
		t.Fatal(err)
	}

	if err := amend(); !errors.Is(err, model.ErrDocumentNotCancelled) {
		t.Errorf("amend of a submitted document: %v, want ErrDocumentNotCancelled", err)
	}

	if _, err := w.AmendDocument(context.Background(), "ws", "t-items", "l1", "u1", nil); !errors.Is(err, model.ErrNotADocument) {
		t.Errorf("amend of a line: %v, want ErrNotADocument", err)
	}

	var made int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM zz_inv").Scan(&made); err != nil || made != 2 {
		t.Errorf("%d documents after refused amendments, want the 2 there were (%v)", made, err)
	}
}

func TestAnAmendedDocumentIsADraftCopyWithItsLinesInOrder(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments")
	mustExec(t, "UPDATE zz_inv SET number = 'INV-0001', name = 'INV-0001' WHERE id = 'p1'")
	mustExec(t, "UPDATE zz_items SET amount = 40 WHERE id = 'l2'")
	for _, to := range []string{model.DocumentSubmitted, model.DocumentCancelled} {
		if err := move(t, w, "p1", to); err != nil {
			t.Fatal(err)
		}
	}

	first, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", nil)
	if err != nil || first.Name != "INV-0001-1" {
		t.Fatalf("amend: %+v, %v; want INV-0001-1", first, err)
	}

	if got := cell(t, "zz_inv", first.ID, "number"); got != "INV-0001-1" {
		t.Errorf("number %q, want INV-0001-1", got)
	}

	if got := cell(t, "zz_inv", first.ID, "name"); got != "INV-0001-1" {
		t.Errorf("name %q, want it numbered too, as the old one was", got)
	}

	if got := cell(t, "zz_inv", first.ID, "net"); got != "50" {
		t.Errorf("net %q, want the totals worked out again: 50", got)
	}

	if cell(t, "zz_inv", first.ID, "updated_at") == "" {
		t.Error("the copy has no Updated At, want when it was made")
	}

	if got := linesInOrder(t, first.ID); !slices.Equal(got, []string{"10.00", "40.00"}) {
		t.Errorf("copied lines %v, want 10.00 and 40.00 in order", got)
	}

	if got := linesInOrder(t, "p1"); !slices.Equal(got, []string{"10.00", "40.00"}) {
		t.Errorf("old lines %v, want them left alone", got)
	}

	copied, err := w.GetDocumentState(context.Background(), "t-inv", first.ID)
	if err != nil || copied.State != model.DocumentDraft || copied.AmendedFrom == nil || copied.AmendedFrom.ID != "p1" || copied.AmendedFrom.Name != "INV-0001" {
		t.Errorf("copy state %+v, %v; want a draft amended from INV-0001", copied, err)
	}

	second, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", nil)
	if err != nil || second.Name != "INV-0001-2" {
		t.Fatalf("second amend: %+v, %v; want INV-0001-2", second, err)
	}

	old, err := w.GetDocumentState(context.Background(), "t-inv", "p1")
	if err != nil || old.State != model.DocumentCancelled || len(old.AmendedBy) != 2 || old.AmendedBy[0].Name != "INV-0001-1" || old.AmendedBy[1].Name != "INV-0001-2" {
		t.Errorf("old state %+v, %v; want cancelled and amended by -1 and -2", old, err)
	}

	var kinds []string
	rows, err := testDB.Query("SELECT type FROM activity WHERE item_id IN (?, 'p1') AND type LIKE 'document_amended%' ORDER BY type", first.ID)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds = append(kinds, k)
	}

	if !slices.Equal(kinds, []string{"document_amended", "document_amended_into", "document_amended_into"}) {
		t.Errorf("history entries %v, want one on the copy and one on the old document for each amendment (2 on p1)", kinds)
	}
}

func TestAnAmendedDocumentIsAnUnlockedDraft(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments", "workspace_row_locks")
	var lineID string
	if err := testDB.QueryRow(`SELECT row_id FROM workspace_line_positions WHERE table_id = 't-items' AND parent_id = 'p1' ORDER BY position LIMIT 1`).Scan(&lineID); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := w.LockRowFields(ctx, "ws", "t-inv", "p1", []string{"due_date", "number"}); err != nil {
		t.Fatal(err)
	}

	if err := w.LockRowFields(ctx, "ws", "t-items", lineID, []string{"amount"}); err != nil {
		t.Fatal(err)
	}

	cancelled(t, w, "p1")
	amended, err := w.AmendDocument(ctx, "ws", "t-inv", "p1", "u1", nil)
	if err != nil {
		t.Fatal(err)
	}

	locks, err := w.GetLockedFieldsForRows(ctx, "t-inv", []string{amended.ID})
	if err != nil || len(locks[amended.ID]) > 0 {
		t.Errorf("copy locks %v, %v; want none", locks[amended.ID], err)
	}

	var copiedLine string
	if err := testDB.QueryRow(`SELECT row_id FROM workspace_line_positions WHERE table_id = 't-items' AND parent_id = ? ORDER BY position LIMIT 1`, amended.ID).Scan(&copiedLine); err != nil {
		t.Fatal(err)
	}

	lineLocks, err := w.GetLockedFieldsForRows(ctx, "t-items", []string{copiedLine})
	if err != nil || len(lineLocks[copiedLine]) > 0 {
		t.Errorf("copied line locks %v, %v; want none", lineLocks[copiedLine], err)
	}

	old, err := w.GetLockedFieldsForRows(ctx, "t-inv", []string{"p1"})
	if err != nil || !slices.Equal(old["p1"], []string{"due_date", "number"}) {
		t.Errorf("old document locks %v, %v; want due_date and number kept", old["p1"], err)
	}
}

func cancelled(t *testing.T, w *workspaceRepository, id string) {
	t.Helper()
	for _, to := range []string{model.DocumentSubmitted, model.DocumentCancelled} {
		if err := move(t, w, id, to); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnAmendmentOfAnAmendmentIsNumberedFromTheOriginal(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments")
	mustExec(t, "UPDATE zz_inv SET number = 'INV-0001', name = 'INV-0001' WHERE id = 'p1'")
	cancelled(t, w, "p1")

	first, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", nil)
	if err != nil || first.Name != "INV-0001-1" {
		t.Fatalf("amend: %+v, %v; want INV-0001-1", first, err)
	}

	cancelled(t, w, first.ID)
	second, err := w.AmendDocument(context.Background(), "ws", "t-inv", first.ID, "u1", nil)
	if err != nil || second.Name != "INV-0001-2" {
		t.Errorf("amend of the copy: %+v, %v; want INV-0001-2, not INV-0001-1-1", second, err)
	}
}

type fakeCopier struct {
	copied, removed []string
	failOn          int
}

func (f *fakeCopier) CopyAttachmentFile(_ context.Context, from, to model.WorkspaceAttachment) error {
	if f.failOn > 0 && len(f.copied)+1 == f.failOn {
		return errors.New("disk full")
	}

	f.copied = append(f.copied, from.ID+">"+to.ID)

	return nil
}

func (f *fakeCopier) RemoveAttachmentFile(_ context.Context, a model.WorkspaceAttachment) {
	f.removed = append(f.removed, a.ID)
}

func TestAnAmendedDocumentGetsCopiesOfItsFiles(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments", "workspace_attachments")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at)
		VALUES ('f-file', 'ws', 't-inv', 'scan', 'Scan', 'file', 1, 0)`)
	for _, a := range []struct {
		id, name string
		at       int
	}{{"a1", "one.pdf", 1}, {"a2", "two.png", 2}} {
		mustExec(t, `INSERT INTO workspace_attachments (id, workspace_id, table_id, field_id, task_id, user_id, name, size, mime_type, width, height, created_at, updated_at, deleted_at)
			VALUES (?, 'ws', 't-inv', 'f-file', 'p1', 'u0', ?, 10, 'application/octet-stream', 0, 0, ?, ?, 0)`, a.id, a.name, a.at, a.at)
	}

	cancelled(t, w, "p1")

	failing := &fakeCopier{failOn: 2}
	if _, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", failing); err == nil {
		t.Fatal("an amendment whose second file could not be copied was kept")
	}

	var docs, rows int
	_ = testDB.QueryRow("SELECT COUNT(*) FROM zz_inv").Scan(&docs)
	_ = testDB.QueryRow("SELECT COUNT(*) FROM workspace_attachments").Scan(&rows)
	if docs != 2 || rows != 2 || len(failing.removed) != 1 {
		t.Errorf("after the failure: %d documents, %d attachments, %d files removed; want 2, 2 and the 1 copy made removed", docs, rows, len(failing.removed))
	}

	files := &fakeCopier{}
	amended, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", files)
	if err != nil {
		t.Fatal(err)
	}

	if len(files.copied) != 2 || len(files.removed) != 0 {
		t.Errorf("copied %v, removed %v; want both files copied and none removed", files.copied, files.removed)
	}

	got, err := w.GetAttachmentsForTasks(context.Background(), "t-inv", "f-file", []string{amended.ID, "p1"})
	if err != nil {
		t.Fatal(err)
	}

	if len(got[amended.ID]) != 2 || len(got["p1"]) != 2 || got[amended.ID][0]["name"] != "two.png" || got[amended.ID][1]["name"] != "one.pdf" {
		t.Errorf("attachments %v, want the copy to hold both files in the old order and the old row to keep its own", got)
	}

	if got[amended.ID][0]["id"] == got["p1"][0]["id"] {
		t.Error("the copy shares an attachment with the old row")
	}
}

func TestTwoAmendmentsOfOneChainAtOnceGetTwoNumbers(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments")
	mustExec(t, "UPDATE zz_inv SET number = 'INV-0001', name = 'INV-0001' WHERE id = 'p1'")
	cancelled(t, w, "p1")

	first, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", nil)
	if err != nil {
		t.Fatal(err)
	}

	cancelled(t, w, first.ID)

	held, err := testDB.Begin()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := held.Exec("SELECT id FROM zz_items FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	names := make(chan string, 2)
	for _, id := range []string{"p1", first.ID} {
		go func() {
			amended, err := w.AmendDocument(context.Background(), "ws", "t-inv", id, "u1", nil)
			if err != nil {
				names <- err.Error()
				return
			}

			names <- amended.Name
		}()
	}

	time.Sleep(time.Second)
	if err := held.Commit(); err != nil {
		t.Fatal(err)
	}

	got := []string{<-names, <-names}
	slices.Sort(got)
	if !slices.Equal(got, []string{"INV-0001-2", "INV-0001-3"}) {
		t.Errorf("amendments %v, want INV-0001-2 and INV-0001-3", got)
	}
}

func TestAnAmendmentOfATableNamedFromItsNumberIsNamedByTheRule(t *testing.T) {
	w, _ := setupDocuments(t, true)
	cleanTables(t, "workspace_document_amendments")
	err := w.SaveTableRules(context.Background(), model.WorkspaceTableRules{TableID: "t-inv", WorkspaceID: "ws", Rules: model.TableRules{
		Totals:     []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}},
		AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "INV-", Padding: 4},
		NameFrom:   &model.TableNameFrom{Field: "number"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	mustExec(t, "UPDATE zz_inv SET number = 'INV-0007', name = 'typed in the grid' WHERE id = 'p1'")
	cancelled(t, w, "p1")
	amended, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1", nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_inv", amended.ID, "name"); got != "INV-0007-1" {
		t.Errorf("amendment named %q, want INV-0007-1 as its name rule gives", got)
	}

	if got := cell(t, "zz_inv", "p1", "name"); got != "typed in the grid" {
		t.Errorf("old document renamed to %q", got)
	}
}
