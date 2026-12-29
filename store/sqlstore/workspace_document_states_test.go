// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"errors"
	"testing"

	"github.com/twigex/twigex/model"
)

func move(t *testing.T, w *workspaceRepository, row, to string) error {
	t.Helper()
	_, err := w.SetDocumentState(context.Background(), "t-inv", row, to, "u1")
	return err
}

func TestADocumentIsSubmittedThenCancelled(t *testing.T) {
	w, _ := setupDocuments(t, true)
	mustExec(t, "UPDATE zz_inv SET net = '1' WHERE id = 'p1'")

	if err := move(t, w, "p1", model.DocumentCancelled); !errors.Is(err, model.ErrDocumentStateMove) {
		t.Errorf("cancel of a draft: %v, want ErrDocumentStateMove", err)
	}

	if err := move(t, w, "p1", model.DocumentSubmitted); err != nil {
		t.Fatalf("submit: %v", err)
	}

	if got := cell(t, "zz_inv", "p1", "net"); got != "30" {
		t.Errorf("net on submit %q, want 30: a submit works the document out once more", got)
	}

	got, err := w.GetDocumentState(context.Background(), "t-inv", "p1")
	if err != nil || got.Kind != "document" || got.State != model.DocumentSubmitted || got.ChangedBy != "u1" || got.ChangedAt == 0 {
		t.Errorf("state %+v, %v", got, err)
	}

	line, err := w.GetDocumentState(context.Background(), "t-items", "l1")
	if err != nil || line.Kind != "line" || line.State != model.DocumentSubmitted || line.ParentID != "p1" {
		t.Errorf("line state %+v, %v", line, err)
	}

	if err := move(t, w, "p1", model.DocumentSubmitted); !errors.Is(err, model.ErrDocumentStateMove) {
		t.Errorf("second submit: %v, want ErrDocumentStateMove", err)
	}

	if err := move(t, w, "p1", model.DocumentCancelled); err != nil {
		t.Errorf("cancel: %v", err)
	}

	if err := move(t, w, "p1", model.DocumentDraft); !errors.Is(err, model.ErrDocumentStateMove) {
		t.Errorf("back to draft: %v, want ErrDocumentStateMove", err)
	}

	if _, err := w.SetDocumentState(context.Background(), "t-items", "l1", model.DocumentSubmitted, "u1"); !errors.Is(err, model.ErrNotADocument) {
		t.Errorf("submit of a line: %v, want ErrNotADocument", err)
	}
}

func TestClosedDocumentRowsNamesTheRowsOfAClosedDocument(t *testing.T) {
	w, _ := setupDocuments(t, true)
	if err := move(t, w, "p1", model.DocumentSubmitted); err != nil {
		t.Fatal(err)
	}

	docs, err := w.ClosedDocumentRows(context.Background(), "t-inv", []string{"p1", "p2"})
	if err != nil || len(docs) != 1 || docs["p1"] != model.DocumentSubmitted {
		t.Errorf("documents %v, %v, want only p1 submitted", docs, err)
	}

	lines, err := w.ClosedDocumentRows(context.Background(), "t-items", []string{"l1", "l2", "l3"})
	if err != nil || len(lines) != 2 || lines["l1"] != model.DocumentSubmitted || lines["l2"] != model.DocumentSubmitted {
		t.Errorf("lines %v, %v, want l1 and l2 submitted and l3 left out", lines, err)
	}

	if err := move(t, w, "p1", model.DocumentCancelled); err != nil {
		t.Fatal(err)
	}

	lines, err = w.ClosedDocumentRows(context.Background(), "t-items", []string{"l1"})
	if err != nil || lines["l1"] != model.DocumentCancelled {
		t.Errorf("lines %v, %v, want l1 cancelled", lines, err)
	}

	plain, err := w.ClosedDocumentRows(context.Background(), "t-plain", []string{"x1"})
	if err != nil || len(plain) != 0 {
		t.Errorf("rows of a table outside documents %v, %v, want none", plain, err)
	}
}

