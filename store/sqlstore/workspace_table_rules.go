// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
)

// GetTableRules reads the rules of the tables and of the tables marked as
// their lines.
func (w *workspaceRepository) GetTableRules(ctx context.Context, tableIDs []string) ([]model.WorkspaceTableRules, error) {
	if len(tableIDs) == 0 {
		return nil, nil
	}

	in := sqlPlaceholders(len(tableIDs))
	args := append(toInterfaceSlice(tableIDs), toInterfaceSlice(tableIDs)...)
	rows, err := w.Db.QueryContext(ctx, `SELECT table_id, workspace_id, lines_of_table_id, lines_link_field, COALESCE(rules, '{}'),
		converted_at, COALESCE(conversion, 'null'), updated_at
		FROM workspace_table_rules WHERE table_id IN (`+in+`) OR lines_of_table_id IN (`+in+`)`, args...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var all []model.WorkspaceTableRules
	for rows.Next() {
		var r model.WorkspaceTableRules
		var raw, conversion string
		if err := rows.Scan(&r.TableID, &r.WorkspaceID, &r.LinesOfTableID, &r.LinesLinkField, &raw, &r.ConvertedAt, &conversion, &r.UpdatedAt); err != nil {
			return nil, err
		}

		if err := json.Unmarshal([]byte(raw), &r.Rules); err != nil {
			return nil, err
		}

		if err := json.Unmarshal([]byte(conversion), &r.Conversion); err != nil {
			return nil, err
		}

		all = append(all, r)
	}

	return all, rows.Err()
}

func (w *workspaceRepository) SaveTableRules(ctx context.Context, r model.WorkspaceTableRules) error {
	return saveTableRulesTx(ctx, w.Db, r)
}

func (w *workspaceRepository) SaveTableRuleSet(ctx context.Context, r model.WorkspaceTableRules) error {
	raw, err := json.Marshal(r.Rules)
	if err != nil {
		return err
	}

	_, err = w.Db.ExecContext(ctx, `INSERT INTO workspace_table_rules (table_id, workspace_id, rules, updated_at) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE rules = VALUES(rules), updated_at = VALUES(updated_at)`,
		r.TableID, r.WorkspaceID, string(raw), time.Now().Unix())
	if err != nil || r.Rules.AutoNumber == nil || r.Rules.AutoNumber.Field == "" {
		return err
	}

	_, err = w.Db.ExecContext(ctx, `INSERT IGNORE INTO workspace_field_sequences (table_id, field_name) VALUES (?, ?)`, r.TableID, r.Rules.AutoNumber.Field)

	return err
}

func (w *workspaceRepository) UnmarkLines(ctx context.Context, r model.WorkspaceTableRules) error {
	tx, err := w.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer tx.Rollback()

	var raw string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(rules, '{}') FROM workspace_table_rules WHERE table_id = ? FOR UPDATE`, r.LinesOfTableID).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if err == nil {
		var parent model.TableRules
		if err := json.Unmarshal([]byte(raw), &parent); err != nil {
			return err
		}

		kept := slices.DeleteFunc(slices.Clone(parent.Totals), func(t model.TableTotalRule) bool { return t.LinesTableID == r.TableID })
		if len(kept) < len(parent.Totals) {
			parent.Totals = kept
			b, err := json.Marshal(parent)
			if err != nil {
				return err
			}

			if _, err := tx.ExecContext(ctx, `UPDATE workspace_table_rules SET rules = ?, updated_at = ? WHERE table_id = ?`,
				string(b), time.Now().Unix(), r.LinesOfTableID); err != nil {
				return err
			}
		}
	}

	r.LinesOfTableID, r.LinesLinkField = "", ""
	if err := saveTableRulesTx(ctx, tx, r); err != nil {
		return err
	}

	return tx.Commit()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// saveTableRulesTx writes a table's rules, with the counter of its
// numbering. A record of a conversion is only ever replaced by a later one.
func saveTableRulesTx(ctx context.Context, db execer, r model.WorkspaceTableRules) error {
	raw, err := json.Marshal(r.Rules)
	if err != nil {
		return err
	}

	var conversion any
	if r.Conversion != nil {
		b, err := json.Marshal(r.Conversion)
		if err != nil {
			return err
		}

		conversion = string(b)
	}

	_, err = db.ExecContext(ctx, `INSERT INTO workspace_table_rules
		(table_id, workspace_id, lines_of_table_id, lines_link_field, rules, converted_at, conversion, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE lines_of_table_id = VALUES(lines_of_table_id), lines_link_field = VALUES(lines_link_field),
			rules = VALUES(rules), updated_at = VALUES(updated_at),
			conversion = IF(VALUES(converted_at) > converted_at, VALUES(conversion), conversion),
			converted_at = GREATEST(converted_at, VALUES(converted_at))`,
		r.TableID, r.WorkspaceID, r.LinesOfTableID, r.LinesLinkField, string(raw), r.ConvertedAt, conversion, time.Now().Unix())
	if err != nil || r.Rules.AutoNumber == nil || r.Rules.AutoNumber.Field == "" {
		return err
	}

	_, err = db.ExecContext(ctx, `INSERT IGNORE INTO workspace_field_sequences (table_id, field_name) VALUES (?, ?)`, r.TableID, r.Rules.AutoNumber.Field)

	return err
}

// lineLinkChange is a change to a link field, as changeTaskLinksTx made it.
type lineLinkChange struct {
	tableID, taskID, taskTable, field string
	linkTableID, linkTable            string
	targetTableID, targetTable        string
	bothDirections                    bool
	reverseTableID, reverseTable      string
	added, removed                    []string
}

// keepLineParentsTx refuses a change that moves a line of a marked table to
// another parent, takes it from its parent or gives it two, and places a
// line that gets its first parent last among that parent's lines. Either
// end of the link may change it: the line's field, or the parent's field
// that links back to it. It gives the lines it placed.
func (w *workspaceRepository) keepLineParentsTx(ctx context.Context, tx *sql.Tx, c lineLinkChange) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_id, lines_of_table_id, lines_link_field FROM workspace_table_rules
		WHERE table_id IN (?, ?) AND lines_of_table_id <> ''`, c.tableID, c.targetTableID)
	if err != nil {
		return nil, err
	}

	type mark struct{ tableID, linesOf, field string }

	var marks []mark
	for rows.Next() {
		var m mark
		if err := rows.Scan(&m.tableID, &m.linesOf, &m.field); err != nil {
			rows.Close()
			return nil, err
		}

		marks = append(marks, m)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, m := range marks {
		if m.tableID == c.tableID && m.linesOf == c.targetTableID && m.field == c.field {
			return placeLinesTx(ctx, tx, m.tableID, c.linkTableID, c.linkTable, c.targetTable, []string{c.taskID})
		}

		if m.tableID != c.targetTableID || m.linesOf != c.tableID || !c.bothDirections {
			continue
		}

		var linesLinkID string
		err := tx.QueryRowContext(ctx, `SELECT linked_table_id FROM workspace_relationships
			WHERE table_id = ? AND table_name = ? AND (deleted_at IS NULL OR deleted_at = 0)
			ORDER BY created_at DESC LIMIT 1`, m.tableID, m.field).Scan(&linesLinkID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}

		if err != nil {
			return nil, err
		}

		if linesLinkID == c.reverseTableID {
			return placeLinesTx(ctx, tx, m.tableID, c.reverseTableID, c.reverseTable, c.taskTable, slices.Concat(c.added, c.removed))
		}
	}

	return nil, nil
}

func placeLinesTx(ctx context.Context, tx *sql.Tx, tableID, junctionID, junction, parentTable string, lines []string) ([]string, error) {
	if err := checkIdents(junction, parentTable); err != nil {
		return nil, err
	}

	var placed []string
	for _, line := range lines {
		parents, err := junctionParentsTx(ctx, tx, junction, junctionID, line)
		if err != nil {
			return nil, err
		}

		var recorded string
		err = tx.QueryRowContext(ctx, `SELECT parent_id FROM workspace_line_positions WHERE row_id = ?`, line).Scan(&recorded)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}

		switch {
		case recorded != "":
			if len(parents) != 1 || parents[0] != recorded {
				return nil, model.ErrLineParentFixed
			}
		case len(parents) > 1:
			return nil, model.ErrLineParentFixed
		case len(parents) == 1:
			if err := appendLineTx(ctx, tx, tableID, parentTable, parents[0], line); err != nil {
				return nil, err
			}

			placed = append(placed, line)
		}
	}

	return placed, nil
}

func junctionParentsTx(ctx context.Context, tx *sql.Tx, junction, junctionID, line string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT parent_table_item_id FROM `"+junction+"` WHERE table_item_id = ? AND parent_table_id = ?", line, junctionID)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var parents []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}

		parents = append(parents, id)
	}

	return parents, rows.Err()
}

