// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// rowFormulaRules works out two calculations of the invoices of
// setupRollups: total, twice the amount, reads only its row; later stands
// for one that reads a rollup or the day, which no save stores.
type rowFormulaRules struct{ sumRules }

func (r rowFormulaRules) Calculate(_ context.Context, tableID string, rows []map[string]any) []map[string]string {
	out := make([]map[string]string, len(rows))
	for i, row := range rows {
		out[i] = map[string]string{}
		if tableID != "t-i" {
			continue
		}

		amount, err := strconv.ParseFloat(fmt.Sprint(row["amount"]), 64)
		if err != nil {
			continue
		}

		out[i]["total"] = strconv.FormatFloat(amount*2, 'f', -1, 64)
		out[i]["later"] = "read again"
	}

	return out
}

func (r rowFormulaRules) RowFormulas(_ context.Context, tableID string) []string {
	if tableID == "t-i" {
		return []string{"total"}
	}

	return nil
}

// setupRowFormulas is setupRollups with the invoices' totals cleared and an
// amount and a later column added, none of the tables having rules.
func setupRowFormulas(t *testing.T) *workspaceRepository {
	t.Helper()
	w := setupRollups(t)
	cleanTables(t, "workspace_table_rules", "activity")
	mustExec(t, "ALTER TABLE zz_roll_i ADD COLUMN amount DECIMAL(20,2) NULL, ADD COLUMN later TEXT NULL")
	mustExec(t, "UPDATE zz_roll_i SET total = NULL")
	w.SetDocumentRules(rowFormulaRules{})

	return w
}

func invoiceColumn(t *testing.T, id, column string) string {
	t.Helper()
	var v *string
	if err := testDB.QueryRow("SELECT "+column+" FROM zz_roll_i WHERE id = ?", id).Scan(&v); err != nil {
		t.Fatal(err)
	}

	if v == nil {
		return ""
	}

	return *v
}

func TestASaveStoresTheRowFormulasOfATableWithoutRulesAndARollupReadsThem(t *testing.T) {
	w := setupRowFormulas(t)

	for id, amount := range map[string]string{"i1": "5.25", "i2": "2"} {
		_, err := w.UpdateTaskTx(context.Background(), "ws", "t-i", id, "amount", amount, amount, false, false, false, model.RowWriteGuard{}, "u1")
		if err != nil {
			t.Fatal(err)
		}
	}

	if got := invoiceColumn(t, "i1", "total"); got != "10.5" {
		t.Errorf("i1 total = %q, want 10.5", got)
	}

	if got := invoiceColumn(t, "i1", "later"); got != "" {
		t.Errorf("i1 later = %q, want nothing stored for a calculation read again on read", got)
	}

	all, err := w.GetRollupValues(context.Background(), model.RollupQuery{TableID: "t-c", RowIDs: []string{"c1"},
		Rollups: []model.RollupSpec{{TableID: "t-i", LinkField: "customer", SourceField: "total", Op: "SUM"}}})
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := strconv.ParseFloat(all[0].Values["c1"], 64); got != 14.5 {
		t.Errorf("c1 sum of totals = %q, want 14.5", all[0].Values["c1"])
	}

	var history int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM activity WHERE item_id IN ('i1', 'i2')").Scan(&history); err != nil {
		t.Fatal(err)
	}

	if history != 0 {
		t.Errorf("history entries = %d, want none: a table without rules keeps no history of its saves", history)
	}
}

func TestANewRowStoresItsRowFormulas(t *testing.T) {
	w := setupRowFormulas(t)

	row, err := w.CreateTask(context.Background(), "ws", "t-i", "invoice i9", "u1", "", "i9", time.Now().Unix(), map[string]any{"amount": "7"})
	if err != nil {
		t.Fatal(err)
	}

	if got := fmt.Sprint((*row)["total"]); got != "14" {
		t.Errorf("total = %q, want 14", got)
	}
}

