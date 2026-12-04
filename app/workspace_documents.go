// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// documentRules is the one engine a document's save works its calculated
// fields and totals out with, the App Builder's, so a row saved from the
// Grid stores what an app submission of it would. The browser only
// previews.
type documentRules struct {
	a *App
}

func (r documentRules) Total(op string, values []any) string {
	nums := make([]float64, len(values))
	for i, v := range values {
		if v != nil {
			nums[i] = toFloatValue(fmt.Sprint(v))
		}
	}

	total := math.Round(reduceAggregateValues(op, nums)*100) / 100

	return strconv.FormatFloat(total, 'f', -1, 64)
}

// Calculate works each row's calculated fields out from the row as saved,
// read as an app's calculation reads its answers: a number as its column
// stores it and a select field by its option's name. A calculation may read
// another, so they are worked out twice.
func (r documentRules) Calculate(ctx context.Context, tableID string, rows []map[string]any) []map[string]string {
	out := make([]map[string]string, len(rows))
	for i := range out {
		out[i] = map[string]string{}
	}

	engine := r.a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return out
	}

	for i, row := range rows {
		out[i] = engine.work(row)
	}

	return out
}

// calculationValue is a saved value as an app's answer gives it: text, a
// number as its column keeps it, a day as YYYY-MM-DD.
func calculationValue(v any, fieldType string) any {
	switch val := v.(type) {
	case nil:
		return nil
	case time.Time:
		return val.Format("2006-01-02")
	case []byte:
		v = string(val)
	}

	text := fmt.Sprint(v)
	if fieldType == "number" || fieldType == "decimal" {
		if stored, ok := storedNumber(text, fieldType); ok {
			return stored
		}
	}

	return text
}

// publishDocuments sends again the rows a save worked out besides the one
// written: a line's parent, whose totals follow its lines.
func (a *App) publishDocuments(ctx context.Context, workspaceID, tableID string, rowIDs []string) {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules to send its documents", "table_id", tableID, "error", err)
		return
	}

	i := slices.IndexFunc(rules, func(r model.WorkspaceTableRules) bool { return r.TableID == tableID && r.LinesOfTableID != "" })
	if i < 0 {
		return
	}

	parents, err := a.Store.Workspace.GetLineParents(ctx, tableID, rowIDs)
	if err != nil {
		tlog.Warnw("Failed to find the parents of saved lines", "table_id", tableID, "error", err)
		return
	}

	for _, parent := range slices.Compact(slices.Sorted(maps.Values(parents))) {
		a.publishTaskRow(ctx, "task_updated", workspaceID, rules[i].LinesOfTableID, parent)
	}
}

// withKeptFields adds to restricted, read-only, the fields a document
// table's rules keep, so the grid offers no edit its save would refuse.
func (a *App) withKeptFields(ctx context.Context, tableID string, restricted map[string]string) map[string]string {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to read a table's rules for its headers", "table_id", tableID, "error", err)
		return restricted
	}

	i := slices.IndexFunc(rules, func(r model.WorkspaceTableRules) bool { return r.TableID == tableID })
	if i < 0 || !ruledTables(rules)(tableID) {
		return restricted
	}

	var kept []string
	if n := rules[i].Rules.AutoNumber; n != nil && n.Field != "" {
		kept = append(kept, n.Field)
	}

	for _, t := range rules[i].Rules.Totals {
		kept = append(kept, t.TargetField)
	}

	if len(kept) == 0 {
		return restricted
	}

	merged := maps.Clone(restricted)
	if merged == nil {
		merged = map[string]string{}
	}

	for _, field := range kept {
		if merged[field] != model.FieldAccessHidden {
			merged[field] = model.FieldAccessReadOnly
		}
	}

	return merged
}

const (
	refreshBatch = 500
	// refreshBudget is how long a request stores values again itself; a
	// larger table goes on after it has answered.
	refreshBudget = time.Second
)

// refreshStoredValues stores again what the server works out for fields in
// every live row of a table, in batches, and tells the table's viewers once
// done so they read the rows again.
func (a *App) refreshStoredValues(ctx context.Context, workspaceID, tableID string, fields []string) {
	if len(fields) == 0 {
		return
	}

	started := time.Now()
	after := ""
	for time.Since(started) < refreshBudget {
		var err error
		if after, err = a.Store.Workspace.RefreshStoredValues(ctx, tableID, fields, after, refreshBatch); err != nil {
			tlog.Errorw("Failed to store a table's values again", "table_id", tableID, "fields", fields, "error", err)
			return
		}

		if after == "" {
			a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, fields)
			return
		}
	}

	go a.refreshRestOfTable(context.WithoutCancel(ctx), workspaceID, tableID, fields, after)
}

func (a *App) refreshRestOfTable(ctx context.Context, workspaceID, tableID string, fields []string, after string) {
	for after != "" {
		batchCtx, cancel := a.dbCtx(ctx)
		next, err := a.Store.Workspace.RefreshStoredValues(batchCtx, tableID, fields, after, refreshBatch)
		cancel()
		if err != nil {
			tlog.Errorw("Failed to store a table's values again", "table_id", tableID, "fields", fields, "after", after, "error", err)
			return
		}

		after = next
	}

	a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, fields)
}

func (a *App) publishStoredValuesRefreshed(ctx context.Context, workspaceID, tableID string, fields []string) {
	a.publishProjectChange(ctx, projectChange{kind: "stored_values_refreshed", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"fields": fields}})
}

// readers lists name and the calculations that read it, directly or
// through other calculations.
func (c *tableCalculations) readers(name string) []string {
	names := []string{name}
	for grew := true; grew; {
		grew = false
		for _, f := range c.calcs {
			if slices.Contains(names, f.name) {
				continue
			}

			if slices.ContainsFunc(names, func(n string) bool { return referencesField(f.spec, n) }) {
				names = append(names, f.name)
				grew = true
			}
		}
	}

	return names
}
