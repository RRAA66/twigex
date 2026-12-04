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

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// saveTableRulesTx writes a table's rules. A record of a conversion is only
// ever replaced by a later one.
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
// that links back to it.
func (w *workspaceRepository) keepLineParentsTx(ctx context.Context, tx *sql.Tx, c lineLinkChange) error {
	rows, err := tx.QueryContext(ctx, `SELECT table_id, lines_of_table_id, lines_link_field FROM workspace_table_rules
		WHERE table_id IN (?, ?) AND lines_of_table_id <> ''`, c.tableID, c.targetTableID)
	if err != nil {
		return err
	}

	type mark struct{ tableID, linesOf, field string }

	var marks []mark
	for rows.Next() {
		var m mark
		if err := rows.Scan(&m.tableID, &m.linesOf, &m.field); err != nil {
			rows.Close()
			return err
		}

		marks = append(marks, m)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return err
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
			return err
		}

		if linesLinkID == c.reverseTableID {
			return placeLinesTx(ctx, tx, m.tableID, c.reverseTableID, c.reverseTable, c.taskTable, slices.Concat(c.added, c.removed))
		}
	}

	return nil
}

func placeLinesTx(ctx context.Context, tx *sql.Tx, tableID, junctionID, junction, parentTable string, lines []string) error {
	if err := checkIdents(junction, parentTable); err != nil {
		return err
	}

	for _, line := range lines {
		parents, err := junctionParentsTx(ctx, tx, junction, junctionID, line)
		if err != nil {
			return err
		}

		var recorded string
		err = tx.QueryRowContext(ctx, `SELECT parent_id FROM workspace_line_positions WHERE row_id = ?`, line).Scan(&recorded)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		switch {
		case recorded != "":
			if len(parents) != 1 || parents[0] != recorded {
				return model.ErrLineParentFixed
			}
		case len(parents) > 1:
			return model.ErrLineParentFixed
		case len(parents) == 1:
			if err := appendLineTx(ctx, tx, tableID, parentTable, parents[0], line); err != nil {
				return err
			}
		}
	}

	return nil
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

const lineBatch = 1000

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
		if err != nil || len(placed) == 0 {
			return nil, err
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
