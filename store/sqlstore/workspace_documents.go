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
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/twigex/twigex/model"
)

// SetDocumentRules gives the store the engine that works out a document's
// calculated fields and totals on every save.
func (w *workspaceRepository) SetDocumentRules(rules model.DocumentRules) {
	w.documentRules = rules
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// docTable is a table that takes part in documents: it holds the lines of
// another table, or another table holds its lines.
type docTable struct {
	id, name    string
	linesOf     string
	linkField   string
	rules       model.TableRules
	linesTables []string
}

func (t *docTable) isParent() bool {
	return len(t.linesTables) > 0
}

// kept answers whether the table's rules keep a field, so nobody types it.
func (t *docTable) kept(field string) bool {
	if n := t.rules.AutoNumber; n != nil && n.Field == field {
		return true
	}

	return slices.ContainsFunc(t.rules.Totals, func(r model.TableTotalRule) bool { return r.TargetField == field })
}

type rowRef struct {
	tableID string
	ids     []string
}

// docSave is one save of documents, the parent rows with their lines. The
// parents are locked before anything of them is written, and once it is,
// their fetched values, numbers, calculations and totals are worked out in
// the same transaction. Tables that take no part in a document cost one
// lookup each and nothing else.
type docSave struct {
	w      *workspaceRepository
	tables map[string]*docTable
	// rows are the rows written, by table, with the fields written.
	rows map[string]map[string]map[string]bool
	// added are the rows the save adds, which take a number.
	added map[string]bool
	// fetch fills fetched values from a link the save changed. A form or
	// an app sends them as their page showed them, maybe changed by hand.
	fetch bool
}

func (w *workspaceRepository) newDocSave() *docSave {
	return &docSave{w: w, tables: map[string]*docTable{}, rows: map[string]map[string]map[string]bool{}, added: map[string]bool{}}
}

// table reads what a table's rules say of documents; nil for a table that
// takes no part in one.
func (d *docSave) table(ctx context.Context, q querier, tableID string) (*docTable, error) {
	if t, seen := d.tables[tableID]; seen {
		return t, nil
	}

	rows, err := q.QueryContext(ctx, `SELECT table_id, lines_of_table_id, lines_link_field, COALESCE(rules, '{}')
		FROM workspace_table_rules WHERE table_id = ? OR lines_of_table_id = ?`, tableID, tableID)
	if err != nil {
		return nil, err
	}

	t := &docTable{id: tableID}
	for rows.Next() {
		var id, linesOf, field, raw string
		if err := rows.Scan(&id, &linesOf, &field, &raw); err != nil {
			rows.Close()
			return nil, err
		}

		if id != tableID {
			t.linesTables = append(t.linesTables, id)
			continue
		}

		t.linesOf, t.linkField = linesOf, field
		if err := json.Unmarshal([]byte(raw), &t.rules); err != nil {
			rows.Close()
			return nil, err
		}
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if t.linesOf == "" && !t.isParent() {
		d.tables[tableID] = nil
		return nil, nil
	}

	slices.Sort(t.linesTables)
	if err := q.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&t.name); err != nil {
		return nil, err
	}

	if err := checkIdents(t.name); err != nil {
		return nil, err
	}

	d.tables[tableID] = t
	return t, nil
}

// keptField answers whether the rules of a document table keep the field.
func (d *docSave) keptField(ctx context.Context, q querier, tableID, field string) (bool, error) {
	t, err := d.table(ctx, q, tableID)
	if err != nil || t == nil {
		return false, err
	}

	return t.kept(field), nil
}

// lockTx locks the documents the rows belong to, each parent once and all
// in one order, before any of the rows is written: a line's parent, or the
// row itself when it is a parent.
func (d *docSave) lockTx(ctx context.Context, tx *sql.Tx, refs ...rowRef) error {
	parents := map[string][]string{}
	for _, ref := range refs {
		t, err := d.table(ctx, tx, ref.tableID)
		if err != nil {
			return err
		}

		if t == nil || len(ref.ids) == 0 {
			continue
		}

		if !t.isParent() {
			found, err := lineParentsTx(ctx, tx, t.id, ref.ids)
			if err != nil {
				return err
			}

			parents[t.linesOf] = append(parents[t.linesOf], slices.Collect(maps.Values(found))...)
			continue
		}

		parents[t.id] = append(parents[t.id], ref.ids...)
	}

	for _, tableID := range slices.Sorted(maps.Keys(parents)) {
		t, err := d.table(ctx, tx, tableID)
		if err != nil {
			return err
		}

		if t == nil {
			continue
		}

		ids := slices.Compact(slices.Sorted(slices.Values(parents[tableID])))
		for chunk := range slices.Chunk(ids, lineBatch) {
			rows, err := tx.QueryContext(ctx, "SELECT id FROM `"+t.name+"` WHERE id IN ("+sqlPlaceholders(len(chunk))+") ORDER BY id FOR UPDATE",
				toInterfaceSlice(chunk)...)
			if err != nil {
				return err
			}

			rows.Close()
		}
	}

	return nil
}

// touch records that a row of the table was written, with the fields
// written; nothing for a table that takes no part in a document.
func (d *docSave) touch(ctx context.Context, q querier, tableID, rowID string, fields ...string) error {
	t, err := d.table(ctx, q, tableID)
	if err != nil || t == nil {
		return err
	}

	if d.rows[tableID] == nil {
		d.rows[tableID] = map[string]map[string]bool{}
	}

	if d.rows[tableID][rowID] == nil {
		d.rows[tableID][rowID] = map[string]bool{}
	}

	for _, f := range fields {
		d.rows[tableID][rowID][f] = true
	}

	return nil
}

// add records a row the save adds.
func (d *docSave) add(ctx context.Context, q querier, tableID, rowID string, fields ...string) error {
	d.added[tableID+"/"+rowID] = true
	return d.touch(ctx, q, tableID, rowID, fields...)
}

const maxDocumentDepth = 5

// finishTx works out every document the save touched: its rows' fetched
// values and calculations first, then each parent's totals over its lines,
// number and calculations. A parent waits until no table holding its lines
// has rows left to work out, so its totals read their final values.
func (d *docSave) finishTx(ctx context.Context, tx *sql.Tx) error {
	work := d.rows
	d.rows = map[string]map[string]map[string]bool{}

	for range maxDocumentDepth {
		if len(work) == 0 {
			return nil
		}

		next := map[string]map[string]map[string]bool{}
		later := func(tableID, id string, fields map[string]bool) {
			if next[tableID] == nil {
				next[tableID] = map[string]map[string]bool{}
			}

			if next[tableID][id] == nil {
				next[tableID][id] = map[string]bool{}
			}

			maps.Copy(next[tableID][id], fields)
		}

		for _, tableID := range slices.Sorted(maps.Keys(work)) {
			t := d.tables[tableID]
			waits := slices.ContainsFunc(t.linesTables, func(lines string) bool { return work[lines] != nil })

			ids := slices.Sorted(maps.Keys(work[tableID]))
			if waits {
				for _, id := range ids {
					later(tableID, id, work[tableID][id])
				}

				continue
			}

			for _, id := range ids {
				if err := d.saveRowTx(ctx, tx, t, id, work[tableID][id]); err != nil {
					return err
				}
			}

			if t.linesOf == "" {
				continue
			}

			if _, err := d.table(ctx, tx, t.linesOf); err != nil {
				return err
			}

			parents, err := lineParentsTx(ctx, tx, t.id, ids)
			if err != nil {
				return err
			}

			for _, parent := range parents {
				later(t.linesOf, parent, nil)
			}
		}

		work = next
	}

	return errors.New("documents nest too deep")
}

// saveRowTx works out one row of a document and writes what changed. A
// deleted row is left as it is; its parent is still worked out.
func (d *docSave) saveRowTx(ctx context.Context, tx *sql.Tx, t *docTable, id string, fields map[string]bool) error {
	row, err := d.w.SelectTaskByIDTx(tx, t.name, id)
	if err != nil || row == nil {
		return err
	}

	if deleted, _ := strconv.ParseInt(fmt.Sprint((*row)["deleted_at"]), 10, 64); deleted > 0 {
		return nil
	}

	set := map[string]any{}
	for _, f := range t.rules.FetchFrom {
		if !d.fetch || !fields[f.LinkField] {
			continue
		}

		v, ok, err := fetchValueTx(ctx, tx, t.id, id, f)
		if err != nil {
			return err
		}

		if ok {
			set[f.Field] = v
		}
	}

	if rules := d.w.documentRules; rules != nil {
		for _, r := range t.rules.Totals {
			values, err := d.lineValuesTx(ctx, tx, r.LinesTableID, id, r.SourceField)
			if err != nil {
				return err
			}

			total := rules.Total(r.Op, values)
			if total == "0" && blank((*row)[r.TargetField]) {
				continue
			}

			set[r.TargetField] = total
		}
	}

	if n := t.rules.AutoNumber; n != nil && n.Field != "" && d.added[t.id+"/"+id] && blank((*row)[n.Field]) {
		v, err := takeNumberTx(ctx, tx, t, *n)
		if err != nil {
			return err
		}

		set[n.Field] = v
	}

	current := maps.Clone(*row)
	maps.Copy(current, set)
	if rules := d.w.documentRules; rules != nil {
		if calculated := rules.Calculate(ctx, t.id, []map[string]any{current}); len(calculated) == 1 {
			for field, v := range calculated[0] {
				set[field] = v
			}
		}
	}

	changed := map[string]any{}
	for field, v := range set {
		if !sameValue((*row)[field], v) {
			changed[field] = v
		}
	}

	return updateRowTx(ctx, tx, t.name, id, changed)
}

func updateRowTx(ctx context.Context, tx *sql.Tx, table, id string, values map[string]any) error {
	if len(values) == 0 {
		return nil
	}

	fields := slices.Sorted(maps.Keys(values))
	set := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)+1)
	for _, f := range fields {
		column, err := quoteIdent(f)
		if err != nil {
			return err
		}

		set = append(set, column+" = ?")
		args = append(args, values[f])
	}

	_, err := tx.ExecContext(ctx, "UPDATE `"+table+"` SET "+strings.Join(set, ", ")+" WHERE id = ?", append(args, id)...)

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && slices.Contains(rejectedValueErrors, mysqlErr.Number) {
		return model.ErrValueRejected
	}

	return err
}

