// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"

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

		if own && f.rules.NameFrom != nil && f.rules.NameFrom.Field == c.name {
			return true, nil
		}

		for _, t := range f.rules.Totals {
			if own && t.TargetField == c.name || t.LinesTableID == c.tableID && t.SourceField == c.name {
				return true, nil
			}
		}

		for _, s := range f.rules.SetFields {
			if own && readsFieldRef(s.Formula.Source, c.name) {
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

// tableInRulesTx returns a TableUsedByRulesError when a rule uses the table:
// its own lines mark, a table marked as its lines, or another table's fetch
// or name through a link to it.
func tableInRulesTx(ctx context.Context, tx *sql.Tx, tableID string) error {
	var table, field string
	err := tx.QueryRowContext(ctx, `SELECT r.table_id, r.lines_link_field FROM workspace_table_rules r
		JOIN workspace_tables t ON t.id = r.table_id AND t.deleted_at = 0
		WHERE (r.table_id = ? AND r.lines_of_table_id <> '') OR r.lines_of_table_id = ?
		ORDER BY r.table_id = ? DESC, r.table_id LIMIT 1`, tableID, tableID, tableID).Scan(&table, &field)
	if err == nil {
		return usedByRuleTx(ctx, tx, table, field)
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	incoming, err := incomingLinkFieldsTx(tx, tableID)
	if err != nil {
		return err
	}

	for _, link := range incoming {
		columns, err := fieldColumnsTx(ctx, tx, link.id)
		if err != nil {
			return err
		}

		if len(columns) == 0 {
			continue
		}

		var raw string
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(rules, '{}') FROM workspace_table_rules WHERE table_id = ?`, link.tableID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}

		if err != nil {
			return err
		}

		var rules model.TableRules
		if err := json.Unmarshal([]byte(raw), &rules); err != nil {
			return err
		}

		for _, f := range rules.FetchFrom {
			if f.LinkField == columns[0].name {
				return usedByRuleTx(ctx, tx, link.tableID, f.Field)
			}
		}

		if rules.NameFrom != nil && rules.NameFrom.Field == columns[0].name {
			return usedByRuleTx(ctx, tx, link.tableID, "name")
		}
	}

	return nil
}

// usedByRuleTx is the TableUsedByRulesError for a rule of tableID on field,
// by the names they are shown with.
func usedByRuleTx(ctx context.Context, tx *sql.Tx, tableID, field string) error {
	e := &model.TableUsedByRulesError{Table: tableID, Field: field}
	if d := model.SystemFieldData(tableID, field); d != nil {
		e.Field = d.DisplayName
	}

	err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(display_name, ''), name) FROM workspace_tables WHERE id = ?`, tableID).Scan(&e.Table)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(field_display_name, ''), field_name) FROM workspace_fields
		WHERE table_id = ? AND field_name = ? AND deleted_at = 0 LIMIT 1`, tableID, field).Scan(&e.Field)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	return e
}

// dropColumnFromAppsTx takes a deleted column out of the apps: the section
// fields that show it, and the visibility rules that read it.
func dropColumnFromAppsTx(ctx context.Context, tx *sql.Tx, c tableColumn) error {
	if _, err := tx.ExecContext(ctx, `DELETE sf FROM workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		WHERE s.table_id = ? AND sf.header_name = ?`, c.tableID, c.name); err != nil {
		return err
	}

	return dropColumnFromVisibilityTx(ctx, tx, c)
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

// DeleteSectionFieldsOfDeletedColumns removes the section fields left behind
// by columns deleted before a delete took them out of the apps.
func (w *workspaceRepository) DeleteSectionFieldsOfDeletedColumns(ctx context.Context) error {
	rows, err := w.Db.QueryContext(ctx, `SELECT sf.id, s.table_id, sf.header_name FROM workspace_app_section_fields sf
		JOIN workspace_app_sections s ON s.id = sf.section_id
		WHERE NOT EXISTS (SELECT 1 FROM workspace_fields wf WHERE wf.table_id = s.table_id AND wf.field_name = sf.header_name AND COALESCE(wf.deleted_at, 0) = 0)`)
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

	for chunk := range slices.Chunk(stray, lineBatch) {
		if _, err := w.Db.ExecContext(ctx, `DELETE FROM workspace_app_section_fields WHERE id IN (`+sqlPlaceholders(len(chunk))+`)`, chunk...); err != nil {
			return err
		}
	}

	return nil
}

// readsFieldRef is whether an expression reads the field as [name], so that
// a field whose name is part of a longer one's is not counted.
func readsFieldRef(source, name string) bool {
	return regexp.MustCompile(`\[\s*` + regexp.QuoteMeta(name) + `\s*\]`).MatchString(source)
}
