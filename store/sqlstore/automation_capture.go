// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	// links are the watched fields that link to other records; their value
	// is the set of records linked.
	links map[string]autoLink
}

type autoLink struct {
	junction string
	linkID   string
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

func newAutoCapture(off bool) *autoCapture {
	return &autoCapture{
		off:     off,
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

		if t.links, err = autoLinks(ctx, q, tableID, t.watched); err != nil {
			return nil, err
		}
	}

	c.tables[tableID] = t
	return t, nil
}

// autoLinks finds which of the fields link to other records, and where
// those links are kept. A single select keeps its choice in the row.
func autoLinks(ctx context.Context, q querier, tableID string, fields []string) (map[string]autoLink, error) {
	links := map[string]autoLink{}
	for _, f := range fields {
		var link autoLink
		var single bool
		err := q.QueryRowContext(ctx, `SELECT t.name, t.id, t.single_select FROM workspace_relationships r
			JOIN workspace_tables t ON t.id = r.linked_table_id
			WHERE r.table_id = ? AND r.table_name = ? AND (r.deleted_at IS NULL OR r.deleted_at = 0)
			ORDER BY r.created_at DESC LIMIT 1`, tableID, f).Scan(&link.junction, &link.linkID, &single)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && single) {
			continue
		}

		if err != nil {
			return nil, err
		}

		if err := checkIdents(link.junction); err != nil {
			return nil, err
		}

		links[f] = link
	}

	return links, nil
}

// watches answers whether an automation that is on watches a field of the
// table.
func (c *autoCapture) watches(ctx context.Context, q querier, tableID string) (bool, error) {
	if c.off {
		return false, nil
	}

	t, err := c.table(ctx, q, tableID)
	return t != nil && len(t.watched) > 0, err
}

// values reads the watched fields of rows, locked when lock is set, so a
// save that waited for another one reads what that one wrote.
func (c *autoCapture) values(ctx context.Context, tx *sql.Tx, t *autoTable, ids []string, lock bool) (map[string]map[string]any, error) {
	found := map[string]map[string]any{}
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}

	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := tx.QueryContext(ctx, "SELECT * FROM `"+t.name+"` WHERE id IN ("+sqlPlaceholders(len(chunk))+") ORDER BY id"+suffix,
			toInterfaceSlice(chunk)...)
		if err != nil {
			return nil, err
		}

		list, err := scanRowsToMaps(rows)
		rows.Close()
		if err != nil {
			return nil, err
		}

		for _, row := range list {
			kept := map[string]any{}
			for _, f := range t.watched {
				if _, link := t.links[f]; !link {
					kept[f] = row[f]
				}
			}

			found[fmt.Sprint(row["id"])] = kept
		}

		for f, link := range t.links {
			linked, err := linkedIDsTx(ctx, tx, link, chunk)
			if err != nil {
				return nil, err
			}

			for id, kept := range found {
				if slices.Contains(chunk, id) {
					kept[f] = linked[id]
				}
			}
		}
	}

	return found, nil
}

func linkedIDsTx(ctx context.Context, tx *sql.Tx, link autoLink, ids []string) (map[string][]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT table_item_id, parent_table_item_id FROM `"+link.junction+
		"` WHERE parent_table_id = ? AND table_item_id IN ("+sqlPlaceholders(len(ids))+")",
		append([]any{link.linkID}, toInterfaceSlice(ids)...)...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	linked := map[string][]string{}
	for rows.Next() {
		var row, target string
		if err := rows.Scan(&row, &target); err != nil {
			return nil, err
		}

		linked[row] = append(linked[row], target)
	}

	for _, targets := range linked {
		slices.Sort(targets)
	}

	return linked, rows.Err()
}

// keepTx locks the rows of tables whose automations watch fields, table by
// table and by id, and keeps their watched values as they are before the
// save writes them. Every write path locks its rows through docSave.lockTx
// before it writes, which calls this.
func (c *autoCapture) keepTx(ctx context.Context, tx *sql.Tx, refs []rowRef) error {
	if c.off {
		return nil
	}

	wanted := map[string][]string{}
	for _, ref := range refs {
		t, err := c.table(ctx, tx, ref.tableID)
		if err != nil {
			return err
		}

		if t == nil || len(t.watched) == 0 {
			continue
		}

		for _, id := range ref.ids {
			if c.old[ref.tableID][id] == nil {
				wanted[ref.tableID] = append(wanted[ref.tableID], id)
			}
		}
	}

	for _, tableID := range slices.Sorted(maps.Keys(wanted)) {
		ids := slices.Compact(slices.Sorted(slices.Values(wanted[tableID])))
		found, err := c.values(ctx, tx, c.tables[tableID], ids, true)
		if err != nil {
			return err
		}

		if c.old[tableID] == nil {
			c.old[tableID] = map[string]map[string]any{}
		}

		maps.Copy(c.old[tableID], found)
	}

	return nil
}

// remember keeps the watched fields of a row as they are before the save
// writes it.
func (c *autoCapture) remember(ctx context.Context, tx *sql.Tx, tableID, rowID string) error {
	return c.keepTx(ctx, tx, []rowRef{{tableID, []string{rowID}}})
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

	unknown := len(fields) == 0 && len(t.watched) > 0
	watched := slices.ContainsFunc(fields, func(f string) bool { return slices.Contains(t.watched, f) })
	if unknown || watched {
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
func (c *autoCapture) writeTx(ctx context.Context, tx *sql.Tx) error {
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
		ids := slices.DeleteFunc(slices.Sorted(maps.Keys(c.written[tableID])), func(id string) bool {
			return c.old[tableID][id] == nil || c.added[tableID][id]
		})

		after, err := c.values(ctx, tx, t, ids, false)
		if err != nil {
			return err
		}

		changes := map[string]map[string]model.AutomationChange{}
		for _, id := range ids {
			before, row := c.old[tableID][id], after[id]
			if row == nil {
				continue
			}

			for _, f := range t.watched {
				if sameValue(before[f], row[f]) {
					continue
				}

				if changes[id] == nil {
					changes[id] = map[string]model.AutomationChange{}
				}

				changes[id][f] = model.AutomationChange{Old: before[f], New: row[f]}
			}
		}

		if len(changes) == 0 {
			continue
		}

		changed := slices.Sorted(maps.Keys(changes))
		if err := c.insertTx(ctx, tx, tableID, model.AutomationEventRowUpdated, changed, changes, origin); err != nil {
			return err
		}
	}

	c.added = map[string]map[string]bool{}
	c.written = map[string]map[string]bool{}
	return nil
}

func (c *autoCapture) insertTx(ctx context.Context, tx *sql.Tx, tableID, kind string, ids []string,
	changes map[string]map[string]model.AutomationChange, origin model.AutomationOrigin) error {
	var workspaceID string
	if err := tx.QueryRowContext(ctx, `SELECT workspace_id FROM workspace_tables WHERE id = ?`, tableID).Scan(&workspaceID); err != nil {
		return err
	}

	status, source := model.AutomationEventPending, any(nil)
	if batch := model.AutomationBatchFrom(ctx); batch != "" {
		data, err := json.Marshal(map[string]string{"batch": batch})
		if err != nil {
			return err
		}

		status, source = model.AutomationEventHeld, data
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
			(id, workspace_id, table_id, kind, row_ids, changes, source, actor_id, origin_run_id, depth, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			model.NewID(), workspaceID, tableID, kind, rowIDs, changed, source, c.actor, origin.RunID, origin.Depth,
			status, now)
		if err != nil {
			return err
		}
	}

	return nil
}
