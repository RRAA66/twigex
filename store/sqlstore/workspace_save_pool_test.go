// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// poolRules works out what sumRules does, reading through the store first
// as the App Builder's engine does: the table's fields, a select option and
// a rollup over the lines.
type poolRules struct {
	sumRules
	w          *workspaceRepository
	rowFormula bool
	failed     *atomic.Value
}

func (r poolRules) read(ctx context.Context, tableID string) {
	if _, err := r.w.GetTableHeaderMeta(ctx, tableID); err != nil {
		r.failed.Store(err)
	}

	if _, err := r.w.GetSingleSelectOptions(ctx, "t-none", []string{"o1"}); err != nil {
		r.failed.Store(err)
	}

	_, err := r.w.GetRollupValues(ctx, model.RollupQuery{TableID: "t-inv", RowIDs: []string{"p1"},
		Rollups: []model.RollupSpec{{TableID: "t-items", LinkField: "invoice", SourceField: "amount", Op: "SUM"}}})
	if err != nil {
		r.failed.Store(err)
	}
}

func (r poolRules) Calculate(ctx context.Context, tableID string, rows []map[string]any) []map[string]string {
	r.read(ctx, tableID)

	out := make([]map[string]string, len(rows))
	for i, row := range rows {
		out[i] = map[string]string{}
		if tableID != "t-items" {
			continue
		}

		amount, _ := strconv.ParseFloat(fmt.Sprint(row["amount"]), 64)
		out[i]["doubled"] = strconv.FormatFloat(amount*2, 'f', -1, 64)
	}

	return out
}

func (r poolRules) RowFormulas(ctx context.Context, tableID string) []string {
	r.read(ctx, tableID)
	if r.rowFormula && tableID == "t-items" {
		return []string{"doubled"}
	}

	return nil
}

func (r poolRules) SetFields(ctx context.Context, tableID string, rules []model.TableSetField, rows []map[string]any) []map[string]any {
	r.read(ctx, tableID)

	return r.sumRules.SetFields(ctx, tableID, rules, rows)
}

