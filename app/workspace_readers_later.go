// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const readersBatch = 1000

// storeReadersJob stores again, after the save that queued it, the rows
// whose lookups and rollups read what it wrote, a batch at a time, and has
// each batch's table read again by its viewers. A batch that is stored
// twice, as after a restart, writes nothing new.
type storeReadersJob struct{ a *App }

func (storeReadersJob) Type() string { return model.JobTypeStoreReaders }

func (j storeReadersJob) Run(ctx context.Context, job *model.Job) error {
	var payload model.StoreReadersPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return err
	}

	for _, tableID := range slices.Sorted(maps.Keys(payload.Readers)) {
		workspaceID, err := j.a.Store.Workspace.GetTableWorkspaceID(ctx, tableID)
		if err != nil {
			tlog.Warnw("Failed to find the workspace of rows to store again", "table_id", tableID, "error", err)
			continue
		}

		for batch := range slices.Chunk(payload.Readers[tableID], readersBatch) {
			if err := j.a.Store.Workspace.RefreshReaders(ctx, tableID, batch, payload.Depth); err != nil {
				return err
			}

			j.a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, nil)
		}
	}

	return nil
}
