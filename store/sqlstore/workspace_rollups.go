// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/twigex/twigex/model"
)

const rollupBatch = 1000

// rollupLink is the junction of a link field and the table its rows are read
// from.
type rollupLink struct {
	junction, junctionID, parentID string
}

func (w *workspaceRepository) rollupLinkOf(ctx context.Context, ownerTableID, field string) (rollupLink, error) {
	var l rollupLink
	err := w.Db.QueryRowContext(ctx, `SELECT l.name, l.id, COALESCE(l.parent_table_id, '') FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id
		WHERE r.table_id = ? AND r.table_name = ? AND r.deleted_at = 0 AND l.single_select = 0
		ORDER BY r.created_at DESC LIMIT 1`, ownerTableID, field).Scan(&l.junction, &l.junctionID, &l.parentID)

	return l, err
}

// GetRollupValues gives the rollup's value for each of the rows that has one:
// the linked rows' SUM, AVERAGE, MIN, MAX or COUNT, or the field of the row
// picked. numeric is whether the values are numbers.
func (w *workspaceRepository) GetRollupValues(ctx context.Context, q model.RollupQuery) (values map[string]string, numeric bool, err error) {
	r := q.Rollup
	lookup := r.Op == "LOOKUP"

	owner, key, linked := r.TableID, "parent_table_item_id", "table_item_id"
	want := q.TableID
	if lookup {
		owner, key, linked = q.TableID, "table_item_id", "parent_table_item_id"
		want = r.TableID
	}

	link, err := w.rollupLinkOf(ctx, owner, r.LinkField)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && link.parentID != want) {
		return map[string]string{}, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	source, err := w.GetTableName(r.TableID)
	if err != nil {
		return nil, false, err
	}

	var fieldType string
	if r.Op != "COUNT" {
		err = w.Db.QueryRowContext(ctx, `SELECT field_type FROM workspace_fields WHERE table_id = ? AND field_name = ? AND deleted_at = 0 LIMIT 1`,
			r.TableID, r.SourceField).Scan(&fieldType)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, false, err
		}
	}

	numeric = slices.Contains([]string{"number", "decimal", "calculations"}, fieldType)
	table, err := quoteIdent(source)
	if err != nil {
		return nil, false, err
	}

	junction, err := quoteIdent(link.junction)
	if err != nil {
		return nil, false, err
	}

	aggregate := "COUNT(*)"
	if r.Op != "COUNT" {
		column, err := quoteIdent(r.SourceField)
		if err != nil {
			return nil, false, err
		}

		value := "s." + column
		if numeric && r.Op != "LOOKUP" {
			value = "CAST(NULLIF(CAST(s." + column + " AS CHAR), '') AS DECIMAL(30,6))"
		}

		aggregate = map[string]string{"SUM": "SUM", "AVERAGE": "AVG", "MIN": "MIN", "MAX": "MAX", "LOOKUP": "MIN"}[r.Op] + "(" + value + ")"
	}

	numeric = numeric || r.Op == "COUNT"
	collation, err := w.rowIDCollation(ctx, source)
	if err != nil {
		return nil, false, err
	}

	values = map[string]string{}
	for chunk := range slices.Chunk(q.RowIDs, rollupBatch) {
		rows, err := w.Db.QueryContext(ctx, "SELECT j."+key+", "+aggregate+" FROM "+junction+" j JOIN "+table+" s ON s.id = j."+linked+" COLLATE "+collation+
			" WHERE j.parent_table_id = ? AND j."+key+" IN ("+sqlPlaceholders(len(chunk))+") AND (s.deleted_at IS NULL OR s.deleted_at = 0) GROUP BY j."+key,
			append([]any{link.junctionID}, toInterfaceSlice(chunk)...)...)
		if err != nil {
			return nil, false, err
		}

		for rows.Next() {
			var id string
			var v sql.NullString
			if err := rows.Scan(&id, &v); err != nil {
				rows.Close()
				return nil, false, err
			}

			if v.Valid {
				values[id] = v.String
			}
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, false, err
		}
	}

	return values, numeric, nil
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
