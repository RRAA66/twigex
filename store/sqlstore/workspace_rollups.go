// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/twigex/twigex/model"
)

const rollupBatch = 1000

// rollupJoinLength is the most characters a JOIN rollup shows.
const rollupJoinLength = 1000

// rollupLink is the junction of a link field and the table its rows are read
// from.
type rollupLink struct {
	junction, junctionID, parentID string
}

func (w *workspaceRepository) rollupLinkOf(ctx context.Context, ownerTableID, field string) (rollupLink, error) {
	var l rollupLink
	err := w.reader(ctx).QueryRowContext(ctx, `SELECT l.name, l.id, COALESCE(l.parent_table_id, '') FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id
		WHERE r.table_id = ? AND r.table_name = ? AND r.deleted_at = 0 AND l.single_select = 0
		ORDER BY r.created_at DESC LIMIT 1`, ownerTableID, field).Scan(&l.junction, &l.junctionID, &l.parentID)

	return l, err
}

// GetRollupValues gives each rollup's value for the rows that have one, in the
// order asked: the linked rows' SUM, AVERAGE, MIN, MAX, COUNT, COUNTA,
// COUNT_DISTINCT or JOIN, or the field of the row picked. Rollups over the same link are read together.
func (w *workspaceRepository) GetRollupValues(ctx context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	out := make([]model.RollupValues, len(q.Rollups))
	for i := range out {
		out[i].Values = map[string]string{}
	}

	var order []string
	groups := map[string][]int{}
	for i, r := range q.Rollups {
		key := fmt.Sprint(r.TableID, "|", r.LinkField, "|", r.Op == "LOOKUP")
		if groups[key] == nil {
			order = append(order, key)
		}

		groups[key] = append(groups[key], i)
	}

	for _, key := range order {
		if err := w.readRollupsTx(ctx, q, groups[key], out); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// rollupRead is how the rows a rollup reads are joined to the rows it is
// worked out for: through the junction j, by its key, to the source table s
// by its linked column.
type rollupRead struct {
	key, linked, table, junction, junctionID, collation string
	// linkedCollation is the collation of the junction's linked column.
	linkedCollation string
}

// rollupReadOf is how tableID's rollup r reads its rows; false when the link
// it reads is gone.
func (w *workspaceRepository) rollupReadOf(ctx context.Context, tableID string, r model.RollupSpec) (rollupRead, bool, error) {
	read := rollupRead{key: "parent_table_item_id", linked: "table_item_id"}
	owner, want := r.TableID, tableID
	if r.Op == "LOOKUP" {
		read.key, read.linked = "table_item_id", "parent_table_item_id"
		owner, want = tableID, r.TableID
	}

	link, err := w.rollupLinkOf(ctx, owner, r.LinkField)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && link.parentID != want) {
		return read, false, nil
	}

	if err != nil {
		return read, false, err
	}

	var source string
	err = w.reader(ctx).QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, r.TableID).Scan(&source)
	if err != nil {
		return read, false, err
	}

	if read.table, err = quoteIdent(source); err != nil {
		return read, false, err
	}

	if read.junction, err = quoteIdent(link.junction); err != nil {
		return read, false, err
	}

	if read.collation, err = w.rowIDCollation(ctx, source); err != nil {
		return read, false, err
	}

	err = w.reader(ctx).QueryRowContext(ctx, `SELECT COLLATION_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, link.junction, read.linked).Scan(&read.linkedCollation)
	if err != nil {
		return read, false, err
	}

	if !identifierPattern.MatchString(read.linkedCollation) {
		return read, false, fmt.Errorf("unexpected collation %q", read.linkedCollation)
	}

	read.junctionID = link.junctionID

	return read, true, nil
}

// fewScopedRows is the most rows a scope may match for a rollup to be read
// from them: it then reads only the links of the rows the viewer sees, where
// the database would otherwise read every link of the rows asked for first.
var fewScopedRows = 50000

// join is the FROM and WHERE of a query over the rows a rollup reads,
// joined as s to the junction j, for rowIDs, with their arguments. Under a
// scope of the read table in q that matches few rows, the query starts from
// those rows; otherwise the scope is checked per joined row, so a rule costs
// what the linked rows do, not the source table.
func (r rollupRead) join(q model.RollupQuery, tableID string, rowIDs []string, few bool) (string, []any) {
	ids := sqlPlaceholders(len(rowIDs))
	args := append([]any{r.junctionID}, toInterfaceSlice(rowIDs)...)
	where := " WHERE j.parent_table_id = ? AND j." + r.key + " IN (" + ids + ") AND (s.deleted_at IS NULL OR s.deleted_at = 0)"

	f := q.Scope[tableID]
	switch {
	case f.SQL == "":
		return " FROM " + r.junction + " j JOIN " + r.table + " s ON s.id = j." + r.linked + " COLLATE " + r.collation + where, args
	case few:
		return " FROM (SELECT main.id FROM " + r.table + " main WHERE " + f.SQL + ") v STRAIGHT_JOIN " + r.table + " s ON s.id = v.id" +
			" STRAIGHT_JOIN " + r.junction + " j ON j." + r.linked + " = s.id COLLATE " + r.linkedCollation + where, append(slices.Clone(f.Args), args...)
	}

	return " FROM " + r.junction + " j JOIN " + r.table + " s ON s.id = j." + r.linked + " COLLATE " + r.collation + where +
		" AND EXISTS (SELECT 1 FROM " + r.table + " main WHERE main.id = s.id AND (" + f.SQL + "))", append(args, f.Args...)
}

// fewRowsScoped is whether the scope of tableID in q matches at most
// fewScopedRows rows.
func (w *workspaceRepository) fewRowsScoped(ctx context.Context, q model.RollupQuery, r rollupRead, tableID string) (bool, error) {
	f := q.Scope[tableID]
	if f.SQL == "" {
		return false, nil
	}

	var n int
	err := w.reader(ctx).QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM (SELECT 1 FROM %s main WHERE %s LIMIT %d) x", r.table, f.SQL, fewScopedRows+1), f.Args...).Scan(&n)

	return n <= fewScopedRows, err
}

// GetRollupRows gives, for each row asked that has any, the ids of the rows
// the first rollup of q reads, under q's scope of their table, in id order.
func (w *workspaceRepository) GetRollupRows(ctx context.Context, q model.RollupQuery) (map[string][]string, error) {
	out := map[string][]string{}
	if len(q.Rollups) == 0 {
		return out, nil
	}

	first := q.Rollups[0]
	read, ok, err := w.rollupReadOf(ctx, q.TableID, first)
	if err != nil || !ok {
		return out, err
	}

	few, err := w.fewRowsScoped(ctx, q, read, first.TableID)
	if err != nil {
		return nil, err
	}

	for chunk := range slices.Chunk(q.RowIDs, rollupBatch) {
		from, args := read.join(q, first.TableID, chunk, few)
		rows, err := w.reader(ctx).QueryContext(ctx, "SELECT j."+read.key+", s.id"+from+" ORDER BY s.id", args...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var owner, id string
			if err := rows.Scan(&owner, &id); err != nil {
				rows.Close()
				return nil, err
			}

			out[owner] = append(out[owner], id)
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return out, nil
}

func (w *workspaceRepository) readRollupsTx(ctx context.Context, q model.RollupQuery, which []int, out []model.RollupValues) error {
	first := q.Rollups[which[0]]
	read, ok, err := w.rollupReadOf(ctx, q.TableID, first)
	if err != nil || !ok {
		return err
	}

	aggregates := make([]string, len(which))
	for n, i := range which {
		aggregates[n], out[i].Numeric, err = w.rollupAggregate(ctx, q.Rollups[i])
		if err != nil {
			return err
		}
	}

	few, err := w.fewRowsScoped(ctx, q, read, first.TableID)
	if err != nil {
		return err
	}

	for chunk := range slices.Chunk(q.RowIDs, rollupBatch) {
		from, args := read.join(q, first.TableID, chunk, few)
		rows, err := w.reader(ctx).QueryContext(ctx, "SELECT j."+read.key+", "+strings.Join(aggregates, ", ")+from+" GROUP BY j."+read.key, args...)
		if err != nil {
			return err
		}

		for rows.Next() {
			var id string
			values := make([]sql.NullString, len(which))
			dest := []any{&id}
			for n := range values {
				dest = append(dest, &values[n])
			}

			if err := rows.Scan(dest...); err != nil {
				rows.Close()
				return err
			}

			for n, i := range which {
				if values[n].Valid {
					out[i].Values[id] = values[n].String
				}
			}
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	return nil
}

var junctionIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,36}$`)

// GetRollupSQL gives a rollup of tableID as SQL that works it out for each
// row of tableID aliased as main, the way GetRollupValues and the grid show
// it. A sourceScope, SQL with no arguments written against the read table
// as main, counts only the rows it matches. It is empty when the link the
// rollup reads is gone.
func (w *workspaceRepository) GetRollupSQL(ctx context.Context, tableID string, spec model.RollupSpec, sourceScope string) (model.RollupSQL, error) {
	lookup := spec.Op == "LOOKUP"

	owner, key, linked := spec.TableID, "parent_table_item_id", "table_item_id"
	want := tableID
	if lookup {
		owner, key, linked = tableID, "table_item_id", "parent_table_item_id"
		want = spec.TableID
	}

	link, err := w.rollupLinkOf(ctx, owner, spec.LinkField)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && link.parentID != want) {
		return model.RollupSQL{}, nil
	}

	if err != nil {
		return model.RollupSQL{}, err
	}

	// The id is written into the SQL, as a sort takes no arguments.
	if !junctionIDPattern.MatchString(link.junctionID) {
		return model.RollupSQL{}, fmt.Errorf("unexpected link table id %q", link.junctionID)
	}

	var source string
	err = w.reader(ctx).QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, spec.TableID).Scan(&source)
	if err != nil {
		return model.RollupSQL{}, err
	}

	table, err := quoteIdent(source)
	if err != nil {
		return model.RollupSQL{}, err
	}

	junction, err := quoteIdent(link.junction)
	if err != nil {
		return model.RollupSQL{}, err
	}

	sourceCollation, err := w.rowIDCollation(ctx, source)
	if err != nil {
		return model.RollupSQL{}, err
	}

	var keyCollation string
	err = w.reader(ctx).QueryRowContext(ctx, `SELECT COLLATION_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, link.junction, key).Scan(&keyCollation)
	if err != nil {
		return model.RollupSQL{}, err
	}

	if !identifierPattern.MatchString(keyCollation) {
		return model.RollupSQL{}, fmt.Errorf("unexpected collation %q", keyCollation)
	}

	aggregate, numeric, err := w.rollupAggregate(ctx, spec)
	if err != nil {
		return model.RollupSQL{}, err
	}

	expr := "(SELECT " + aggregate + " FROM " + junction + " j JOIN " + table + " s ON s.id = j." + linked + " COLLATE " + sourceCollation +
		" WHERE j.parent_table_id = '" + link.junctionID + "' AND j." + key + " = main.id COLLATE " + keyCollation +
		" AND (s.deleted_at IS NULL OR s.deleted_at = 0)" + scopedTo(table, sourceScope) + ")"

	switch {
	case numeric && spec.Op != "AVERAGE" && spec.Op != "MIN" && spec.Op != "MAX":
		expr = "ROUND(COALESCE(" + expr + ", 0), 2)"
	case numeric:
		expr = "ROUND(" + expr + ", 2)"
	}

	if numeric {
		return model.RollupSQL{Expr: expr, Number: expr}, nil
	}

	var fieldType string
	err = w.reader(ctx).QueryRowContext(ctx, `SELECT field_type FROM workspace_fields WHERE table_id = ? AND field_name = ? AND deleted_at = 0 LIMIT 1`,
		spec.TableID, spec.SourceField).Scan(&fieldType)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return model.RollupSQL{}, err
	}

	if lookup && slices.Contains([]string{"number", "decimal", "calculations"}, fieldType) {
		// Several linked rows show their values joined, which is no one number.
		return model.RollupSQL{Expr: expr, Number: "CASE WHEN " + expr + " REGEXP " + storedNumberPattern + " THEN CAST(" + expr + " AS DECIMAL(30,6)) END"}, nil
	}

	return model.RollupSQL{Expr: expr}, nil
}

// scopedTo limits the rows joined as s to those scope matches. The scope is
// written against main, so it reads the row under that name.
func scopedTo(table, scope string) string {
	if scope == "" {
		return ""
	}

	return " AND EXISTS (SELECT 1 FROM " + table + " AS main WHERE main.id = s.id AND (" + scope + "))"
}

// rollupAggregate is the SQL of one rollup over the rows joined as s, and
// whether it gives a number.
func (w *workspaceRepository) rollupAggregate(ctx context.Context, r model.RollupSpec) (string, bool, error) {
	if r.Op == "COUNT" {
		return "COUNT(*)", true, nil
	}

	column, err := quoteIdent(r.SourceField)
	if err != nil {
		return "", false, err
	}

	var fieldType string
	err = w.reader(ctx).QueryRowContext(ctx, `SELECT field_type FROM workspace_fields WHERE table_id = ? AND field_name = ? AND deleted_at = 0 LIMIT 1`,
		r.TableID, r.SourceField).Scan(&fieldType)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}

	if errors.Is(err, sql.ErrNoRows) {
		var removed int
		err = w.reader(ctx).QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_fields WHERE table_id = ? AND field_name = ? AND deleted_at <> 0`,
			r.TableID, r.SourceField).Scan(&removed)
		if err != nil {
			return "", false, err
		}

		if removed > 0 {
			return "NULL", false, nil
		}
	}

	value := "s." + column
	filled := "NULLIF(CAST(s." + column + " AS CHAR), '')"
	joined := "LEFT(GROUP_CONCAT(" + filled + " ORDER BY " + filled + ", s.id SEPARATOR ', '), " + strconv.Itoa(rollupJoinLength) + ")"
	switch r.Op {
	case "COUNTA":
		return "COUNT(" + filled + ")", true, nil
	case "COUNT_DISTINCT":
		return "COUNT(DISTINCT " + filled + ")", true, nil
	case "JOIN":
		return joined, false, nil
	case "LOOKUP":
		// A row linked to several shows each of their values, as a JOIN does.
		return "CASE WHEN COUNT(*) > 1 THEN " + joined + " ELSE CAST(MIN(" + value + ") AS CHAR) END", false, nil
	}

	numeric := r.Op != "LOOKUP" && slices.Contains([]string{"number", "decimal", "calculations"}, fieldType)
	if numeric && fieldType == "calculations" {
		value = "CAST(NULLIF(CAST(s." + column + " AS CHAR), '') AS DECIMAL(30,6))"
	}

	aggregate := map[string]string{"SUM": "SUM", "AVERAGE": "AVG", "MIN": "MIN", "MAX": "MAX", "LOOKUP": "MIN"}[r.Op] + "(" + value + ")"
	if !numeric {
		aggregate = "CAST(" + aggregate + " AS CHAR)"
	}

	return aggregate, numeric, nil
}