// appendLineTx places a line after its parent's last. The parent is locked
// first, so two lines added to it at once take different places.
func appendLineTx(ctx context.Context, tx *sql.Tx, tableID, parentTable, parentID, line string) error {
	var locked string
	var created sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT id, created_at FROM `"+parentTable+"` WHERE id = ? FOR UPDATE", parentID).Scan(&locked, &created); err != nil {
		return err
	}

	var last int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) FROM workspace_line_positions WHERE table_id = ? AND parent_id = ?`,
		tableID, parentID).Scan(&last)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO workspace_line_positions (row_id, table_id, parent_id, position, parent_created_at) VALUES (?, ?, ?, ?, ?)`,
		line, tableID, parentID, last+1, created.Int64)

	return err
}

// sortLines puts each row's linked lines in their places; a line with no
// place goes last. The places are read apart from the lines, as the
// per-workspace tables may not share the system tables' collation.
func (w *workspaceRepository) sortLines(ctx context.Context, linked map[string][]model.LinkedItem) error {
	var ids []string
	for _, items := range linked {
		for _, item := range items {
			ids = append(ids, item.ID)
		}
	}

	if len(ids) == 0 {
		return nil
	}

	place := map[string]int{}
	for chunk := range slices.Chunk(ids, lineBatch) {
		rows, err := w.Db.QueryContext(ctx, `SELECT row_id, position FROM workspace_line_positions WHERE row_id IN (`+sqlPlaceholders(len(chunk))+`)`, toInterfaceSlice(chunk)...)
		if err != nil {
			return err
		}

		for rows.Next() {
			var id string
			var pos int
			if err := rows.Scan(&id, &pos); err != nil {
				rows.Close()
				return err
			}

			place[id] = pos
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	at := func(id string) int {
		if p, ok := place[id]; ok {
			return p
		}

		return math.MaxInt
	}

	for _, items := range linked {
		slices.SortStableFunc(items, func(x, y model.LinkedItem) int { return cmp.Compare(at(x.ID), at(y.ID)) })
	}

	return nil
}

// linesOrderSplit separates, in what LinesOrderSQL gives, the joins the order
// reads, the ORDER BY itself, and what the index-driven page needs.
const linesOrderSplit = "\x00"

// withOrderJoins puts the joins a lines order needs after the table of a
// roots query, whose FROM starts with "table AS main", and gives the plain
// ORDER BY. Any other sort passes through.
func withOrderJoins(roots, table, sortSQL string) (string, string) {
	parts := strings.Split(sortSQL, linesOrderSplit)
	if len(parts) < 2 {
		return roots, sortSQL
	}

	return strings.Replace(roots, table+" AS main", table+" AS main "+parts[0], 1), parts[1]
}

// linesFast is what a lines order carries for reading a page from the
// places' index: the lines table's id and the collation of the places' keys.
func linesFast(sortSQL string) (tableID, collation string, ok bool) {
	parts := strings.Split(sortSQL, linesOrderSplit)
	if len(parts) != 4 {
		return "", "", false
	}

	return parts[2], parts[3], true
}

// LinesOrderSQL is the sort of a grid of lines with no sort chosen: the lines
// of the newest parent first, each parent's lines in their places, and a line
// with no parent after them. It is "" when tableID is not marked as the lines
// of a table. The grid's queries put the joins it starts with after their
// table (withOrderJoins) and read the rest as an ORDER BY; reading each row's
// place and parent through joins took a fifth of the time of reading them in
// the ORDER BY at 100,000 lines. The parents come through a derived table
// that holds only the two columns used, as a filter may name a column of the
// lines table without its alias, which a second table with the same column
// names would make ambiguous. The tables may differ in collation, so each
// comparison is made in the collation of the side whose key must stay in use.
// Without a filter or a limit on the user's rows, linesPage reads the page
// from the places' own index instead, which is what keeps it fast.
func (w *workspaceRepository) LinesOrderSQL(ctx context.Context, tableID string) (string, error) {
	var parentName string
	err := w.Db.QueryRowContext(ctx, `SELECT p.name FROM workspace_table_rules r
		JOIN workspace_tables p ON p.id = r.lines_of_table_id
		WHERE r.table_id = ? AND r.lines_of_table_id <> ''`, tableID).Scan(&parentName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", err
	}

	parent, err := quoteIdent(parentName)
	if err != nil {
		return "", err
	}

	parentCollation, err := w.rowIDCollation(ctx, parentName)
	if err != nil {
		return "", err
	}

	var placeCollation string
	err = w.Db.QueryRowContext(ctx, `SELECT COLLATION_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'workspace_line_positions' AND COLUMN_NAME = 'row_id'`).Scan(&placeCollation)
	if err != nil {
		return "", err
	}

	if !identifierPattern.MatchString(placeCollation) {
		return "", fmt.Errorf("unexpected collation %q", placeCollation)
	}

	return "LEFT JOIN workspace_line_positions lp ON lp.row_id = main.id COLLATE " + placeCollation +
		" LEFT JOIN (SELECT id AS parent_row, created_at AS parent_created FROM " + parent + ") par ON par.parent_row = lp.parent_id COLLATE " + parentCollation +
		linesOrderSplit +
		"ORDER BY par.parent_created DESC, lp.parent_id, lp.position, main.created_at DESC, main.id DESC" +
		linesOrderSplit + tableID + linesOrderSplit + placeCollation, nil
}

// linesPage reads one page of root rows of a lines table in the order of
// LinesOrderSQL, the placed lines through the index on the places and then
// those with no place. It reports false when the places do not all have their
// parent's date yet (a backfill has not reached them), when the order must be
// worked out by the general query.
func (w *workspaceRepository) linesPage(ctx context.Context, tableName, tableID, placeCollation string, limit, offset int) ([]map[string]interface{}, bool, error) {
	var pending int
	err := w.Db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_line_positions WHERE table_id = ? AND parent_created_at IS NULL)`, tableID).Scan(&pending)
	if err != nil || pending == 1 {
		return nil, false, err
	}

	table, err := quoteIdent(tableName)
	if err != nil {
		return nil, false, err
	}

	collation, err := w.rowIDCollation(ctx, tableName)
	if err != nil {
		return nil, false, err
	}

	live := "(main.deleted_at IS NULL OR main.deleted_at = 0) AND " + model.TopLevelTaskSQL
	placed := ` FROM workspace_line_positions lp STRAIGHT_JOIN ` + table + ` main ON main.id = lp.row_id COLLATE ` + collation +
		` WHERE lp.table_id = ? AND ` + live

	read := func(q string, args ...any) ([]map[string]interface{}, error) {
		rows, err := w.Db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}

		defer rows.Close()

		return scanRowsToMaps(rows)
	}

	page, err := read("SELECT main.*"+placed+" ORDER BY lp.parent_created_at DESC, lp.parent_id, lp.position LIMIT ? OFFSET ?", tableID, limit, offset)
	if err != nil || len(page) >= limit {
		return page, err == nil, err
	}

	// The placed lines ran out inside this page, or before it.
	var before int
	if len(page) > 0 || offset == 0 {
		before = offset + len(page)
	} else if err := w.Db.QueryRowContext(ctx, "SELECT COUNT(*)"+placed, tableID).Scan(&before); err != nil {
		return nil, false, err
	}

	rest, err := read("SELECT main.* FROM "+table+" main WHERE "+live+
		" AND NOT EXISTS (SELECT 1 FROM workspace_line_positions lp WHERE lp.row_id = main.id COLLATE "+placeCollation+")"+
		" ORDER BY main.created_at DESC, main.id DESC LIMIT ? OFFSET ?", limit-len(page), max(0, offset-before))
	if err != nil {
		return nil, false, err
	}

	return append(page, rest...), true, nil
}

// BackfillLinePositionDates gives the places that have no date of their
// parent yet the parent's created_at, table by table (a place whose parent is
// gone gets 0). It does nothing once every place has one.
func (w *workspaceRepository) BackfillLinePositionDates(ctx context.Context) error {
	rows, err := w.Db.QueryContext(ctx, `SELECT DISTINCT lp.table_id, p.name FROM workspace_line_positions lp
		JOIN workspace_table_rules r ON r.table_id = lp.table_id
		JOIN workspace_tables p ON p.id = r.lines_of_table_id
		WHERE lp.parent_created_at IS NULL`)
	if err != nil {
		return err
	}

	type todo struct{ tableID, parent string }

	var all []todo
	for rows.Next() {
		var t todo
		if err := rows.Scan(&t.tableID, &t.parent); err != nil {
			rows.Close()
			return err
		}

		all = append(all, t)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, t := range all {
		parent, err := quoteIdent(t.parent)
		if err != nil {
			return err
		}

		collation, err := w.rowIDCollation(ctx, t.parent)
		if err != nil {
			return err
		}

		if _, err := w.Db.ExecContext(ctx, `UPDATE workspace_line_positions lp JOIN `+parent+` p ON p.id = lp.parent_id COLLATE `+collation+`
			SET lp.parent_created_at = COALESCE(p.created_at, 0) WHERE lp.table_id = ? AND lp.parent_created_at IS NULL`, t.tableID); err != nil {
			return err
		}
	}

	_, err = w.Db.ExecContext(ctx, `UPDATE workspace_line_positions SET parent_created_at = 0 WHERE parent_created_at IS NULL`)

	return err
}

// CountLines counts a table's live rows and those with no place under a
// parent. Both read keys only: the table's primary key and the places'.
func (w *workspaceRepository) CountLines(ctx context.Context, tableID string) (model.LinesNow, error) {
	var now model.LinesNow
	var name string
	if err := w.Db.QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, tableID).Scan(&name); err != nil {
		return now, err
	}

	table, err := quoteIdent(name)
	if err != nil {
		return now, err
	}

	var placeCollation string
	err = w.Db.QueryRowContext(ctx, `SELECT COLLATION_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'workspace_line_positions' AND COLUMN_NAME = 'row_id'`).Scan(&placeCollation)
	if err != nil {
		return now, err
	}

	if !identifierPattern.MatchString(placeCollation) {
		return now, fmt.Errorf("unexpected collation %q", placeCollation)
	}

	err = w.Db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(lp.row_id IS NULL), 0) FROM `+table+` AS main
		LEFT JOIN workspace_line_positions lp ON lp.row_id = main.id COLLATE `+placeCollation+`
		WHERE main.deleted_at IS NULL OR main.deleted_at = 0`).Scan(&now.Lines, &now.NoParent)

	return now, err
}

