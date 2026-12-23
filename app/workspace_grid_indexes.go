// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"time"

	"github.com/twigex/twigex/tlog"
)

// EnsureGridIndexesOnce gives every task and link table the indexes a table
// of its kind is made with today, in the background. Tables that fail are
// tried again at the next start.
func (a *App) EnsureGridIndexesOnce() {
	a.runMigration("grid_order_indexes", func() error {
		ctx := context.Background()
		tasks, links, err := a.Store.Workspace.GetGridTables(ctx)
		if err != nil {
			return err
		}

		started := time.Now()
		done, failed := 0, 0
		ensure := func(name string, link bool) {
			if err := a.Store.Workspace.EnsureGridIndexes(ctx, name, link); err != nil {
				failed++
				tlog.Warnw("Failed to add a table's grid indexes; the next start tries again", "table", name, "error", err)
			}

			done++
			if done%50 == 0 {
				tlog.Infow("Adding grid indexes", "tables_done", done, "tables", len(tasks)+len(links))
			}
		}

		for _, name := range tasks {
			ensure(name, false)
		}

		for _, name := range links {
			ensure(name, true)
		}

		tlog.Infow("Added grid indexes", "tables", done, "failed", failed, "took", time.Since(started).String())
		if failed > 0 {
			return fmt.Errorf("%d of %d tables have no grid indexes yet", failed, done)
		}

		return nil
	})
}
