// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

func (w *workspaceRepository) readRollupsTx(ctx context.Context, q model.RollupQuery, which []int, out []model.RollupValues) error {
	first := q.Rollups[which[0]]
	lookup := first.Op == "LOOKUP"

	owner, key, linked := first.TableID, "parent_table_item_id", "table_item_id"
	want := q.TableID
	if lookup {
		owner, key, linked = q.TableID, "table_item_id", "parent_table_item_id"
		want = first.TableID
	}

	link, err := w.rollupLinkOf(ctx, owner, first.LinkField)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && link.parentID != want) {
		return nil
	}

	if err != nil {
		return err
	}

	var source string
	err = w.reader(ctx).QueryRowContext(ctx, `SELECT name FROM workspace_tables WHERE id = ?`, first.TableID).Scan(&source)
	if err != nil {
		return err
	}

	table, err := quoteIdent(source)
	if err != nil {
		return err
	}

	junction, err := quoteIdent(link.junction)
	if err != nil {
		return err
	}

	collation, err := w.rowIDCollation(ctx, source)
	if err != nil {
		return err
	}

	aggregates := make([]string, len(which))
	for n, i := range which {
		aggregates[n], out[i].Numeric, err = w.rollupAggregate(ctx, q.Rollups[i])
		if err != nil {
			return err
		}
	}

	// Checked per joined row, so a rule costs what the linked rows do, not the
	// source table.
	var scope string
	var scopeArgs []any
	if f := q.Scope[first.TableID]; f.SQL != "" {
		scope = " AND EXISTS (SELECT 1 FROM " + table + " main WHERE main.id = s.id AND (" + f.SQL + "))"
		scopeArgs = f.Args
	}

	for chunk := range slices.Chunk(q.RowIDs, rollupBatch) {
		args := append([]any{link.junctionID}, toInterfaceSlice(chunk)...)
		rows, err := w.reader(ctx).QueryContext(ctx, "SELECT j."+key+", "+strings.Join(aggregates, ", ")+" FROM "+junction+" j JOIN "+table+" s ON s.id = j."+linked+" COLLATE "+collation+
			" WHERE j.parent_table_id = ? AND j."+key+" IN ("+sqlPlaceholders(len(chunk))+") AND (s.deleted_at IS NULL OR s.deleted_at = 0)"+scope+" GROUP BY j."+key,
			append(args, scopeArgs...)...)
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

	value := "s." + column
	filled := "NULLIF(CAST(s." + column + " AS CHAR), '')"
	switch r.Op {
	case "COUNTA":
		return "COUNT(" + filled + ")", true, nil
	case "COUNT_DISTINCT":
		return "COUNT(DISTINCT " + filled + ")", true, nil
	case "JOIN":
		return "LEFT(GROUP_CONCAT(" + filled + " ORDER BY " + filled + ", s.id SEPARATOR ', '), " + strconv.Itoa(rollupJoinLength) + ")", false, nil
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
	found, err := w.Db.QueryContext(ctx, `SELECT table_id, formula FROM workspace_fields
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

	for _, h := range holders {
		if fields != nil && (h.spec.Op == "COUNT" || !slices.Contains(fields, h.spec.SourceField)) {
			continue
		}

		// A rollup reads rows that link to the owner; a lookup reads the row
		// the owner links to.
		owner, key, linked := sourceTableID, "parent_table_item_id", "table_item_id"
		if h.spec.Op == "LOOKUP" {
			owner, key, linked = h.tableID, "table_item_id", "parent_table_item_id"
		}

		link, err := w.rollupLinkOf(ctx, owner, h.spec.LinkField)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}

		if err != nil {
			return nil, err
		}

		junction, err := quoteIdent(link.junction)
		if err != nil {
			return nil, err
		}

		rows, err := w.Db.QueryContext(ctx, "SELECT DISTINCT "+key+" FROM "+junction+" WHERE parent_table_id = ? AND "+linked+" IN ("+sqlPlaceholders(len(rowIDs))+")",
			append([]any{link.junctionID}, toInterfaceSlice(rowIDs)...)...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}

			if !slices.Contains(parents[h.tableID], id) {
				parents[h.tableID] = append(parents[h.tableID], id)
			}
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return parents, nil
}

// GetRollupSources lists the tables a rollup on the table can be built from.
func (w *workspaceRepository) GetRollupSources(ctx context.Context, tableID string) ([]model.RollupSource, error) {
	rows, err := w.Db.QueryContext(ctx, `SELECT r.table_id, COALESCE(NULLIF(t.display_name, ''), t.name), r.table_name, 0
		FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id AND l.single_select = 0 AND l.parent_table_id = ?
		JOIN workspace_tables t ON t.id = r.table_id AND t.deleted_at = 0
		WHERE r.deleted_at = 0
		UNION ALL
		SELECT l.parent_table_id, COALESCE(NULLIF(t.display_name, ''), t.name), r.table_name, 1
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
		if err := rows.Scan(&s.TableID, &s.TableName, &s.LinkField, &s.Lookup); err != nil {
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
		own, err := w.Db.QueryContext(ctx, `SELECT field_name, COALESCE(field_display_name, ''), field_type FROM workspace_fields
			WHERE table_id = ? AND deleted_at = 0 ORDER BY created_at`, s.TableID)
		if err != nil {
			return nil, err
		}

		for own.Next() {
			var f model.RollupField
			if err := own.Scan(&f.Name, &f.DisplayName, &f.FieldType); err != nil {
				own.Close()
				return nil, err
			}

			if f.FieldType != "link" {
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

func sourceOwner(s *model.RollupSource, tableID string) string {
	if s.Lookup {
		return tableID
	}

	return s.TableID
}