// rollupHolder is a rollup or lookup and the table that has it.
type rollupHolder struct {
	tableID string
	spec    model.RollupSpec
}

// rollupHolders lists the rollups and lookups that read sourceTableID.
func (w *workspaceRepository) rollupHolders(ctx context.Context, sourceTableID string) ([]rollupHolder, error) {
	found, err := w.reader(ctx).QueryContext(ctx, `SELECT table_id, formula FROM workspace_fields
		WHERE field_type = 'calculations' AND deleted_at = 0 AND formula LIKE '%"rollup"%' AND formula LIKE ?`, "%"+sourceTableID+"%")
	if err != nil {
		return nil, err
	}

	defer found.Close()

	var holders []rollupHolder
	for found.Next() {
		var tableID, text string
		if err := found.Scan(&tableID, &text); err != nil {
			return nil, err
		}

		var f model.FormulaSpec
		if json.Unmarshal([]byte(text), &f) != nil {
			continue
		}

		if spec, ok := f.Rollup(); ok && spec.TableID == sourceTableID {
			holders = append(holders, rollupHolder{tableID, spec})
		}
	}

	return holders, found.Err()
}

// GetRollupTables lists the tables whose rollups or lookups read
// sourceTableID.
func (w *workspaceRepository) GetRollupTables(ctx context.Context, sourceTableID string) ([]string, error) {
	holders, err := w.rollupHolders(ctx, sourceTableID)
	if err != nil {
		return nil, err
	}

	var tables []string
	for _, h := range holders {
		if !slices.Contains(tables, h.tableID) {
			tables = append(tables, h.tableID)
		}
	}

	return tables, nil
}