// GetLinesOf gives the live lines of the parent rows, by each table marked
// as lines of parentTableID.
func (w *workspaceRepository) GetLinesOf(ctx context.Context, parentTableID string, parentIDs []string) ([]model.RowsDelete, error) {
	if len(parentIDs) == 0 {
		return nil, nil
	}

	rows, err := w.Db.QueryContext(ctx, `SELECT r.table_id, t.name FROM workspace_table_rules r
		JOIN workspace_tables t ON t.id = r.table_id
		WHERE r.lines_of_table_id = ? ORDER BY r.table_id`, parentTableID)
	if err != nil {
		return nil, err
	}

	var tables []model.RowsDelete
	for rows.Next() {
		var t model.RowsDelete
		if err := rows.Scan(&t.TableID, &t.TableName); err != nil {
			rows.Close()
			return nil, err
		}

		tables = append(tables, t)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var found []model.RowsDelete
	for _, t := range tables {
		table, err := quoteIdent(t.TableName)
		if err != nil {
			return nil, err
		}

		placed, err := w.queryIDs(ctx, `SELECT row_id FROM workspace_line_positions
			WHERE table_id = ? AND parent_id IN (`+sqlPlaceholders(len(parentIDs))+`) ORDER BY parent_id, position`,
			append([]any{t.TableID}, toInterfaceSlice(parentIDs)...)...)
		if err != nil {
			return nil, err
		}

		if len(placed) == 0 {
			continue
		}

		live, err := w.queryIDs(ctx, `SELECT id FROM `+table+` WHERE id IN (`+sqlPlaceholders(len(placed))+`)
			AND (deleted_at IS NULL OR deleted_at = 0)`, toInterfaceSlice(placed)...)
		if err != nil {
			return nil, err
		}

		ids := slices.DeleteFunc(placed, func(id string) bool { return !slices.Contains(live, id) })

		if len(ids) > 0 {
			t.TaskIDs = ids
			found = append(found, t)
		}
	}

	return found, nil
}

func (w *workspaceRepository) queryIDs(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := w.Db.QueryContext(ctx, query, args...)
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

// ReadLinesSnapshot reads a lines table, its parents, their links and the
// lines' places, for a conversion to work out.
func (w *workspaceRepository) ReadLinesSnapshot(ctx context.Context, q model.LinesQuery) (*model.LinesSnapshot, error) {
	if err := checkIdents(slices.Concat([]string{q.TableName, q.ParentTableName, q.LinkTableName}, q.SourceFields, q.TargetFields)...); err != nil {
		return nil, err
	}

	s := &model.LinesSnapshot{
		Parents:   map[string]model.LineRow{},
		Linked:    map[string][]string{},
		Submitted: map[string][]string{},
		Positions: map[string]model.LinePosition{},
	}

	var err error
	if s.Lines, err = w.readLineRows(ctx, q.TableName, q.SourceFields); err != nil {
		return nil, err
	}

	parents, err := w.readLineRows(ctx, q.ParentTableName, q.TargetFields)
	if err != nil {
		return nil, err
	}

	for _, p := range parents {
		s.Parents[p.ID] = p
	}

	pairs := func(into map[string][]string, query string, args ...any) error {
		rows, err := w.Db.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}

		defer rows.Close()
		for rows.Next() {
			var line, parent string
			if err := rows.Scan(&line, &parent); err != nil {
				return err
			}

			if _, live := s.Parents[parent]; live && !slices.Contains(into[line], parent) {
				into[line] = append(into[line], parent)
			}
		}

		return rows.Err()
	}

	err = pairs(s.Linked, "SELECT table_item_id, parent_table_item_id FROM `"+q.LinkTableName+"` WHERE parent_table_id = ?", q.LinkTableID)
	if err != nil {
		return nil, err
	}

	err = pairs(s.Submitted, `SELECT sub.task_id, sub.parent_task_id FROM workspace_app_submissions sub
		JOIN workspace_app_sections sec ON sec.id = sub.section_id
		WHERE sec.table_id = ? AND sub.parent_task_id <> ''`, q.TableID)
	if err != nil {
		return nil, err
	}

	rows, err := w.Db.QueryContext(ctx, `SELECT row_id, parent_id, position FROM workspace_line_positions WHERE table_id = ?`, q.TableID)
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	for rows.Next() {
		p := model.LinePosition{TableID: q.TableID}
		if err := rows.Scan(&p.RowID, &p.ParentID, &p.Position); err != nil {
			return nil, err
		}

		s.Positions[p.RowID] = p
	}

	return s, rows.Err()
}

// readLineRows reads a table's live rows, oldest first, with the fields as
// text.
func (w *workspaceRepository) readLineRows(ctx context.Context, tableName string, fields []string) ([]model.LineRow, error) {
	columns := "id, COALESCE(name, ''), COALESCE(created_at, 0)"
	for _, f := range fields {
		columns += ", `" + f + "`"
	}

	rows, err := w.Db.QueryContext(ctx, "SELECT "+columns+" FROM `"+tableName+"` WHERE deleted_at IS NULL OR deleted_at = 0 ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var all []model.LineRow
	values := make([]sql.NullString, len(fields))
	for rows.Next() {
		r := model.LineRow{Values: make(map[string]string, len(fields))}
		dest := []any{&r.ID, &r.Name, &r.CreatedAt}
		for i := range values {
			dest = append(dest, &values[i])
		}

		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}

		for i, f := range fields {
			r.Values[f] = values[i].String
		}

		all = append(all, r)
	}

	return all, rows.Err()
}

const (
	lineBatch  = 1000
	totalBatch = 500
)

// ApplyLinesConversion writes a conversion in batches, each its own
// transaction, so a large table never holds one long lock. Every batch may
// be written again, so a conversion stopped half-way is finished by running
// it again. The rules come last: until they are saved, nothing treats the
// table as lines.
func (w *workspaceRepository) ApplyLinesConversion(ctx context.Context, c model.LinesConversionWrite) error {
	q := c.Query
	if err := checkIdents(q.TableName, q.ParentTableName, q.LinkTableName); err != nil {
		return err
	}

	reverse, err := w.reverseLinkTable(ctx, q.LinkTableID)
	if err != nil {
		return err
	}

	skipped := map[string]bool{}
	lines := slices.Sorted(maps.Keys(c.NewLinks))
	for batch := range slices.Chunk(lines, lineBatch) {
		err := w.inTx(ctx, func(tx *sql.Tx) error {
			parents := make([]string, 0, len(batch))
			for _, line := range batch {
				parents = append(parents, c.NewLinks[line])
			}

			closed, err := w.closedParentsTx(ctx, tx, q.ParentTableID, parents)
			if err != nil {
				return err
			}

			var open []string
			for _, line := range batch {
				if closed[c.NewLinks[line]] {
					skipped[line] = true
					continue
				}

				open = append(open, line)
			}

			if len(open) == 0 {
				return nil
			}

			if err := insertLinksTx(ctx, tx, q.LinkTableName, open, func(line string) []any {
				return []any{q.TableID, line, q.LinkTableID, c.NewLinks[line]}
			}); err != nil {
				return err
			}

			if reverse == nil {
				return nil
			}

			return insertLinksTx(ctx, tx, reverse.name, open, func(line string) []any {
				return []any{q.ParentTableID, c.NewLinks[line], reverse.id, line}
			})
		})
		if err != nil {
			return err
		}
	}

	positions := slices.DeleteFunc(slices.Clone(c.Positions), func(p model.LinePosition) bool { return skipped[p.RowID] })
	for batch := range slices.Chunk(positions, lineBatch) {
		args := make([]any, 0, len(batch)*4)
		for _, p := range batch {
			args = append(args, p.RowID, p.TableID, p.ParentID, p.Position)
		}

		_, err := w.Db.ExecContext(ctx, `INSERT IGNORE INTO workspace_line_positions (row_id, table_id, parent_id, position) VALUES `+
			strings.TrimSuffix(strings.Repeat("(?, ?, ?, ?), ", len(batch)), ", "), args...)
		if err != nil {
			return err
		}
	}

	parents := slices.Sorted(maps.Keys(c.Totals))
	for batch := range slices.Chunk(parents, totalBatch) {
		if err := w.writeTotals(ctx, q.ParentTableID, q.ParentTableName, batch, c.Totals); err != nil {
			return err
		}
	}

	err = w.inTx(ctx, func(tx *sql.Tx) error {
		for _, r := range c.Rules {
			if err := saveTableRulesTx(ctx, tx, r); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	// The places are dated through the rules just saved, which name their parent.
	return w.BackfillLinePositionDates(ctx)
}

type linkTableRef struct{ id, name string }

// reverseLinkTable is the junction of the field linking back, for a link
// both ways; nil otherwise.
func (w *workspaceRepository) reverseLinkTable(ctx context.Context, linkTableID string) (*linkTableRef, error) {
	var both bool
	var ref linkTableRef
	err := w.Db.QueryRowContext(ctx, `SELECT l.both_direction_link, COALESCE(r.id, ''), COALESCE(r.name, '')
		FROM workspace_tables l LEFT JOIN workspace_tables r ON r.id = l.second_table_id
		WHERE l.id = ?`, linkTableID).Scan(&both, &ref.id, &ref.name)
	if err != nil {
		return nil, err
	}

	if !both || ref.id == "" {
		return nil, nil
	}

	return &ref, checkIdents(ref.name)
}

func insertLinksTx(ctx context.Context, tx *sql.Tx, junction string, lines []string, row func(line string) []any) error {
	args := make([]any, 0, len(lines)*4)
	for _, line := range lines {
		args = append(args, row(line)...)
	}

	_, err := tx.ExecContext(ctx, "INSERT INTO `"+junction+"` (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES "+
		strings.TrimSuffix(strings.Repeat("(UUID(), ?, ?, ?, ?), ", len(lines)), ", ")+" ON DUPLICATE KEY UPDATE id = id", args...)

	return err
}

// writeTotals sets each parent's totals with one statement per field, but
// a closed document's.
func (w *workspaceRepository) writeTotals(ctx context.Context, parentTableID, parentTable string, parents []string, totals map[string]map[string]string) error {
	return w.inTx(ctx, func(tx *sql.Tx) error {
		closed, err := w.closedParentsTx(ctx, tx, parentTableID, parents)
		if err != nil {
			return err
		}

		parents = slices.DeleteFunc(slices.Clone(parents), func(id string) bool { return closed[id] })
		if err := w.staleTotalsTx(ctx, tx, parentTable); err != nil {
			return err
		}

		fields := map[string]bool{}
		for _, id := range parents {
			for f := range totals[id] {
				fields[f] = true
			}
		}

		for _, f := range slices.Sorted(maps.Keys(fields)) {
			column, err := quoteIdent(f)
			if err != nil {
				return err
			}

			var cases strings.Builder
			var args, ids []any
			for _, id := range parents {
				if v, ok := totals[id][f]; ok {
					cases.WriteString(" WHEN ? THEN ?")
					args = append(args, id, v)
					ids = append(ids, id)
				}
			}

			query := fmt.Sprintf("UPDATE `%s` SET %s = CASE id%s ELSE %s END WHERE id IN (%s)",
				parentTable, column, cases.String(), column, sqlPlaceholders(len(ids)))
			if _, err := tx.ExecContext(ctx, query, append(args, ids...)...); err != nil {
				return err
			}
		}

		return nil
	})
}

// closedParentsTx locks the documents of the parent rows and gives the rows
// that are, or belong to, a submitted or cancelled document: a conversion
// leaves them as they are, as it would refuse a save of their lines.
func (w *workspaceRepository) closedParentsTx(ctx context.Context, tx *sql.Tx, parentTableID string, ids []string) (map[string]bool, error) {
	d := w.newDocSave()
	d.skipClosed = true
	if err := d.lockTx(ctx, tx, rowRef{parentTableID, ids}); err != nil {
		return nil, err
	}

	return d.closed, nil
}

func (w *workspaceRepository) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := w.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit()
}

// EnsureAutoNumberIndex indexes a numbered column, unless an index already
// starts with it, so finding the next free number is a lookup and not a
// scan of the table. A text column is indexed by its first 64 characters.
func (w *workspaceRepository) EnsureAutoNumberIndex(ctx context.Context, tableName, field string) error {
	table, err := quoteIdent(tableName)
	if err != nil {
		return err
	}

	column, err := quoteIdent(field)
	if err != nil {
		return err
	}

	var dataType string
	err = w.Db.QueryRowContext(ctx, `SELECT DATA_TYPE FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, tableName, field).Scan(&dataType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return err
	}

	var indexed int
	err = w.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ? AND SEQ_IN_INDEX = 1`, tableName, field).Scan(&indexed)
	if err != nil || indexed > 0 {
		return err
	}

	part := column
	if strings.Contains(dataType, "text") || strings.Contains(dataType, "char") {
		part = column + "(64)"
	}

	h := fnv.New64a()
	h.Write([]byte(field))
	name := fmt.Sprintf("idx_autonum_%016x", h.Sum64())
	_, err = w.Db.ExecContext(ctx, fmt.Sprintf("CREATE INDEX %s ON %s (%s)", name, table, part))

	return err
}

// GetAppLinePairs lists, for one app or every app when appID is empty, each
// table a repeating section adds rows to with the table of a form section
// of the same app and workspace.
func (w *workspaceRepository) GetAppLinePairs(ctx context.Context, appID string) ([]model.AppLinePair, error) {
	query := `SELECT DISTINCT r.app_id, COALESCE(NULLIF(r.workspace_id, ''), a.workspace_id), r.table_id, f.table_id,
			EXISTS (SELECT 1 FROM workspace_app_sections x WHERE x.table_id = r.table_id AND x.section_type = 'form')
		FROM workspace_app_sections r
		JOIN workspace_apps a ON a.id = r.app_id
		JOIN workspace_app_sections f ON f.app_id = r.app_id AND f.section_type = 'form' AND f.table_id <> r.table_id
			AND COALESCE(NULLIF(f.workspace_id, ''), a.workspace_id) = COALESCE(NULLIF(r.workspace_id, ''), a.workspace_id)
		WHERE r.section_type = 'repeating'`

	var args []any
	if appID != "" {
		query += " AND r.app_id = ?"
		args = append(args, appID)
	}

	rows, err := w.Db.QueryContext(ctx, query+" ORDER BY r.table_id, f.table_id, r.app_id", args...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var pairs []model.AppLinePair
	for rows.Next() {
		var p model.AppLinePair
		if err := rows.Scan(&p.AppID, &p.WorkspaceID, &p.TableID, &p.ParentTableID, &p.FilledAsForm); err != nil {
			return nil, err
		}

		pairs = append(pairs, p)
	}

	return pairs, rows.Err()
}

// GetLinesMarks gives each table marked as lines its parent table.
func (w *workspaceRepository) GetLinesMarks(ctx context.Context) (map[string]string, error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT table_id, lines_of_table_id FROM workspace_table_rules WHERE lines_of_table_id <> ''`)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	marks := map[string]string{}
	for rows.Next() {
		var table, parent string
		if err := rows.Scan(&table, &parent); err != nil {
			return nil, err
		}

		marks[table] = parent
	}

	return marks, rows.Err()
}

// GetSectionRulesPage reads the rules app sections kept themselves, before
// their tables kept them, from the columns that held them.
func (w *workspaceRepository) GetSectionRulesPage(ctx context.Context, after string, limit int) ([]model.AppSectionRules, error) {
	var n int
	err := w.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE()
		AND TABLE_NAME = 'workspace_app_sections' AND COLUMN_NAME IN ('name_fill_section_id', 'aggregation_rules', 'auto_number_enabled')`).Scan(&n)
	if err != nil || n < 3 {
		return nil, err
	}

	rows, err := w.Db.QueryContext(ctx, `SELECT s.id, s.name, s.section_type, a.name, COALESCE(NULLIF(s.workspace_id, ''), a.workspace_id), s.table_id,
			COALESCE(s.name_fill_section_id, ''), COALESCE(nf.table_id, ''), COALESCE(s.name_fill_field, ''), COALESCE(s.aggregation_rules, ''),
			COALESCE(s.auto_number_enabled, 0), COALESCE(s.auto_number_field, ''), COALESCE(s.auto_number_prefix, ''), COALESCE(s.auto_number_padding, 4)
		FROM workspace_app_sections s
		JOIN workspace_apps a ON a.id = s.app_id
		LEFT JOIN workspace_app_sections nf ON nf.id = s.name_fill_section_id
		WHERE s.id > ? ORDER BY s.id LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}

	var page []model.AppSectionRules
	totals := map[string][]model.AggregationRule{}
	for rows.Next() {
		var r model.AppSectionRules
		var raw, numberField, prefix string
		var numbered bool
		var padding int
		if err := rows.Scan(&r.SectionID, &r.SectionName, &r.SectionType, &r.AppName, &r.WorkspaceID, &r.TableID,
			&r.NameFillSectionID, &r.NameFillTableID, &r.NameFillField, &raw, &numbered, &numberField, &prefix, &padding); err != nil {
			rows.Close()
			return nil, err
		}

		if numbered && numberField != "" {
			r.AutoNumber = &model.TableAutoNumber{Field: numberField, Prefix: prefix, Padding: cmp.Or(padding, 4)}
		}

		var rules []model.AggregationRule
		if raw != "" && json.Unmarshal([]byte(raw), &rules) == nil && len(rules) > 0 {
			totals[r.SectionID] = rules
		}

		page = append(page, r)
	}

	rows.Close()
	if err := rows.Err(); err != nil || len(page) == 0 {
		return page, err
	}

	if err := w.sectionTotalsSources(ctx, page, totals); err != nil {
		return nil, err
	}

	return page, w.sectionFetches(ctx, page)
}

// sectionTotalsSources gives each section's totals the table and kind of the
// section they add up.
func (w *workspaceRepository) sectionTotalsSources(ctx context.Context, page []model.AppSectionRules, totals map[string][]model.AggregationRule) error {
	var sources []string
	for _, rules := range totals {
		for _, r := range rules {
			sources = append(sources, r.SourceSectionID)
		}
	}

	type source struct{ tableID, kind string }

	found := map[string]source{}
	sources = slices.Compact(slices.Sorted(slices.Values(sources)))
	for chunk := range slices.Chunk(sources, lineBatch) {
		rows, err := w.Db.QueryContext(ctx, `SELECT id, table_id, section_type FROM workspace_app_sections WHERE id IN (`+sqlPlaceholders(len(chunk))+`)`,
			toInterfaceSlice(chunk)...)
		if err != nil {
			return err
		}

		for rows.Next() {
			var id string
			var s source
			if err := rows.Scan(&id, &s.tableID, &s.kind); err != nil {
				rows.Close()
				return err
			}

			found[id] = s
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	for i := range page {
		for _, r := range totals[page[i].SectionID] {
			s := found[r.SourceSectionID]
			page[i].Totals = append(page[i].Totals, model.AppSectionTotal{
				TargetField: r.TargetField, SourceTableID: s.tableID, SourceType: s.kind, SourceField: r.SourceField, Op: r.Op,
			})
		}
	}

	return nil
}

// sectionFetches reads the fields of the sections that each fetch a value
// from the record a link picks.
func (w *workspaceRepository) sectionFetches(ctx context.Context, page []model.AppSectionRules) error {
	var n int
	err := w.Db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE()
		AND TABLE_NAME = 'workspace_app_section_fields' AND COLUMN_NAME IN ('fetch_from_field', 'fetch_from_col')`).Scan(&n)
	if err != nil || n < 2 {
		return err
	}

	at := map[string]int{}
	ids := make([]string, 0, len(page))
	for i, r := range page {
		at[r.SectionID] = i
		ids = append(ids, r.SectionID)
	}

	rows, err := w.Db.QueryContext(ctx, `SELECT section_id, header_name, fetch_from_field, fetch_from_col FROM workspace_app_section_fields
		WHERE section_id IN (`+sqlPlaceholders(len(ids))+`) AND fetch_from_field <> '' AND fetch_from_col <> ''
		ORDER BY section_id, sort_order, header_name`, toInterfaceSlice(ids)...)
	if err != nil {
		return err
	}

	defer rows.Close()

	for rows.Next() {
		var section string
		var f model.TableFetchRule
		if err := rows.Scan(&section, &f.Field, &f.LinkField, &f.Col); err != nil {
			return err
		}

		page[at[section]].FetchFrom = append(page[at[section]].FetchFrom, f)
	}

	return rows.Err()
}
