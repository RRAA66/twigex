// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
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

// CreateAppSession writes a submission's rows through the document save,
// which gives each row the name its table's rule works out in its Values.
func (w *workspaceRepository) CreateAppSession(ctx context.Context, s model.AppSessionWrite) error {
	// Read committed, as changeTaskLinksTx needs.
	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	doc := w.newDocSave()
	doc.auto.actor = s.Session.SubmittedBy
	for _, row := range s.Rows {
		if err := w.createAppRowTx(ctx, tx, row, doc); err != nil {
			return err
		}
	}

	if err := doc.finishTx(ctx, tx); err != nil {
		return err
	}

	for _, row := range s.Rows {
		if name := doc.names[row.ID]; name != "" && blank(row.Values["name"]) {
			row.Values["name"] = name
		}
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

const (
	autoNumberBatch    = 20
	maxAutoNumberSkips = 1000
)

// nextFreeAutoNumberTx gives the first number after last whose value no live
// row of the column has yet, such as one typed into Grid by hand. Past a
// long run of taken numbers it gives the one after the highest taken.
func nextFreeAutoNumberTx(ctx context.Context, tx *sql.Tx, tableName string, number model.AppAutoNumber, last int64) (int64, error) {
	table, err := quoteIdent(tableName)
	if err != nil {
		return 0, err
	}

	column, err := quoteIdent(number.Field)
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
			candidates[i] = number.Format(look.first + int64(i))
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

	return highestAutoNumberTx(ctx, tx, table, column, number.Prefix)
}

// highestAutoNumberTx gives the number after the highest that a live row
// of the column holds after the prefix.
func highestAutoNumberTx(ctx context.Context, tx *sql.Tx, table, column, prefix string) (int64, error) {
	digits := fmt.Sprintf("SUBSTRING(%s, CHAR_LENGTH(?) + 1)", column)
	query := fmt.Sprintf(`SELECT COALESCE(MAX(CAST(%[1]s AS UNSIGNED)), 0) FROM %[2]s
		WHERE LEFT(%[3]s, CHAR_LENGTH(?)) = ? AND %[1]s REGEXP '^[0-9]{1,18}$' AND (deleted_at IS NULL OR deleted_at = 0)`,
		digits, table, column)

	var highest int64
	if err := tx.QueryRowContext(ctx, query, prefix, prefix, prefix, prefix).Scan(&highest); err != nil {
		return 0, err
	}

	return highest + 1, nil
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
	if err := w.insertAppRowTx(ctx, tx, row); err != nil {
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

func (w *workspaceRepository) insertAppRowTx(ctx context.Context, tx *sql.Tx, row model.AppRowWrite) error {
	table, err := quoteIdent(row.TableName)
	if err != nil {
		return err
	}

	columns := []string{"id", "created_at", "updated_at"}
	args := []any{row.ID, row.CreatedAt, row.CreatedAt}

	for _, column := range slices.Sorted(maps.Keys(row.Values)) {
		quoted, err := quoteIdent(column)
		if err != nil {
			return err
		}

		columns = append(columns, quoted)
		args = append(args, row.Values[column])
	}

	err = w.totalsAroundTx(ctx, tx, row.TableName, []string{row.ID}, nil, func() error {
		_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" ("+strings.Join(columns, ", ")+") VALUES ("+sqlPlaceholders(len(args))+")", args...)

		return err
	})

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && slices.Contains(rejectedValueErrors, mysqlErr.Number) {
		return model.ErrValueRejected
	}

	return err
}
