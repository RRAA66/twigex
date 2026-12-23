// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"time"

	"github.com/twigex/twigex/tlog"
)

const (
	// totalsMinRows is how many rows a table has before its footer totals
	// are kept: below it, totalling its rows is quick.
	totalsMinRows = 20_000
	// totalsTick is how often kept totals are built and their deltas folded.
	totalsTick = 10 * time.Second
	// totalsRebuildAge is how old kept totals get before they are built
	// again from the rows, a net for a write that left no delta.
	totalsRebuildAge = 24 * time.Hour
)

// KeepTableTotals keeps the footer totals of large tables until ctx ends:
// it builds the totals of those that have none, are stale or a day old, and
// folds the deltas of the others.
func (a *App) KeepTableTotals(ctx context.Context) {
	if err := a.Store.Workspace.MarkEveryTableTotalsStale(ctx); err != nil {
		tlog.Errorw("Failed to have the kept table totals built again", "error", err)
	}

	ticker := time.NewTicker(totalsTick)
	defer ticker.Stop()

	for {
		a.keepTableTotalsOnce(ctx, time.Now())

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// KeepTableSizes counts the rows of every table at the start of each hour,
// which decides whose totals are kept, and keeps their calculations that
// read the clock, until ctx ends.
func (a *App) KeepTableSizes(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	var counted time.Time
	for {
		if now := time.Now(); now.Truncate(time.Hour) != counted {
			counted = now.Truncate(time.Hour)
			a.keepClockCalculations(ctx, a.countTableRows(ctx), now, clockStoredFrom, clockReadBelow)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *App) countTableRows(ctx context.Context) map[string]int64 {
	counts, err := a.Store.Workspace.CountTableRows(ctx)
	if err != nil {
		tlog.Errorw("Failed to count the rows of the tables", "error", err)
	}

	return counts
}

// keepTableTotalsOnce does one round of KeepTableTotals.
func (a *App) keepTableTotalsOnce(ctx context.Context, now time.Time) {
	build, fold, err := a.Store.Workspace.TotalsWork(ctx, totalsMinRows, now.Add(-totalsRebuildAge).Unix())
	if err != nil {
		tlog.Errorw("Failed to list the tables whose totals are kept", "error", err)
		return
	}

	for _, tableID := range build {
		started := time.Now()
		built, err := a.Store.Workspace.BuildTableTotals(ctx, tableID)
		switch {
		case err != nil:
			tlog.Warnw("Failed to build a table's totals; the next round tries again", "table_id", tableID, "error", err)
		case built:
			tlog.Infow("Built a table's totals", "table_id", tableID, "took", time.Since(started).String())
		}
	}

	for _, tableID := range fold {
		if err := a.Store.Workspace.FoldTableTotals(ctx, tableID); err != nil {
			tlog.Warnw("Failed to fold a table's totals; the next round tries again", "table_id", tableID, "error", err)
		}
	}
}
