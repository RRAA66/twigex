// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/twigex/twigex/model"
)

func (w *workspaceRepository) CreateAppSession(ctx context.Context, s model.AppSessionWrite) error {
	counters := autoNumberCounters(s.Rows)
	// Created before the transaction, so two first submissions don't both
	// insert the counter; an unused counter at 0 takes no number.
	for _, c := range counters {
		_, err := w.Db.ExecContext(ctx, `INSERT IGNORE INTO workspace_field_sequences (table_id, field_name) VALUES (?, ?)`, c.tableID, c.field)
		if err != nil {
			return err
		}
	}

	// Read committed, as changeTaskLinksTx needs.
	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	// Locked in one order, so two submissions do not wait on each other's
	// counters; each row then takes its number as the document save does.
	for _, c := range counters {
		if _, err := lockNumberCounterTx(ctx, tx, c.tableID, c.field); err != nil {
			return err
		}
	}

	doc := w.newDocSave()
	for _, row := range s.Rows {
		if n := row.AutoNumber; n != nil {
			number, err := takeNumberTx(ctx, tx, &docTable{id: row.TableID, name: row.TableName},
				model.TableAutoNumber{Field: n.Field, Prefix: n.Prefix, Padding: n.Padding})
			if err != nil {
				return err
			}

			row.Values[n.Field] = number
			if n.Name {
				row.Values["name"] = number
			}
		}

		if err := w.createAppRowTx(ctx, tx, row, doc); err != nil {
			return err
		}
	}

	if err := doc.finishTx(ctx, tx); err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx,
		`INSERT INTO workspace_app_sessions (id, app_id, submitted_by, submitted_at, submitter_info) VALUES (?, ?, ?, ?, ?)`,
		s.Session.ID, s.Session.AppID, s.Session.SubmittedBy, s.Session.SubmittedAt, s.Session.SubmitterInfo,
	)
	if err != nil {
		return err
	}

	for _, sub := range s.Submissions {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspace_app_submissions (id, session_id, app_id, section_id, task_id, parent_task_id, submitted_by, submitted_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			sub.ID, sub.SessionID, sub.AppID, sub.SectionID, sub.TaskID, sub.ParentTaskID, sub.SubmittedBy, sub.SubmittedAt,
		)
		if err != nil {
			return err
		}
	}

	for _, link := range s.Links {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspace_app_submission_links (id, session_id, app_id, section_id, workspace_id, table_id, record_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			link.ID, link.SessionID, link.AppID, link.SectionID, link.WorkspaceID, link.TableID, link.RecordID, link.CreatedAt,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

type autoNumberCounter struct{ tableID, field string }

// autoNumberCounters lists the counters a write numbers from, sorted, so
// submissions lock them in the same order.
func autoNumberCounters(rows []model.AppRowWrite) []autoNumberCounter {
	var counters []autoNumberCounter
	for _, row := range rows {
		if row.AutoNumber == nil {
			continue
		}

		c := autoNumberCounter{row.TableID, row.AutoNumber.Field}
		if !slices.Contains(counters, c) {
			counters = append(counters, c)
		}
	}

	slices.SortFunc(counters, func(a, b autoNumberCounter) int {
		return cmp.Or(cmp.Compare(a.tableID, b.tableID), cmp.Compare(a.field, b.field))
	})

	return counters
}

const (
	autoNumberBatch    = 20
	maxAutoNumberSkips = 1000
)

var errAutoNumbersTaken = errors.New("the next auto-numbers are all taken")

// nextFreeAutoNumberTx gives the first number after last whose value no live
// row of the column has yet, such as one typed into Grid by hand.
func nextFreeAutoNumberTx(ctx context.Context, tx *sql.Tx, row model.AppRowWrite, last int64) (int64, error) {
	table, err := quoteIdent(row.TableName)
	if err != nil {
		return 0, err
	}

	column, err := quoteIdent(row.AutoNumber.Field)
	if err != nil {
		return 0, err
	}

	// The column has no index, so every look is a scan of the table: the
	// next few numbers first, and only when all of them are taken the rest
	// of the skips in one more look, not a look per few.
	looks := []struct{ first, count int64 }{
		{last + 1, autoNumberBatch},
		{last + 1 + autoNumberBatch, maxAutoNumberSkips - autoNumberBatch},
	}

	for _, look := range looks {
		candidates := make([]any, look.count)
		for i := range candidates {
			candidates[i] = row.AutoNumber.Format(look.first + int64(i))
		}

		query := fmt.Sprintf("SELECT %s FROM %s WHERE %s IN (%s) AND (deleted_at IS NULL OR deleted_at = 0)",
			column, table, column, sqlPlaceholders(len(candidates)))

		taken, err := takenAutoNumbersTx(ctx, tx, query, candidates)
		if err != nil {
			return 0, err
		}

		for i, c := range candidates {
			if !taken[autoNumberKey(c.(string))] {
				return look.first + int64(i), nil
			}
		}
	}

	return 0, errAutoNumbersTaken
}

func takenAutoNumbersTx(ctx context.Context, tx *sql.Tx, query string, candidates []any) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, query, candidates...)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	taken := map[string]bool{}
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}

		taken[autoNumberKey(v.String)] = true
	}

	return taken, rows.Err()
}

// The column's collation compares without case or trailing spaces, so a
// value found may differ from the candidate it matched in those.
func autoNumberKey(v string) string {
	return strings.ToLower(strings.TrimRight(v, " "))
}

func (w *workspaceRepository) createAppRowTx(ctx context.Context, tx *sql.Tx, row model.AppRowWrite, doc *docSave) error {
	if err := insertAppRowTx(ctx, tx, row); err != nil {
		return err
	}

	if err := doc.add(ctx, tx, row.TableID, row.ID); err != nil {
		return err
	}

	for _, field := range slices.Sorted(maps.Keys(row.Links)) {
		if _, err := w.changeTaskLinksTx(ctx, tx, row.WorkspaceID, row.TableID, row.ID, field, row.Links[field], nil, doc); err != nil {
			return err
		}
	}

	for _, field := range row.LockFields {
		_, err := tx.ExecContext(ctx,
			`INSERT IGNORE INTO workspace_row_locks (id, workspace_id, table_id, row_id, field_name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			model.NewID(), row.WorkspaceID, row.TableID, row.ID, field, row.CreatedAt,
		)
		if err != nil {
			return err
		}
	}

	for _, a := range row.Attachments {
		if err := insertAttachmentTx(ctx, tx, a); err != nil {
			return err
		}
	}

	return nil
}

func insertAppRowTx(ctx context.Context, tx *sql.Tx, row model.AppRowWrite) error {
	table, err := quoteIdent(row.TableName)
	if err != nil {
		return err
	}

	columns := []string{"id", "created_at"}
	args := []any{row.ID, row.CreatedAt}

	for _, column := range slices.Sorted(maps.Keys(row.Values)) {
		quoted, err := quoteIdent(column)
		if err != nil {
			return err
		}

		columns = append(columns, quoted)
		args = append(args, row.Values[column])
	}

	_, err = tx.ExecContext(ctx, "INSERT INTO "+table+" ("+strings.Join(columns, ", ")+") VALUES ("+sqlPlaceholders(len(args))+")", args...)

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && slices.Contains(rejectedValueErrors, mysqlErr.Number) {
		return model.ErrValueRejected
	}

	return err
}