func TestASubmittedDocumentRefusesEveryChange(t *testing.T) {
	w, _ := setupDocuments(t, true)
	if err := move(t, w, "p1", model.DocumentSubmitted); err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func() error{
		"edit of a line": func() error { return setAmount(w, "l1", "99") },
		"edit of the document": func() error {
			_, err := w.UpdateTaskTx(context.Background(), "ws", "t-inv", "p1", "name", "X", "X", true, false, false, model.RowWriteGuard{}, "")
			return err
		},
		"a new line":       func() error { return linkLine(w, "l3", []string{"p1"}, nil) },
		"a line taken out": func() error { return linkLine(w, "l2", nil, []string{"p1"}) },
		"a line deleted": func() error {
			_, err := w.DeleteTaskTx(context.Background(), "t-items", "zz_items", "", false, []string{"l2"}, nil)
			return err
		},
		"the document deleted": func() error {
			_, err := w.DeleteTaskTx(context.Background(), "t-inv", "zz_inv", "", false, []string{"p1"}, nil)
			return err
		},
	} {
		if err := change(); !errors.Is(err, model.ErrDocumentClosed) {
			t.Errorf("%s: %v, want ErrDocumentClosed", name, err)
		}
	}

	if got := cell(t, "zz_items", "l1", "amount"); got != "10.00" {
		t.Errorf("l1 amount %q, want it kept", got)
	}

	if err := setAmount(w, "l4", "5"); err != nil {
		t.Errorf("edit of a line of no document: %v", err)
	}

	if err := linkLine(w, "l3", []string{"p2"}, nil); err != nil {
		t.Errorf("a line of a draft: %v", err)
	}
}

func TestOnlyACancelledDocumentIsDeleted(t *testing.T) {
	w, _ := setupDocuments(t, true)
	for _, to := range []string{model.DocumentSubmitted, model.DocumentCancelled} {
		if err := move(t, w, "p1", to); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := w.DeleteTaskTx(context.Background(), "t-items", "zz_items", "", false, []string{"l1"}, nil); !errors.Is(err, model.ErrDocumentClosed) {
		t.Errorf("delete of a cancelled document's line: %v, want ErrDocumentClosed", err)
	}

	if _, err := w.DeleteTaskTx(context.Background(), "t-inv", "zz_inv", "", false, []string{"p1"}, nil); err != nil {
		t.Errorf("delete of a cancelled document: %v", err)
	}
}

func TestAPersonLeavingKeepsTheirNameOnClosedDocuments(t *testing.T) {
	w, _ := setupDocuments(t, true)
	mustExec(t, "ALTER TABLE zz_items ADD COLUMN owner TEXT NULL")
	mustExec(t, "UPDATE zz_items SET owner = 'u9' WHERE id IN ('l1', 'l3')")
	if err := move(t, w, "p1", model.DocumentSubmitted); err != nil {
		t.Fatal(err)
	}

	if err := w.ClearAssigneeByUserID(context.Background(), "zz_items", "owner", "u9"); err != nil {
		t.Fatal(err)
	}

	if got := cell(t, "zz_items", "l1", "owner"); got != "u9" {
		t.Errorf("l1 owner %q, want it kept on a submitted document", got)
	}

	if got := cell(t, "zz_items", "l3", "owner"); got != "" {
		t.Errorf("l3 owner %q, want it cleared", got)
	}
}

func TestARowOfNoDocumentHasNoState(t *testing.T) {
	w, _ := setupDocuments(t, false)
	got, err := w.GetDocumentState(context.Background(), "t-inv", "p1")
	if err != nil || got.Kind != "" {
		t.Errorf("state %+v, %v, want none", got, err)
	}

	if err := move(t, w, "p1", model.DocumentSubmitted); !errors.Is(err, model.ErrNotADocument) {
		t.Errorf("submit on an unmarked table: %v, want ErrNotADocument", err)
	}
}