// setupPoolDocuments is setupDocuments with invoices that also take their
// name from their number and a due date from their net, and lines that
// fetch their invoice's name; rowFormula leaves the tables outside documents,
// with the lines' doubled amount stored as a row formula.
func setupPoolDocuments(t *testing.T, rowFormula bool) (*workspaceRepository, *atomic.Value) {
	t.Helper()
	w, _ := setupDocuments(t, !rowFormula)
	failed := &atomic.Value{}
	w.SetDocumentRules(poolRules{w: w, rowFormula: rowFormula, failed: failed})
	if rowFormula {
		cleanTables(t, "workspace_table_rules")
		return w, failed
	}

	ctx := context.Background()
	err := w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "t-inv", WorkspaceID: "ws", Rules: model.TableRules{
		Totals:     []model.TableTotalRule{{TargetField: "net", LinesTableID: "t-items", SourceField: "amount", Op: "SUM"}},
		AutoNumber: &model.TableAutoNumber{Field: "number", Prefix: "INV-", Padding: 4},
		NameFrom:   &model.TableNameFrom{Field: "number"},
		SetFields:  []model.TableSetField{{Field: "due_date", Formula: model.FormulaSpec{Type: "expression", Source: "net"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	err = w.SaveTableRules(ctx, model.WorkspaceTableRules{TableID: "t-items", WorkspaceID: "ws", LinesOfTableID: "t-inv", LinesLinkField: "invoice",
		Rules: model.TableRules{FetchFrom: []model.TableFetchRule{{Field: "number", LinkField: "invoice", Col: "name"}}}})
	if err != nil {
		t.Fatal(err)
	}

	return w, failed
}

// withPool lets the test database open no more than n connections.
func withPool(t *testing.T, n int) {
	t.Helper()
	testDB.SetMaxOpenConns(n)
	t.Cleanup(func() { testDB.SetMaxOpenConns(0) })
}

// within fails the test when work is not done in time: a save that waits for
// a second connection while every one is held never is.
func within(t *testing.T, limit time.Duration, work func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- work() }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(limit):
		t.Fatalf("not done after %s", limit)
	}
}

// saveDocument adds invoice n with line n of amount n, linked, then edits
// the amount to n+1.
func saveDocument(w *workspaceRepository, n int) error {
	invoice, line := fmt.Sprint("pp", n), fmt.Sprint("lp", n)
	if _, err := w.CreateTask(context.Background(), "ws", "t-inv", "", "u1", "", invoice, 1, nil); err != nil {
		return fmt.Errorf("create %s: %w", invoice, err)
	}

	if _, err := w.CreateTask(context.Background(), "ws", "t-items", "Line", "u1", "", line, 1, map[string]any{"amount": n}); err != nil {
		return fmt.Errorf("create %s: %w", line, err)
	}

	if err := linkLine(w, line, []string{invoice}, nil); err != nil {
		return fmt.Errorf("link %s: %w", line, err)
	}

	return setAmount(w, line, fmt.Sprint(n+1))
}

func checkDocument(t *testing.T, n int) {
	t.Helper()
	invoice, line := fmt.Sprint("pp", n), fmt.Sprint("lp", n)
	number := cell(t, "zz_inv", invoice, "number")
	if got := cell(t, "zz_inv", invoice, "name"); got != number || number == "" {
		t.Errorf("%s name %q number %q, want it named by its number", invoice, got, number)
	}

	if got, want := cell(t, "zz_inv", invoice, "net"), fmt.Sprint(n+1); got != want {
		t.Errorf("%s net %q, want %s", invoice, got, want)
	}

	if got, want := day(t, "zz_inv", invoice), time.Date(2026, 1, 1+n+1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly); got != want {
		t.Errorf("%s due %q, want %s", invoice, got, want)
	}

	if got := cell(t, "zz_items", line, "number"); got != number {
		t.Errorf("%s number %q, want its invoice's name %q", line, got, number)
	}

	if got, want := cell(t, "zz_items", line, "doubled"), fmt.Sprint(2*(n+1)); got != want {
		t.Errorf("%s doubled %q, want %s", line, got, want)
	}
}

func TestEverySaveOfADocumentWorksOnOneConnection(t *testing.T) {
	w, failed := setupPoolDocuments(t, false)
	withPool(t, 1)
	ctx := context.Background()

	within(t, 20*time.Second, func() error {
		if err := saveDocument(w, 1); err != nil {
			return err
		}

		if _, err := w.RefreshStoredValues(ctx, "t-items", []string{"doubled"}, "", 100); err != nil {
			return fmt.Errorf("refresh: %w", err)
		}

		if _, err := w.DeleteTaskTx(context.Background(), "t-items", "zz_items", "u1", false, []string{"l2"}, nil); err != nil {
			return fmt.Errorf("delete: %w", err)
		}

		if _, err := w.SetDocumentState(ctx, "t-inv", "pp1", model.DocumentSubmitted, "u1"); err != nil {
			return fmt.Errorf("submit: %w", err)
		}

		if _, err := w.SetDocumentState(ctx, "t-inv", "pp1", model.DocumentCancelled, "u1"); err != nil {
			return fmt.Errorf("cancel: %w", err)
		}

		if _, err := w.AmendDocument(ctx, "ws", "t-inv", "pp1", "u1", nil); err != nil {
			return fmt.Errorf("amend: %w", err)
		}

		return nil
	})

	if err := failed.Load(); err != nil {
		t.Fatalf("the rules' read failed: %v", err)
	}

	checkDocument(t, 1)
}

func TestParallelSavesOfDocumentsFinishWithFewConnections(t *testing.T) {
	w, failed := setupPoolDocuments(t, false)
	withPool(t, 4)

	const saves = 60
	within(t, 60*time.Second, func() error {
		var wg sync.WaitGroup
		errs := make(chan error, saves)
		for n := range saves {
			wg.Go(func() { errs <- saveDocument(w, n) })
		}

		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				return err
			}
		}

		return nil
	})

	if err := failed.Load(); err != nil {
		t.Fatalf("the rules' read failed: %v", err)
	}

	numbers := map[string]bool{}
	for n := range saves {
		checkDocument(t, n)
		numbers[cell(t, "zz_inv", fmt.Sprint("pp", n), "number")] = true
	}

	if len(numbers) != saves {
		t.Errorf("%d numbers for %d invoices, want each its own", len(numbers), saves)
	}
}

func TestParallelSavesOfARowFormulaFinishWithFewConnections(t *testing.T) {
	w, failed := setupPoolDocuments(t, true)
	withPool(t, 4)

	const saves = 60
	within(t, 60*time.Second, func() error {
		var wg sync.WaitGroup
		errs := make(chan error, 2*saves)
		for n := range saves {
			wg.Go(func() {
				line := fmt.Sprint("lp", n)
				if _, err := w.CreateTask(context.Background(), "ws", "t-items", "Line", "u1", "", line, 1, map[string]any{"amount": n}); err != nil {
					errs <- err
					return
				}

				errs <- setAmount(w, line, fmt.Sprint(n+1))
			})
		}

		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				return err
			}
		}

		return nil
	})

	if err := failed.Load(); err != nil {
		t.Fatalf("the rules' read failed: %v", err)
	}

	for n := range saves {
		if got, want := cell(t, "zz_items", fmt.Sprint("lp", n), "doubled"), fmt.Sprint(2*(n+1)); got != want {
			t.Errorf("lp%d doubled %q, want %s", n, got, want)
		}
	}
}
