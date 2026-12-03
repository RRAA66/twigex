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

	meta, err := r.a.Store.Workspace.GetTableHeaderMeta(tableID)
	if err != nil {
		tlog.Errorw("Failed to read a document table's fields", "table_id", tableID, "error", err)
		return out
	}

	var calcs []model.WorkspaceAppSectionField
	for _, name := range slices.Sorted(maps.Keys(meta.Fields)) {
		f := meta.Fields[name]
		if f.FieldType == "calculations" && f.Formula != nil && !model.IsServerKeptColumn(name) {
			calcs = append(calcs, model.WorkspaceAppSectionField{HeaderName: name, FieldType: f.FieldType, Formula: f.Formula})
		}
	}

	if len(calcs) == 0 {
		return out
	}

	options := r.a.appOptionNames(ctx)
	for i, row := range rows {
		fields := make([]model.WorkspaceAppSectionField, 0, len(row))
		input := make(map[string]any, len(row))
		for name, v := range row {
			f := meta.Fields[name]
			fields = append(fields, model.WorkspaceAppSectionField{HeaderName: name, FieldType: f.FieldType, Formula: f.Formula})
			input[name] = calculationValue(v, f.FieldType)

			linkedID := meta.Links[name]
			if id, ok := input[name].(string); ok && id != "" && meta.LinkedTables[linkedID].SingleSelect {
				if option, found := options(linkedID, id); found {
					input[name] = option
				}
			}
		}

		for range 2 {
			for _, f := range calcs {
				if value, ok := appCalculation(f.Formula, fields, input); ok {
					input[f.HeaderName] = value
					out[i][f.HeaderName] = value
				}
			}
		}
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
