// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/twigex/twigex/model"
)

func (w *workspaceRepository) CreateAppSession(ctx context.Context, s model.AppSessionWrite) error {
	// Read committed, as changeTaskLinksTx needs.
	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}

	defer tx.Rollback()

	for _, row := range s.Rows {
		if err := w.createAppRowTx(ctx, tx, row); err != nil {
			return err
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

func (w *workspaceRepository) createAppRowTx(ctx context.Context, tx *sql.Tx, row model.AppRowWrite) error {
	if err := insertAppRowTx(ctx, tx, row); err != nil {
		return err
	}

	for _, field := range slices.Sorted(maps.Keys(row.Links)) {
		if _, err := w.changeTaskLinksTx(ctx, tx, row.WorkspaceID, row.TableID, row.ID, field, row.Links[field], nil); err != nil {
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
