// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/twigex/twigex/model"
)

// tableColumn is a column of a table, by its field name.
type tableColumn struct{ tableID, name string }

func fieldColumnsTx(ctx context.Context, tx *sql.Tx, fieldIDs ...string) ([]tableColumn, error) {
	var columns []tableColumn
	for _, id := range fieldIDs {
		if id == "" {
			continue
		}

		var c tableColumn
		err := tx.QueryRowContext(ctx, `SELECT table_id, field_name FROM workspace_fields WHERE id = ?`, id).Scan(&c.tableID, &c.name)
		if err == sql.ErrNoRows {
			continue
		}

		if err != nil {
			return nil, err
		}

		columns = append(columns, c)
	}

	return columns, nil
}

// columnInTableRulesTx answers whether a table rule sets or reads the
// column: its table's lines link, totals, numbering, fetched values and
// set-field formulas, a parent's totals over it, or a fetch from it.
func columnInTableRulesTx(ctx context.Context, tx *sql.Tx, c tableColumn) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_id, lines_link_field, COALESCE(rules, '{}') FROM workspace_table_rules
		WHERE table_id = ? OR JSON_SEARCH(rules, 'one', CONCAT('%', ?, '%')) IS NOT NULL`, c.tableID, c.name)
	if err != nil {
		return false, err
	}

	type found struct {
		tableID, linesLink string
		rules              model.TableRules
	}

	var all []found
	for rows.Next() {
		var f found
		var raw string
		if err := rows.Scan(&f.tableID, &f.linesLink, &raw); err != nil {
			rows.Close()
			return false, err
		}

		if err := json.Unmarshal([]byte(raw), &f.rules); err != nil {
			rows.Close()
			return false, err
		}

		all = append(all, f)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}

	for _, f := range all {
		own := f.tableID == c.tableID
		if own && f.linesLink == c.name {
			return true, nil
		}

		if own && f.rules.AutoNumber != nil && f.rules.AutoNumber.Field == c.name {
			return true, nil
		}

		for _, t := range f.rules.Totals {
			if own && t.TargetField == c.name || t.LinesTableID == c.tableID && t.SourceField == c.name {
				return true, nil
			}
		}

		for _, s := range f.rules.SetFields {
			if own && strings.Contains(s.Formula.Source, c.name) {
				return true, nil
			}
		}

		for _, r := range f.rules.FetchFrom {
			if own && (r.Field == c.name || r.LinkField == c.name) {
				return true, nil
			}

			if r.Col != c.name {
				continue
			}

			var target string
			err := tx.QueryRowContext(ctx, `SELECT COALESCE(jt.parent_table_id, '') FROM workspace_relationships wr
				LEFT JOIN workspace_tables jt ON jt.id = wr.linked_table_id
				WHERE wr.table_id = ? AND wr.table_name = ? ORDER BY wr.created_at DESC LIMIT 1`, f.tableID, r.LinkField).Scan(&target)
			if err != nil && err != sql.ErrNoRows {
				return false, err
			}

			if target == c.tableID {
				return true, nil
			}
		}
	}

	return false, nil
}

// dropColumnFromAppsTx takes a deleted column out of the apps: the section
// fields that show it, and the fetches, visibility rules, numbering, name
// fills and totals of the sections that read it.
func dropColumnFromAppsTx(ctx context.Context, tx *sql.Tx, c tableColumn) error {
	if _, err := tx.ExecContext(ctx, `DELETE sf FROM workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		WHERE s.table_id = ? AND sf.header_name = ?`, c.tableID, c.name); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		SET sf.fetch_from_field = '', sf.fetch_from_col = ''
		WHERE s.table_id = ? AND sf.fetch_from_field = ?`, c.tableID, c.name); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		JOIN workspace_relationships wr ON wr.table_id = s.table_id AND wr.table_name = sf.fetch_from_field AND COALESCE(wr.deleted_at, 0) = 0
		JOIN workspace_tables jt ON jt.id = wr.linked_table_id
		SET sf.fetch_from_field = '', sf.fetch_from_col = ''
		WHERE sf.fetch_from_col = ? AND jt.parent_table_id = ?`, c.name, c.tableID); err != nil {
		return err
	}

	if err := dropColumnFromVisibilityTx(ctx, tx, c); err != nil {
		return err
	}

	return dropColumnFromSectionsTx(ctx, tx, c)
}

// A rule that watched the column is dropped whole, as a form's is: a
// condition left out would change what the rest of it means.
func dropColumnFromVisibilityTx(ctx context.Context, tx *sql.Tx, c tableColumn) error {
	rows, err := tx.QueryContext(ctx, `SELECT sf.id, sf.visibility_rule FROM workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		WHERE s.table_id = ? AND sf.visibility_rule IS NOT NULL AND sf.visibility_rule <> ''`, c.tableID)
	if err != nil {
		return err
	}

	var watching []string
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}

		var rule model.AppVisibilityRule
		if json.Unmarshal([]byte(raw), &rule) != nil {
			continue
		}

		if rule.TriggerField == c.name || slices.ContainsFunc(rule.Conditions, func(v model.VisibilityCondition) bool { return v.TriggerField == c.name }) {
			watching = append(watching, id)
		}
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, id := range watching {
		if _, err := tx.ExecContext(ctx, `UPDATE workspace_app_section_fields SET visibility_rule = NULL WHERE id = ?`, id); err != nil {
			return err
		}
	}

	return nil
}

func dropColumnFromSectionsTx(ctx context.Context, tx *sql.Tx, c tableColumn) error {
	rows, err := tx.QueryContext(ctx, `SELECT s.id, s.table_id, s.auto_number_field, s.name_fill_section_id, s.name_fill_field,
		COALESCE(s.aggregation_rules, '')
		FROM workspace_app_sections s
		WHERE s.app_id IN (SELECT app_id FROM workspace_app_sections WHERE table_id = ?)`, c.tableID)
	if err != nil {
		return err
	}

	type section struct {
		id, tableID, autoNumber, nameFillSection, nameFill, aggregation string
	}

	var sections []section
	tableOf := map[string]string{}
	for rows.Next() {
		var s section
		if err := rows.Scan(&s.id, &s.tableID, &s.autoNumber, &s.nameFillSection, &s.nameFill, &s.aggregation); err != nil {
			rows.Close()
			return err
		}

		sections = append(sections, s)
		tableOf[s.id] = s.tableID
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, s := range sections {
		if s.tableID == c.tableID && s.autoNumber == c.name {
			if _, err := tx.ExecContext(ctx, `UPDATE workspace_app_sections SET auto_number_enabled = 0, auto_number_field = '' WHERE id = ?`, s.id); err != nil {
				return err
			}
		}

		if tableOf[s.nameFillSection] == c.tableID && s.nameFill == c.name {
			if _, err := tx.ExecContext(ctx, `UPDATE workspace_app_sections SET name_fill_field = '' WHERE id = ?`, s.id); err != nil {
				return err
			}
		}

		var rules []model.AggregationRule
		if s.aggregation == "" || json.Unmarshal([]byte(s.aggregation), &rules) != nil {
			continue
		}

		kept := slices.DeleteFunc(slices.Clone(rules), func(r model.AggregationRule) bool {
			return s.tableID == c.tableID && r.TargetField == c.name || tableOf[r.SourceSectionID] == c.tableID && r.SourceField == c.name
		})
		if len(kept) == len(rules) {
			continue
		}

		raw, err := json.Marshal(kept)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `UPDATE workspace_app_sections SET aggregation_rules = ? WHERE id = ?`, string(raw), s.id); err != nil {
			return err
		}
	}

	return nil
}

// DeleteSectionFieldsOfDeletedColumns removes the section fields left behind
// by columns deleted before a delete took them out of the apps.
func (w *workspaceRepository) DeleteSectionFieldsOfDeletedColumns(ctx context.Context) error {
	rows, err := w.Db.QueryContext(ctx, `SELECT sf.id, s.table_id, sf.header_name FROM workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		WHERE NOT EXISTS (SELECT 1 FROM workspace_fields wf WHERE wf.table_id = s.table_id AND wf.field_name = sf.header_name AND wf.deleted_at = 0)`)
	if err != nil {
		return err
	}

	var stray []any
	for rows.Next() {
		var id, tableID, name string
		if err := rows.Scan(&id, &tableID, &name); err != nil {
			rows.Close()
			return err
		}

		if model.SystemFieldData(tableID, name) == nil {
			stray = append(stray, id)
		}
	}

	rows.Close()
	if err := rows.Err(); err != nil || len(stray) == 0 {
		return err
	}

	_, err = w.Db.ExecContext(ctx, `DELETE FROM workspace_app_section_fields WHERE id IN (`+sqlPlaceholders(len(stray))+`)`, stray...)

	return err
}