func blank(v any) bool {
	return v == nil || strings.TrimSpace(fmt.Sprint(v)) == ""
}

// sameValue compares a stored value with a worked-out one, numbers by
// their value, as a DECIMAL column gives back 12.50 for 12.5.
func sameValue(stored, v any) bool {
	if stored == nil || v == nil {
		return stored == nil && v == nil
	}

	a, b := fmt.Sprint(stored), fmt.Sprint(v)
	if a == b {
		return true
	}

	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)

	return errX == nil && errY == nil && x == y
}

// lineParentsTx gives each placed line's parent.
func lineParentsTx(ctx context.Context, tx querier, tableID string, ids []string) (map[string]string, error) {
	parents := map[string]string{}
	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := tx.QueryContext(ctx, `SELECT row_id, parent_id FROM workspace_line_positions
			WHERE table_id = ? AND row_id IN (`+sqlPlaceholders(len(chunk))+`)`, append([]any{tableID}, toInterfaceSlice(chunk)...)...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var id, parent string
			if err := rows.Scan(&id, &parent); err != nil {
				rows.Close()
				return nil, err
			}

			parents[id] = parent
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return parents, nil
}

// lineValuesTx reads a field of a parent's live lines. Their places and
// their values are read apart, as the lines table may not share the
// system tables' collation.
func (d *docSave) lineValuesTx(ctx context.Context, tx *sql.Tx, linesTableID, parentID, field string) ([]any, error) {
	t, err := d.table(ctx, tx, linesTableID)
	if err != nil || t == nil {
		return nil, err
	}

	column, err := quoteIdent(field)
	if err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT row_id FROM workspace_line_positions WHERE table_id = ? AND parent_id = ?`, linesTableID, parentID)
	if err != nil {
		return nil, err
	}

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}

		ids = append(ids, id)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	values := make([]any, 0, len(ids))
	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := tx.QueryContext(ctx, "SELECT "+column+" FROM `"+t.name+"` WHERE id IN ("+sqlPlaceholders(len(chunk))+
			") AND (deleted_at IS NULL OR deleted_at = 0)", toInterfaceSlice(chunk)...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var v sql.NullString
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return nil, err
			}

			if v.Valid {
				values = append(values, v.String)
			} else {
				values = append(values, nil)
			}
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return values, nil
}

// fetchValueTx reads the column of the record a row picks in the rule's
// link field; ok is false when it picks none.
func fetchValueTx(ctx context.Context, tx *sql.Tx, tableID, id string, f model.TableFetchRule) (any, bool, error) {
	var junction, junctionID, targetTable string
	err := tx.QueryRowContext(ctx, `SELECT l.name, l.id, t.name FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id
		JOIN workspace_tables t ON t.id = l.parent_table_id
		WHERE r.table_id = ? AND r.table_name = ? AND (r.deleted_at IS NULL OR r.deleted_at = 0)
		ORDER BY r.created_at DESC LIMIT 1`, tableID, f.LinkField).Scan(&junction, &junctionID, &targetTable)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	if err := checkIdents(junction, targetTable); err != nil {
		return nil, false, err
	}

	column, err := quoteIdent(f.Col)
	if err != nil {
		return nil, false, err
	}

	// Read apart, as two per-workspace tables may not share a collation.
	var picked string
	err = tx.QueryRowContext(ctx, "SELECT parent_table_item_id FROM `"+junction+"` WHERE table_item_id = ? AND parent_table_id = ? ORDER BY id LIMIT 1",
		id, junctionID).Scan(&picked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	var v sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT "+column+" FROM `"+targetTable+"` WHERE id = ?", picked).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	if !v.Valid {
		return nil, true, nil
	}

	return v.String, true, nil
}

// takeNumberTx takes the next free number from the table's counter, as an
// app submission does.
func takeNumberTx(ctx context.Context, tx *sql.Tx, t *docTable, n model.TableAutoNumber) (string, error) {
	if model.IsServerKeptColumn(n.Field) {
		return "", nil
	}

	padding := n.Padding
	if padding <= 0 {
		padding = 4
	}

	number := model.AppAutoNumber{Field: n.Field, Prefix: n.Prefix, Padding: padding}

	_, err := tx.ExecContext(ctx, `INSERT IGNORE INTO workspace_field_sequences (table_id, field_name) VALUES (?, ?)`, t.id, n.Field)
	if err != nil {
		return "", err
	}

	var last int64
	err = tx.QueryRowContext(ctx, `SELECT current_val FROM workspace_field_sequences WHERE table_id = ? AND field_name = ? FOR UPDATE`,
		t.id, n.Field).Scan(&last)
	if err != nil {
		return "", err
	}

	next, err := nextFreeAutoNumberTx(ctx, tx, model.AppRowWrite{TableName: t.name, AutoNumber: &number}, last)
	if err != nil {
		return "", err
	}

	_, err = tx.ExecContext(ctx, `UPDATE workspace_field_sequences SET current_val = ? WHERE table_id = ? AND field_name = ?`, next, t.id, n.Field)

	return number.Format(next), err
}

// checkRowGuardTx checks again, with the row locked, what the caller
// checked before: that the status a move was allowed from is still the
// row's, and that the field is still not locked.
func (w *workspaceRepository) checkRowGuardTx(ctx context.Context, tx *sql.Tx, tableID, taskID, field string, guard model.RowWriteGuard) error {
	if guard.StatusFrom != nil {
		var tableName string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&tableName); err != nil {
			return err
		}

		if err := checkIdents(tableName); err != nil {
			return err
		}

		var status sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT status FROM `"+tableName+"` WHERE id = ? FOR UPDATE", taskID).Scan(&status)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if status.String != *guard.StatusFrom {
			return model.ErrRowChanged
		}
	}

	if !guard.RespectLocks {
		return nil
	}

	var locked int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM workspace_row_locks WHERE table_id = ? AND row_id = ? AND field_name = ? LIMIT 1`,
		tableID, taskID, field).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return err
	}

	return model.ErrFieldLocked
}

func queryIDsTx(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}

		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// GetLineParents gives the parent of each placed line of a table.
func (w *workspaceRepository) GetLineParents(ctx context.Context, tableID string, rowIDs []string) (map[string]string, error) {
	return lineParentsTx(ctx, w.Db, tableID, rowIDs)
}
