// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"math/rand"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// tripledRules is rowFormulaRules with the total three times the amount.
type tripledRules struct{ rowFormulaRules }

func (r tripledRules) Calculate(ctx context.Context, tableID string, rows []map[string]any) []map[string]string {
	out := r.rowFormulaRules.Calculate(ctx, tableID, rows)
	for i, row := range rows {
		if amount, err := strconv.ParseFloat(fmt.Sprint(row["amount"]), 64); err == nil && tableID == "t-i" {
			out[i]["total"] = strconv.FormatFloat(amount*3, 'f', -1, 64)
		}
	}

	return out
}

// setupKeptTotals is setupRowFormulas with the invoices' totals typed and
// kept.
func setupKeptTotals(t *testing.T) *workspaceRepository {
	t.Helper()
	w := setupRowFormulas(t)
	cleanTables(t, "workspace_table_totals", "workspace_table_total_deltas", "workspace_table_stats")
	ctx := context.Background()
	if err := w.EnsureTypedColumns(ctx, "zz_roll_i", []string{"total"}); err != nil {
		t.Fatal(err)
	}

	if built, err := w.BuildTableTotals(ctx, "t-i"); err != nil || !built {
		t.Fatalf("built %v: %v", built, err)
	}

	return w
}

func decimalOf(t *testing.T, text string) float64 {
	t.Helper()
	if text == "" {
		return 0
	}

	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// checkKeptTotals compares the kept totals of the invoices with the totals
// of their rows, for all rows and for those of one status.
func checkKeptTotals(t *testing.T, w *workspaceRepository, step string) {
	t.Helper()
	ctx := context.Background()
	for _, c := range []struct {
		statuses *model.StatusFilter
		filter   model.SQLFilter
	}{
		{nil, model.SQLFilter{}},
		{&model.StatusFilter{Values: []string{"open"}}, model.SQLFilter{SQL: "main.`status` IN (?)", Args: []any{"open"}}},
		{&model.StatusFilter{Values: []string{"open"}, Not: true}, model.SQLFilter{SQL: "(main.`status` NOT IN (?) OR main.`status` IS NULL)", Args: []any{"open"}}},
	} {
		kept, ok, err := w.KeptColumnTotals(ctx, "zz_roll_i", c.statuses, []string{"total"}, []bool{true})
		if err != nil || !ok {
			t.Fatalf("%s: kept totals %v, %v; want them read", step, ok, err)
		}

		rows, err := w.TotalBranchColumns(ctx, "zz_roll_i", model.SQLFilter{}, c.filter, []string{"total"})
		if err != nil {
			t.Fatal(err)
		}

		got, want := kept[0], rows[0]
		if got.Count != want.Count || got.Other != want.Other || decimalOf(t, got.Sum) != decimalOf(t, want.Sum) ||
			decimalOf(t, got.Min) != decimalOf(t, want.Min) || decimalOf(t, got.Max) != decimalOf(t, want.Max) {
			t.Errorf("%s, statuses %+v: kept totals %+v, the rows total %+v", step, c.statuses, got, want)
		}
	}
}

func keptTotalsRead(t *testing.T, w *workspaceRepository) bool {
	t.Helper()
	_, ok, err := w.KeptColumnTotals(context.Background(), "zz_roll_i", nil, []string{"total"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	return ok
}

func TestKeptTotalsFollowEveryWriteToATable(t *testing.T) {
	w := setupKeptTotals(t)
	ctx := context.Background()
	checkKeptTotals(t, w, "built")

	update := func(id, field, value string) {
		t.Helper()
		if _, err := w.UpdateTaskTx(ctx, "ws", "t-i", id, field, value, value, false, false, false, model.RowWriteGuard{}, ""); err != nil {
			t.Fatal(err)
		}
	}

	update("i1", "amount", "5.25")
	checkKeptTotals(t, w, "an amount saved")

	update("i2", "status", "open")
	update("i1", "status", "open")
	checkKeptTotals(t, w, "statuses set")

	if _, err := w.CreateTask(ctx, "ws", "t-i", "invoice i9", "u1", "", "i9", time.Now().Unix(), map[string]any{"amount": "7", "status": "open"}); err != nil {
		t.Fatal(err)
	}

	checkKeptTotals(t, w, "a row added")

	if err := w.FoldTableTotals(ctx, "t-i"); err != nil {
		t.Fatal(err)
	}

	checkKeptTotals(t, w, "folded")

	if _, err := w.DeleteTaskTx(ctx, "t-i", "zz_roll_i", "", false, []string{"i2"}, nil); err != nil {
		t.Fatal(err)
	}

	checkKeptTotals(t, w, "a row deleted")

	cleanTables(t, "workspace_form_submissions", "workspace_forms")
	mustExec(t, `INSERT INTO workspace_forms (id, workspace_id, table_id, name, public_token, active, created_by, created_at, updated_at)
		VALUES ('form', 'ws', 't-i', 'Invoices', 'tok-invoices', 1, 'u1', 1, 1)`)

	task := model.FormTask{ID: "f1", CreatedAt: 1, Values: map[string]any{"name": "From a form", "amount": "2.5", "status": "open"}}
	if _, err := w.CreateFormTask(ctx, "ws", "t-i", task, model.WorkspaceFormSubmission{ID: "fs1", FormID: "form", TaskID: "f1", SubmittedAt: 1}); err != nil {
		t.Fatalf("CreateFormTask: %v", err)
	}

	checkKeptTotals(t, w, "a form's row added")

	session := model.AppSessionWrite{
		Session: model.WorkspaceAppSession{ID: "s1", AppID: "app", SubmittedAt: 1},
		Rows:    []model.AppRowWrite{{ID: "a1", WorkspaceID: "ws", TableID: "t-i", TableName: "zz_roll_i", CreatedAt: 1, Values: map[string]any{"amount": "1.25"}}},
	}
	if err := w.CreateAppSession(ctx, session); err != nil {
		t.Fatalf("CreateAppSession: %v", err)
	}

	checkKeptTotals(t, w, "an app's row added")

	w.SetDocumentRules(tripledRules{})
	for after := ""; ; {
		next, err := w.RefreshStoredValues(ctx, "t-i", []string{"total"}, after, 2)
		if err != nil {
			t.Fatal(err)
		}

		if next == "" {
			break
		}

		after = next
	}

	checkKeptTotals(t, w, "the totals stored again")

	update("i4", "amount", "1.005")
	if keptTotalsRead(t, w) {
		t.Error("kept totals were read with a total that is neither blank nor a plain number")
	}

	update("i4", "amount", "1")
	checkKeptTotals(t, w, "the odd totals gone")

	if err := w.writeTotals(ctx, "t-i", "zz_roll_i", []string{"i1"}, map[string]map[string]string{"i1": {"total": "99"}}); err != nil {
		t.Fatal(err)
	}

	if keptTotalsRead(t, w) {
		t.Error("kept totals were read after a lines conversion wrote totals without a delta")
	}

	if built, err := w.BuildTableTotals(ctx, "t-i"); err != nil || !built {
		t.Fatalf("built %v: %v", built, err)
	}

	checkKeptTotals(t, w, "built again after the conversion")

	mustExec(t, "ALTER TABLE zz_roll_i ADD COLUMN fee TEXT NULL")
	if err := w.EnsureTypedColumns(ctx, "zz_roll_i", []string{"total", "fee"}); err != nil {
		t.Fatal(err)
	}

	if keptTotalsRead(t, w) {
		t.Error("kept totals were read after a new typed column, which they do not total yet")
	}

	if built, err := w.BuildTableTotals(ctx, "t-i"); err != nil || !built {
		t.Fatalf("built %v: %v", built, err)
	}

	checkKeptTotals(t, w, "built with the new column")
}

func TestATableKeepsNoTotalsUntilItIsBuilt(t *testing.T) {
	w := setupRowFormulas(t)
	cleanTables(t, "workspace_table_totals", "workspace_table_total_deltas", "workspace_table_stats")
	ctx := context.Background()
	if err := w.EnsureTypedColumns(ctx, "zz_roll_i", []string{"total"}); err != nil {
		t.Fatal(err)
	}

	if _, err := w.UpdateTaskTx(ctx, "ws", "t-i", "i1", "amount", "3", "3", false, false, false, model.RowWriteGuard{}, ""); err != nil {
		t.Fatal(err)
	}

	var deltas int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM workspace_table_total_deltas").Scan(&deltas); err != nil || deltas != 0 {
		t.Errorf("deltas = %d (%v), want none for a table that keeps no totals", deltas, err)
	}

	if keptTotalsRead(t, w) {
		t.Error("totals were read from a table that keeps none")
	}

	counts, err := w.CountTableRows(ctx)
	if err != nil || counts["t-i"] != 3 {
		t.Fatalf("counted %v (%v), want 3 live invoices", counts, err)
	}

	build, _, err := w.TotalsWork(ctx, 3, 0)
	if err != nil || len(build) != 2 {
		t.Fatalf("to build %v (%v), want both tables of 3 rows", build, err)
	}

	build, _, err = w.TotalsWork(ctx, 4, 0)
	if err != nil || len(build) != 0 {
		t.Fatalf("to build %v (%v), want none under 4 rows", build, err)
	}
}

func TestKeptTotalsHoldUnderConcurrentWritesAndBuilds(t *testing.T) {
	w := setupKeptTotals(t)
	ctx := context.Background()
	for i := range 40 {
		id := fmt.Sprintf("k%02d", i)
		if _, err := w.CreateTask(ctx, "ws", "t-i", id, "u1", "", id, 1, map[string]any{"amount": strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}

	var writers, jobs sync.WaitGroup
	done := make(chan struct{})
	errs := make(chan error, 100)
	for g := range 8 {
		writers.Add(1)
		go func() {
			defer writers.Done()
			r := rand.New(rand.NewSource(int64(g)))
			for n := range 25 {
				id := fmt.Sprintf("k%02d", r.Intn(40))
				var err error
				switch r.Intn(5) {
				case 0:
					_, err = w.UpdateTaskTx(ctx, "ws", "t-i", id, "status", "open", "open", false, false, false, model.RowWriteGuard{}, "")
				case 1:
					_, err = w.DeleteTaskTx(ctx, "t-i", "zz_roll_i", "", false, []string{id}, nil)
				case 2:
					nid := fmt.Sprintf("g%d-%d", g, n)
					_, err = w.CreateTask(ctx, "ws", "t-i", nid, "u1", "", nid, 1, map[string]any{"amount": strconv.Itoa(n)})
				default:
					amount := fmt.Sprintf("%d.%02d", r.Intn(1000), r.Intn(100))
					_, err = w.UpdateTaskTx(ctx, "ws", "t-i", id, "amount", amount, amount, false, false, false, model.RowWriteGuard{}, "")
				}

				if err != nil {
					errs <- fmt.Errorf("writer %d: %w", g, err)
				}
			}
		}()
	}

	jobs.Add(1)
	go func() {
		defer jobs.Done()
		for {
			select {
			case <-done:
				return
			default:
			}

			if _, err := w.BuildTableTotals(ctx, "t-i"); err != nil {
				errs <- fmt.Errorf("build: %w", err)
			}

			if err := w.FoldTableTotals(ctx, "t-i"); err != nil {
				errs <- fmt.Errorf("fold: %w", err)
			}
		}
	}()

	writers.Wait()
	close(done)
	jobs.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	var state string
	if err := testDB.QueryRow("SELECT totals_state FROM workspace_table_stats WHERE table_id = 't-i'").Scan(&state); err != nil {
		t.Fatal(err)
	}

	if state != totalsReady {
		t.Logf("the last build was left %s; building once more", state)
		if built, err := w.BuildTableTotals(ctx, "t-i"); err != nil || !built {
			t.Fatalf("built %v: %v", built, err)
		}
	}

	if err := w.FoldTableTotals(ctx, "t-i"); err != nil {
		t.Fatal(err)
	}

	checkKeptTotals(t, w, "after the writes")
}