// GetRollupParents gives, by table, the rows whose rollups or lookups read the
// given rows of sourceTableID, as the links stand now.
func (w *workspaceRepository) GetRollupParents(ctx context.Context, sourceTableID string, rowIDs []string) (map[string][]string, error) {
	return w.rollupParents(ctx, sourceTableID, rowIDs, nil)
}

// GetRollupParentsReading is GetRollupParents for the rollups and lookups
// that read one of fields; a count reads no field.
func (w *workspaceRepository) GetRollupParentsReading(ctx context.Context, sourceTableID string, rowIDs, fields []string) (map[string][]string, error) {
	if len(fields) == 0 {
		return map[string][]string{}, nil
	}

	return w.rollupParents(ctx, sourceTableID, rowIDs, fields)
}

func (w *workspaceRepository) rollupParents(ctx context.Context, sourceTableID string, rowIDs, fields []string) (map[string][]string, error) {
	parents := map[string][]string{}
	if len(rowIDs) == 0 {
		return parents, nil
	}

	holders, err := w.rollupHolders(ctx, sourceTableID)
	if err != nil {
		return nil, err
	}

	seen := map[string]map[string]bool{}
	for _, h := range holders {
		if fields != nil && (h.spec.Op == "COUNT" || !slices.Contains(fields, h.spec.SourceField)) {
			continue
		}

		ids, err := w.holderRows(ctx, sourceTableID, h, rowIDs)
		if err != nil {
			return nil, err
		}

		if seen[h.tableID] == nil {
			seen[h.tableID] = map[string]bool{}
		}

		for _, id := range ids {
			if !seen[h.tableID][id] {
				seen[h.tableID][id] = true
				parents[h.tableID] = append(parents[h.tableID], id)
			}
		}
	}

	return parents, nil
}

