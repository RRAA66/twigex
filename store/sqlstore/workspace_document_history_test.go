// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

type historyEntry struct {
	kind, by string
	changes  model.RowChanges
}

// historyOf reads a row's history entries, oldest first.
func historyOf(t *testing.T, id string) []historyEntry {
	t.Helper()
	rows, err := testDB.Query("SELECT type, user_id, parameters FROM activity WHERE item_id = ? ORDER BY created_at, type", id)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	var entries []historyEntry
	for rows.Next() {
		var e historyEntry
		var parameters string
		if err := rows.Scan(&e.kind, &e.by, &parameters); err != nil {
			t.Fatal(err)
		}

		if err := json.Unmarshal([]byte(parameters), &e.changes); err != nil {
			t.Fatal(err)
		}

		entries = append(entries, e)
	}

	return entries
}

// fieldChanges lists an entry's changes as "field: old → new".
func fieldChanges(e historyEntry) []string {
	var got []string
	for _, c := range e.changes.Fields {
		got = append(got, fmt.Sprintf("%s: %v → %v", c.Field, c.Old, c.New))
	}

	return got
}

func setupHistory(t *testing.T) *workspaceRepository {
	t.Helper()
	w, _ := setupDocuments(t, true)
	cleanTables(t, "activity")

	return w
}

func TestALineEditKeepsOldAndNewValues(t *testing.T) {
	w := setupHistory(t)

	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "amount", "15", "15", true, false, false, model.RowWriteGuard{}, "u1"); err != nil {
		t.Fatal(err)
	}

	line := historyOf(t, "l1")
	if len(line) != 1 || line[0].kind != model.ActivityTaskChanged || line[0].by != "u1" {
		t.Fatalf("line history %+v, want one change by u1", line)
	}

	if got, want := fieldChanges(line[0]), []string{"amount: 10.00 → 15.00", "doubled: 20 → 30"}; !slices.Equal(got, want) {
		t.Errorf("line changes %q, want %q", got, want)
	}

	invoice := historyOf(t, "p1")
	if len(invoice) != 1 || !slices.Equal(fieldChanges(invoice[0]), []string{"net: 30 → 35"}) {
		t.Errorf("invoice history %+v, want net 30 → 35", invoice)
	}

	if other := historyOf(t, "p2"); len(other) != 0 {
		t.Errorf("p2 history %+v, want none", other)
	}
}

func TestAParentKeepsTheLinesItGainsAndLoses(t *testing.T) {
	w := setupHistory(t)

	if _, err := w.ChangeTaskLinks(context.Background(), "ws", "t-items", "l3", "invoice", []string{"p1"}, nil, "u1"); err != nil {
		t.Fatal(err)
	}

	if _, err := w.DeleteTaskTx(context.Background(), "t-items", "zz_items", "u2", false, []string{"l2"}, nil); err != nil {
		t.Fatal(err)
	}

	invoice := historyOf(t, "p1")
	if len(invoice) != 2 {
		t.Fatalf("invoice history %+v, want two entries", invoice)
	}

	added, removed := invoice[0], invoice[1]
	if added.by == "u2" {
		added, removed = removed, added
	}

	if !slices.Equal(added.changes.LinesAdded, []string{"Item 3"}) || !slices.Equal(fieldChanges(added), []string{"net: 30 → 60"}) {
		t.Errorf("link entry %+v, want Item 3 added and net 30 → 60", added)
	}

	if !slices.Equal(removed.changes.LinesRemoved, []string{"Item 2"}) || !slices.Equal(fieldChanges(removed), []string{"net: 60 → 40"}) {
		t.Errorf("delete entry %+v, want Item 2 removed and net 60 → 40", removed)
	}
}

func TestADocumentKeepsItsSubmitAndCancel(t *testing.T) {
	w := setupHistory(t)
	for _, to := range []string{model.DocumentSubmitted, model.DocumentCancelled} {
		if _, err := w.SetDocumentState(context.Background(), "t-inv", "p1", to, "u1"); err != nil {
			t.Fatal(err)
		}
	}

	var kinds []string
	for _, e := range historyOf(t, "p1") {
		kinds = append(kinds, e.kind)
	}

	slices.Sort(kinds)
	if want := []string{model.ActivityDocumentCancelled, model.ActivityDocumentSubmitted}; !slices.Equal(kinds, want) {
		t.Errorf("history %q, want %q", kinds, want)
	}
}

func TestNoHistoryWithoutAUserOrADocument(t *testing.T) {
	w := setupHistory(t)
	if err := setAmount(w, "l1", "15"); err != nil {
		t.Fatal(err)
	}

	if got := historyOf(t, "l1"); len(got) != 0 {
		t.Errorf("history %+v of a save nobody made, want none", got)
	}

	w, _ = setupDocuments(t, false)
	cleanTables(t, "activity")
	if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-items", "l1", "amount", "15", "15", true, false, false, model.RowWriteGuard{}, "u1"); err != nil {
		t.Fatal(err)
	}

	if got := historyOf(t, "l1"); len(got) != 0 {
		t.Errorf("history %+v of a table in no document, want none: it is saved as before", got)
	}
}
