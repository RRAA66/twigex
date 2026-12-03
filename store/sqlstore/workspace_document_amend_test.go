// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"errors"
	"slices"
	"testing"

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
		_, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1")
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

	if _, err := w.AmendDocument(context.Background(), "ws", "t-items", "l1", "u1"); !errors.Is(err, model.ErrNotADocument) {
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

	first, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1")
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

	second, err := w.AmendDocument(context.Background(), "ws", "t-inv", "p1", "u1")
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