// holderRows gives the rows of h's table whose rollup or lookup reads one of
// rowIDs of sourceTableID; none when its link is gone.
func (w *workspaceRepository) holderRows(ctx context.Context, sourceTableID string, h rollupHolder, rowIDs []string) ([]string, error) {
	// A rollup reads rows that link to the owner; a lookup reads the row
	// the owner links to.
	owner, key, linked := sourceTableID, "parent_table_item_id", "table_item_id"
	if h.spec.Op == "LOOKUP" {
		owner, key, linked = h.tableID, "table_item_id", "parent_table_item_id"
	}

	link, err := w.rollupLinkOf(ctx, owner, h.spec.LinkField)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	junction, err := quoteIdent(link.junction)
	if err != nil {
		return nil, err
	}

	return queryIDsTx(ctx, w.reader(ctx), "SELECT DISTINCT "+key+" FROM "+junction+" WHERE parent_table_id = ? AND "+linked+" IN ("+sqlPlaceholders(len(rowIDs))+")",
		append([]any{link.junctionID}, toInterfaceSlice(rowIDs)...)...)
}

// GetRollupSources lists the tables a rollup on the table can be built from.
func (w *workspaceRepository) GetRollupSources(ctx context.Context, tableID string) ([]model.RollupSource, error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT r.table_id, COALESCE(NULLIF(t.display_name, ''), t.name), r.table_name, 0, CASE WHEN l.both_direction_link = 1 AND l.second_table_id NOT IN ('', 'not-set') THEN LEAST(l.id, l.second_table_id) ELSE l.id END
		FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id AND l.single_select = 0 AND l.parent_table_id = ?
		JOIN workspace_tables t ON t.id = r.table_id AND t.deleted_at = 0
		WHERE r.deleted_at = 0
		UNION ALL
		SELECT l.parent_table_id, COALESCE(NULLIF(t.display_name, ''), t.name), r.table_name, 1, CASE WHEN l.both_direction_link = 1 AND l.second_table_id NOT IN ('', 'not-set') THEN LEAST(l.id, l.second_table_id) ELSE l.id END
		FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id AND l.single_select = 0
		JOIN workspace_tables t ON t.id = l.parent_table_id AND t.deleted_at = 0
		WHERE r.table_id = ? AND r.deleted_at = 0`, tableID, tableID)
	if err != nil {
		return nil, err
	}

	var sources []model.RollupSource
	for rows.Next() {
		var s model.RollupSource
		if err := rows.Scan(&s.TableID, &s.TableName, &s.LinkField, &s.Lookup, &s.PairKey); err != nil {
			rows.Close()
			return nil, err
		}

		sources = append(sources, s)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range sources {
		s := &sources[i]
		s.Fields = []model.RollupField{{Name: "name", DisplayName: "Name", FieldType: "text"}}
		own, err := w.Db.QueryContext(ctx, `SELECT field_name, COALESCE(field_display_name, ''), field_type, COALESCE(formula, '') FROM workspace_fields
			WHERE table_id = ? AND deleted_at = 0 ORDER BY created_at`, s.TableID)
		if err != nil {
			return nil, err
		}

		for own.Next() {
			var f model.RollupField
			var formula string
			if err := own.Scan(&f.Name, &f.DisplayName, &f.FieldType, &formula); err != nil {
				own.Close()
				return nil, err
			}

			if f.FieldType != "link" && !rollupWorkedOutOnRead(formula) {
				s.Fields = append(s.Fields, f)
			}
		}

		own.Close()
		if err := own.Err(); err != nil {
			return nil, err
		}

		if err := w.Db.QueryRowContext(ctx, `SELECT COALESCE(field_display_name, '') FROM workspace_fields WHERE table_id = ? AND field_name = ? AND deleted_at = 0 LIMIT 1`,
			sourceOwner(s, tableID), s.LinkField).Scan(&s.LinkDisplay); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	return sources, nil
}

// rollupWorkedOutOnRead tells a rollup over rows, whose value is not stored,
// so another rollup or lookup reading its column would only find it empty.
func rollupWorkedOutOnRead(formula string) bool {
	var f model.FormulaSpec
	if formula == "" || json.Unmarshal([]byte(formula), &f) != nil {
		return false
	}

	spec, ok := f.Rollup()

	return ok && spec.Op != "LOOKUP"
}

func sourceOwner(s *model.RollupSource, tableID string) string {
	if s.Lookup {
		return tableID
	}

	return s.TableID
}
