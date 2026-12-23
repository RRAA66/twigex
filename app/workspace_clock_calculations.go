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

const (
	// clockStoredFrom is how many rows a table has before its calculations
	// that read the clock are stored and stored again every hour, rather
	// than worked out for every row a footer, sort or filter reads.
	clockStoredFrom = 20_000
	// clockReadBelow is how few rows such a table has before they are worked
	// out on read again; the gap keeps a table near the line from switching
	// back and forth.
	clockReadBelow = 15_000
	// clockModeAge is how long a table's clock mode is kept before it is read
	// again, for a change made by another server.
	clockModeAge = time.Minute
)

type keptClockMode struct {
	mode string
	read time.Time
}

// clockMode is how a table keeps its calculations that read the clock.
func (a *App) clockMode(ctx context.Context, tableID string) string {
	if kept, ok := a.clockModes.Load(tableID); ok && time.Since(kept.(keptClockMode).read) < clockModeAge {
		return kept.(keptClockMode).mode
	}

	mode, _, err := a.Store.Workspace.TableClock(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to read how a table keeps its calculations that read the clock", "table_id", tableID, "error", err)
		return model.ClockRead
	}

	a.clockModes.Store(tableID, keptClockMode{mode: mode, read: time.Now()})

	return mode
}

// keepClockCalculations stores the calculations that read the clock of the
// tables counts names that have storedFrom rows or more, and stores them again
// once an hour; a table with fewer than readBelow rows works them out on read
// again.
func (a *App) keepClockCalculations(ctx context.Context, counts map[string]int64, now time.Time, storedFrom, readBelow int64) {
	hour := now.Truncate(time.Hour).Unix()
	for _, tableID := range slices.Sorted(maps.Keys(counts)) {
		mode, refreshedAt, err := a.Store.Workspace.TableClock(ctx, tableID)
		if err != nil {
			tlog.Errorw("Failed to read how a table keeps its calculations that read the clock", "table_id", tableID, "error", err)
			continue
		}

		var fields []string
		if engine := a.tableCalculationsOf(ctx, tableID); engine != nil {
			fields = engine.clockReaders()
		}

		n := counts[tableID]
		switch {
		case mode != model.ClockStored && n >= storedFrom && len(fields) > 0:
			if a.setClockMode(ctx, tableID, model.ClockStored, 0) {
				a.storeClockReaders(ctx, tableID, fields, hour)
			}
		case mode == model.ClockStored && (n < readBelow || len(fields) == 0):
			if a.setClockMode(ctx, tableID, model.ClockRead, 0) {
				a.publishClockReaders(ctx, tableID, fields)
			}
		case mode == model.ClockStored && refreshedAt < hour:
			a.storeClockReaders(ctx, tableID, fields, hour)
		}
	}
}

// setClockMode keeps a table's clock mode and has this server's reads and
// saves follow it at once.
func (a *App) setClockMode(ctx context.Context, tableID, mode string, refreshedAt int64) bool {
	busy, err := a.Store.Workspace.SetTableClock(ctx, tableID, mode, refreshedAt)
	if err != nil || busy {
		if err != nil {
			tlog.Errorw("Failed to keep how a table keeps its calculations that read the clock", "table_id", tableID, "mode", mode, "error", err)
		}

		return false
	}

	a.clockModes.Store(tableID, keptClockMode{mode: mode, read: time.Now()})
	a.forgetRowFormulas(tableID)

	return true
}

// storeClockReaders stores again the calculations that read the clock of
// every row of a table, and tells its viewers once.
func (a *App) storeClockReaders(ctx context.Context, tableID string, fields []string, hour int64) {
	started := time.Now()
	for after := ""; ; {
		next, err := a.Store.Workspace.RefreshStoredValues(ctx, tableID, fields, after, readersBatch)
		if err != nil {
			tlog.Errorw("Failed to store a table's calculations that read the clock", "table_id", tableID, "error", err)
			return
		}

		if next == "" {
			break
		}

		after = next
	}

	if _, err := a.Store.Workspace.SetTableClock(ctx, tableID, model.ClockStored, hour); err != nil {
		tlog.Errorw("Failed to keep when a table's calculations that read the clock were stored", "table_id", tableID, "error", err)
	}

	tlog.Infow("Stored a table's calculations that read the clock", "table_id", tableID, "fields", fields, "took", time.Since(started).String())
	a.publishClockReaders(ctx, tableID, fields)
}

func (a *App) publishClockReaders(ctx context.Context, tableID string, fields []string) {
	workspaceID, err := a.Store.Workspace.GetTableWorkspaceID(ctx, tableID)
	if err != nil {
		tlog.Warnw("Failed to find the workspace of a table whose clock calculations changed", "table_id", tableID, "error", err)
		return
	}

	a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, fields)
}