func TestEveryRowOfATableWithoutRulesIsSortedAndFilteredByItsStoredRowFormula(t *testing.T) {
	w := setupRowFormulas(t)
	for id, amount := range map[string]string{"i1": "1", "i2": "5", "i4": "1.5"} {
		if _, err := w.UpdateTaskTx(context.Background(), "ws", "t-i", id, "amount", amount, amount, false, false, false, model.RowWriteGuard{}, ""); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	headers := []model.WorkspaceHeaders{{Name: "total", HeaderType: "TEXT", HeaderUsage: "calculations"}}
	rowsOf := func(filter model.SQLFilter, sortSQL string) []string {
		t.Helper()
		rows, _, _, err := w.GetRootTasksPagedWithSubtasks(ctx, "zz_roll_i", model.SQLFilter{}, filter, sortSQL, 0, 0, false)
		if err != nil {
			t.Fatal(err)
		}

		var ids []string
		for _, row := range rows {
			ids = append(ids, fmt.Sprint(row["id"]))
		}

		return ids
	}

	byTotal := "ORDER BY CAST(NULLIF(main.`total`, '') AS DECIMAL(30,6)) DESC, main.`total` DESC, main.id DESC"
	if got, want := rowsOf(model.SQLFilter{}, byTotal), []string{"i2", "i4", "i1"}; !slices.Equal(got, want) {
		t.Errorf("sorted by total, largest first = %v, want %v", got, want)
	}

	filter := func(op, value string) []string {
		f := w.BuildFilterSQLInline(model.FilterPayload{FlatFilters: []model.Filter{{Field: "total", Operator: op, Value: value}}}, headers, time.UTC, nil)
		return rowsOf(f, "ORDER BY main.id ASC")
	}

	if got, want := filter("is_set", ""), []string{"i1", "i2", "i4"}; !slices.Equal(got, want) {
		t.Errorf("total is set = %v, want %v", got, want)
	}

	if got, want := filter("is", "10"), []string{"i2"}; !slices.Equal(got, want) {
		t.Errorf("total is 10 = %v, want %v", got, want)
	}
}

// cycleRules stores on invoices a total, and on customers a mark, that each
// change on every save, as two lookups reading each other through stored
// calculations never settle.
type cycleRules struct {
	sumRules
	saves *atomic.Int64
}

func (r cycleRules) Calculate(_ context.Context, tableID string, rows []map[string]any) []map[string]string {
	field := map[string]string{"t-i": "total", "t-c": "mark"}[tableID]
	out := make([]map[string]string, len(rows))
	for i := range rows {
		out[i] = map[string]string{field: strconv.FormatInt(r.saves.Add(1), 10)}
	}

	return out
}

func (r cycleRules) RowFormulas(_ context.Context, tableID string) []string {
	return map[string][]string{"t-i": {"total"}, "t-c": {"mark"}}[tableID]
}

func TestASaveEndsWhenTwoLookupsReadEachOtherThroughStoredCalculations(t *testing.T) {
	w := setupRowFormulas(t)
	mustExec(t, "ALTER TABLE zz_roll_c ADD COLUMN mark VARCHAR(50) NULL")
	mustExec(t, `INSERT INTO workspace_fields (id, workspace_id, table_id, field_name, field_display_name, field_type, created_at, deleted_at, formula)
		VALUES ('f9', 'ws', 't-c', 'billed', 'Billed', 'calculations', 3, 0,
		'{"type":"rollup","name":"ROLLUP","args":[{"type":"table","value":"t-i"},{"type":"link","value":"customer"},{"type":"source","value":"total"},{"type":"op","value":"SUM"}]}'),
		('f10', 'ws', 't-i', 'who', 'Who', 'calculations', 3, 0,
		'{"type":"rollup","name":"ROLLUP","args":[{"type":"table","value":"t-c"},{"type":"link","value":"customer"},{"type":"source","value":"mark"},{"type":"op","value":"LOOKUP"}]}')`)
	w.SetDocumentRules(cycleRules{saves: &atomic.Int64{}})

	saved := make(chan error, 1)
	go func() {
		_, err := w.UpdateTaskTx(context.Background(), "ws", "t-c", "c1", "mark", "x", "x", false, false, false, model.RowWriteGuard{}, "u1")
		saved <- err
	}()

	select {
	case err := <-saved:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the save still runs after 30s: the lookups store each other again without end")
	}
}
