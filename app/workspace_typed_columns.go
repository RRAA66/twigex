// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// typedRetry is how long a table whose typed columns could not be added waits
// before a grid read tries again.
const typedRetry = 10 * time.Minute

// numericCalculations names a table's calculated fields that may hold
// numbers: not calculations that give text, nor a rollup that joins.
func numericCalculations(meta *model.TableHeaderMeta) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(meta.Fields)) {
		f := meta.Fields[name]
		if f.FieldType != "calculations" || model.IsServerKeptColumn(name) || holdsTextFormula(f.Formula) {
			continue
		}

		if joinsRows(f.Formula) {
			continue
		}

		names = append(names, name)
	}

	return names
}

// joinsRows is whether a formula is a rollup that joins the text of rows.
func joinsRows(f *model.FormulaSpec) bool {
	if f == nil {
		return false
	}

	spec, ok := f.Rollup()

	return ok && spec.Op == "JOIN"
}

// ensureTypedColumns gives each numeric calculation of the table its typed
// column and index.
func (a *App) ensureTypedColumns(ctx context.Context, tableID string) error {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil || meta == nil {
		return err
	}

	fields := numericCalculations(meta)
	if len(fields) == 0 {
		return nil
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return err
	}

	return a.Store.Workspace.EnsureTypedColumns(ctx, tableName, fields)
}

// ensureTypedColumnsLater adds the typed columns a table lacks in the
// background, trying a table at most once every typedRetry.
func (a *App) ensureTypedColumnsLater(tableID string) {
	now := time.Now()
	if last, tried := a.typedTries.LoadOrStore(tableID, now); tried {
		if now.Sub(last.(time.Time)) < typedRetry || !a.typedTries.CompareAndSwap(tableID, last, now) {
			return
		}
	}

	go func() {
		if err := a.ensureTypedColumns(context.Background(), tableID); err != nil {
			tlog.Warnw("Failed to add a table's typed number columns; a later read tries again", "table_id", tableID, "error", err)
		}
	}()
}

// markTypedHeaders marks the numeric calculations among headers that have a
// typed column, and has the ones that lack it added.
func (a *App) markTypedHeaders(ctx context.Context, tableID, tableName string, headers []model.WorkspaceHeaders) {
	typed, err := a.Store.Workspace.TypedColumns(ctx, tableName)
	if err != nil {
		tlog.Errorw("Failed to read a table's typed number columns", "table_id", tableID, "error", err)
		return
	}

	calculated := calculatedSet(headers)
	missing := false
	for i := range headers {
		h := &headers[i]
		if !calculated(h.Name) || joinsRows(h.Formula) {
			continue
		}

		h.Typed = typed[h.Name]
		missing = missing || !h.Typed
	}

	if missing {
		a.ensureTypedColumnsLater(tableID)
	}
}

// sortOrders is rollupOrder with each typed calculation ordered by its typed
// column, which its index holds in order. Text and blanks have no number, so
// they come together, before the numbers in an ascending sort.
func sortOrders(headers []model.WorkspaceHeaders) map[string]string {
	order := rollupOrder(headers)
	for _, h := range headers {
		if _, ok := order[h.Name]; !ok && h.Typed {
			order[h.Name] = "main.`" + model.TypedColumn(h.Name) + "`"
		}
	}

	return order
}

// EnsureTypedColumnsOnce gives every table's numeric calculations their typed
// columns, once, in the background.
func (a *App) EnsureTypedColumnsOnce() {
	a.runMigration("typed_number_columns", func() error {
		ctx := context.Background()
		tables, err := a.Store.Workspace.GetCalculatedTableIDs(ctx)
		if err != nil {
			return err
		}

		started := time.Now()
		var failed int
		for i, tableID := range tables {
			if err := a.ensureTypedColumns(ctx, tableID); err != nil {
				failed++
				tlog.Warnw("Failed to add a table's typed number columns; a later read tries again", "table_id", tableID, "error", err)
			}

			if (i+1)%50 == 0 {
				tlog.Infow("Adding typed number columns", "tables_done", i+1, "tables", len(tables))
			}
		}

		tlog.Infow("Added typed number columns", "tables", len(tables), "failed", failed, "took", time.Since(started).String())

		return nil
	})
}
