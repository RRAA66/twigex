// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/twigex/twigex/model"
)

// autoTable is what the automations that are on for a table listen to.
type autoTable struct {
	name    string
	created bool
	watched []string
}

// autoCapture collects, during one save, what the automations of the
// touched tables listen to, and writes it as events in the save's
// transaction, so an event exists exactly when the save commits.
type autoCapture struct {
	off     bool
	actor   string
	tables  map[string]*autoTable
	added   map[string]map[string]bool
	written map[string]map[string]bool
	old     map[string]map[string]map[string]any
}

func newAutoCapture() *autoCapture {
	return &autoCapture{
		tables:  map[string]*autoTable{},
		added:   map[string]map[string]bool{},
		written: map[string]map[string]bool{},
		old:     map[string]map[string]map[string]any{},
	}
}

// table answers what the automations that are on for a table listen to;
// nil when none is on, which costs one indexed lookup per table and save.
func (c *autoCapture) table(ctx context.Context, q querier, tableID string) (*autoTable, error) {
	if t, seen := c.tables[tableID]; seen {
		return t, nil
	}

	rows, err := q.QueryContext(ctx, `SELECT trigger_type, COALESCE(trigger_config, '{}') FROM workspace_automations
		WHERE scope_type = ? AND scope_id = ? AND state = ? AND deleted_at = 0`,
		model.AutomationScopeTable, tableID, model.AutomationStateOn)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var t *autoTable
	for rows.Next() {
		var kind, raw string
		if err := rows.Scan(&kind, &raw); err != nil {
			return nil, err
		}

		if t == nil {
			t = &autoTable{}
		}

		switch kind {
		case model.AutomationTriggerRowCreated:
			t.created = true
		case model.AutomationTriggerFieldChanged:
			var cfg model.AutomationFieldChange
			if json.Unmarshal([]byte(raw), &cfg) == nil && cfg.Field != "" && !slices.Contains(t.watched, cfg.Field) {
				t.watched = append(t.watched, cfg.Field)
			}
		}
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if t != nil {
		if err := q.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&t.name); err != nil {
			return nil, err
		}

		if err := checkIdents(t.name); err != nil {
			return nil, err
		}
	}

	c.tables[tableID] = t
	return t, nil
}

// remember keeps the watched fields of a row as they are before the save
// writes it.
func (c *autoCapture) remember(ctx context.Context, tx *sql.Tx, w *workspaceRepository, tableID, rowID string) error {
	if c.off {
		return nil
	}

	t, err := c.table(ctx, tx, tableID)
	if err != nil || t == nil || len(t.watched) == 0 {
		return err
	}

	if c.old[tableID] != nil && c.old[tableID][rowID] != nil {
		return nil
	}

	row, err := w.SelectTaskByIDTx(tx, t.name, rowID)
	if err != nil || row == nil {
		return err
	}

	if c.old[tableID] == nil {
		c.old[tableID] = map[string]map[string]any{}
	}

	kept := map[string]any{}
	for _, f := range t.watched {
		kept[f] = (*row)[f]
	}

	c.old[tableID][rowID] = kept
	return nil
}

// note records a row the save added or wrote.
func (c *autoCapture) note(ctx context.Context, q querier, tableID, rowID string, added bool, fields []string) error {
	if c.off {
		return nil
	}

	t, err := c.table(ctx, q, tableID)
	if err != nil || t == nil {
		return err
	}

	if added {
		if t.created {
			mark(c.added, tableID, rowID)
		}

		return nil
	}

	if slices.ContainsFunc(fields, func(f string) bool { return slices.Contains(t.watched, f) }) {
		mark(c.written, tableID, rowID)
	}

	return nil
}

func mark(set map[string]map[string]bool, tableID, rowID string) {
	if set[tableID] == nil {
		set[tableID] = map[string]bool{}
	}

	set[tableID][rowID] = true
}

// writeTx inserts the save's events: one per table and kind, with at most
// model.AutomationEventMaxRows rows each. An update keeps only the watched
// fields whose value changed, and only of rows whose old values it kept.
func (c *autoCapture) writeTx(ctx context.Context, tx *sql.Tx, w *workspaceRepository) error {
	if c.off {
		return nil
	}

	origin := model.AutomationOriginFrom(ctx)
	for _, tableID := range slices.Sorted(maps.Keys(c.added)) {
		ids := slices.Sorted(maps.Keys(c.added[tableID]))
		if err := c.insertTx(ctx, tx, tableID, model.AutomationEventRowCreated, ids, nil, origin); err != nil {
			return err
		}
	}

	for _, tableID := range slices.Sorted(maps.Keys(c.written)) {
		t := c.tables[tableID]
		changes := map[string]map[string]model.AutomationChange{}
		for _, id := range slices.Sorted(maps.Keys(c.written[tableID])) {
			before := c.old[tableID][id]
			if before == nil || c.added[tableID][id] {
				continue
			}

			row, err := w.SelectTaskByIDTx(tx, t.name, id)
			if err != nil {
				return err
			}

			if row == nil {
				continue
			}

			for _, f := range t.watched {
				if sameValue(before[f], (*row)[f]) {
					continue
				}

				if changes[id] == nil {
					changes[id] = map[string]model.AutomationChange{}
				}

				changes[id][f] = model.AutomationChange{Old: plain(before[f]), New: plain((*row)[f])}
			}
		}

		if len(changes) == 0 {
			continue
		}

		ids := slices.Sorted(maps.Keys(changes))
		if err := c.insertTx(ctx, tx, tableID, model.AutomationEventRowUpdated, ids, changes, origin); err != nil {
			return err
		}
	}

	c.added = map[string]map[string]bool{}
	c.written = map[string]map[string]bool{}
	return nil
}

func plain(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}

	return v
}

func (c *autoCapture) insertTx(ctx context.Context, tx *sql.Tx, tableID, kind string, ids []string,
	changes map[string]map[string]model.AutomationChange, origin model.AutomationOrigin) error {
	var workspaceID string
	if err := tx.QueryRowContext(ctx, `SELECT workspace_id FROM workspace_tables WHERE id = ?`, tableID).Scan(&workspaceID); err != nil {
		return err
	}

	now := time.Now().Unix()
	for chunk := range slices.Chunk(ids, model.AutomationEventMaxRows) {
		part := map[string]map[string]model.AutomationChange{}
		for _, id := range chunk {
			if changes[id] != nil {
				part[id] = changes[id]
			}
		}

		rowIDs, err := json.Marshal(chunk)
		if err != nil {
			return err
		}

		var changed any
		if len(part) > 0 {
			data, err := json.Marshal(part)
			if err != nil {
				return err
			}

			changed = data
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO workspace_automation_events
			(id, workspace_id, table_id, kind, row_ids, changes, actor_id, origin_run_id, depth, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			model.NewID(), workspaceID, tableID, kind, rowIDs, changed, c.actor, origin.RunID, origin.Depth,
			model.AutomationEventPending, now)
		if err != nil {
			return err
		}
	}

	return nil
}
