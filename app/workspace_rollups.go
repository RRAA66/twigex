// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// tableRollup is a calculated field of a table that comes from linked rows.
type tableRollup struct {
	name string
	spec model.RollupSpec
}

// fillRollups puts the value of each rollup into rows, which are as the
// database holds them. It reads once, however many rollups, and counts a row with nothing linked as the sum or count of nothing.
func (a *App) fillRollups(ctx context.Context, tableID string, rollups []tableRollup, rows []map[string]any) {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id, ok := row["id"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}

	if len(ids) == 0 {
		return
	}

	specs := make([]model.RollupSpec, len(rollups))
	for i, r := range rollups {
		specs[i] = r.spec
	}

	got, err := a.Store.Workspace.GetRollupValues(ctx, model.RollupQuery{TableID: tableID, Rollups: specs, RowIDs: ids})
	if err != nil {
		tlog.Errorw("Failed to work out a table's rollups", "table_id", tableID, "error", err)
		return
	}

	for i, r := range rollups {
		for _, row := range rows {
			id, _ := row["id"].(string)
			row[r.name] = rollupText(r.spec.Op, got[i].Values[id], got[i].Numeric)
		}
	}
}

// rollupText shows a rollup's value: a number to two decimals at most, a SUM
// or COUNT of no rows as 0, and nothing for the rest.
func rollupText(op, value string, numeric bool) string {
	if value == "" {
		if op == "SUM" || op == "COUNT" {
			return "0"
		}

		return ""
	}

	if n, err := strconv.ParseFloat(value, 64); err == nil && numeric && op != "LOOKUP" {
		return jsNumber(roundDecimals(n, 2, math.Round))
	}

	return value
}

// rollupNumber reads a rollup's text as a number for a total; a date or text
// is not one.
func rollupNumber(v any) (float64, bool) {
	text, ok := v.(string)
	if !ok {
		return 0, false
	}

	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)

	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

// GetRollupSources lists what a rollup column of the table can be built from.
func (a *App) GetRollupSources(ctx context.Context, workspaceID, tableID string, user model.User) ([]model.RollupSource, *model.AppError) {
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionEditFields, model.PermissionEditFields) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	sources, err := a.Store.Workspace.GetRollupSources(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to read what a rollup can use", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.rollup_sources_failed", http.StatusInternalServerError)
	}

	if sources == nil {
		sources = []model.RollupSource{}
	}

	return sources, nil
}

// checkRollupFormula refuses a rollup that reads a link or field the tables
// do not have, or a table of another workspace.
func (a *App) checkRollupFormula(ctx context.Context, workspaceID, tableID string, formula *model.FormulaSpec) *model.AppError {
	spec, ok := formula.Rollup()
	if !ok {
		return nil
	}

	invalid := model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, spec.TableID); appErr != nil {
		return invalid
	}

	sources, err := a.Store.Workspace.GetRollupSources(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to check a rollup", "table_id", tableID, "error", err)
		return model.NewAppError("workspace.field_formula_update_failed", http.StatusInternalServerError)
	}

	for _, s := range sources {
		if s.TableID != spec.TableID || s.LinkField != spec.LinkField || s.Lookup != (spec.Op == "LOOKUP") {
			continue
		}

		for _, f := range s.Fields {
			if f.Name == spec.SourceField {
				return nil
			}
		}

		if spec.Op == "COUNT" {
			return nil
		}
	}

	return invalid
}
