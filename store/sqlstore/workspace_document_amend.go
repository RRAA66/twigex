// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/twigex/twigex/model"
)

// notCopied are the columns of an amended row the copy leaves to the save.
var notCopied = []string{"id", "created_at", "updated_at", "deleted_at", "created_by", "parent_task_id"}

// maxAmendments is how many amendments of one document are numbered.
const maxAmendments = 1000

// AmendDocument makes a draft copy of a cancelled document with all its
// lines, in their order, numbered after it, in one transaction. The copy's
// totals and calculations are worked out by the same save as any other.
func (w *workspaceRepository) AmendDocument(ctx context.Context, workspaceID, tableID, rowID, userID string, files model.AttachmentCopier) (*model.DocumentRef, error) {
	tx, err := w.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	// A file is copied when its row is, so one made for a copy that is not
	// kept goes with it.
	var copied []model.WorkspaceAttachment
	kept := false
	defer func() {
		if !kept && files != nil {
			for _, c := range copied {
				files.RemoveAttachmentFile(context.WithoutCancel(ctx), c)
			}
		}
	}()

	copyFiles := func(fromTable, fromRow, toTable, toRow string) error {
		if files == nil {
			return nil
		}

		made, err := w.copyAttachmentsTx(ctx, tx, files, fromTable, fromRow, toTable, toRow, userID)
		copied = append(copied, made...)

		return err
	}

	d := w.newDocSave()
	d.by = userID
	t, err := d.table(ctx, tx, tableID)
	if err != nil {
		return nil, err
	}

	if t == nil || !t.isParent() {
		return nil, model.ErrNotADocument
	}

	d.skipClosed = true
	if err := d.lockTx(ctx, tx, rowRef{tableID, []string{rowID}}); err != nil {
		return nil, err
	}

	old, err := w.SelectTaskByIDTx(tx, t.name, rowID)
	if err != nil {
		return nil, err
	}

	if deleted, _ := strconv.ParseInt(fmt.Sprint(amendedValue(old, "deleted_at")), 10, 64); old == nil || deleted > 0 {
		return nil, sql.ErrNoRows
	}

	states, err := documentStatesTx(ctx, tx, []string{rowID})
	if err != nil {
		return nil, err
	}

	if w.documentRules == nil {
		return nil, model.ErrDocumentNotCancelled
	}

	if err := w.documentRules.AmendDocument(states[rowID]); err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	number := "name"
	if n := t.rules.AutoNumber; n != nil && n.Field != "" {
		number = n.Field
	}

	oldNumber := fmt.Sprint(cmp.Or(amendedValue(old, number), amendedValue(old, "name"), any(rowID)))
	original, err := originalNumberTx(ctx, tx, t.name, number, rowID, oldNumber)
	if err != nil {
		return nil, err
	}

	newNumber, err := freeAmendmentNumberTx(ctx, tx, t.name, number, original)
	if err != nil {
		return nil, err
	}

	values, err := w.copiedValuesTx(ctx, tx, d, t, *old)
	if err != nil {
		return nil, err
	}

	values[number] = newNumber
	if fmt.Sprint(amendedValue(old, "name")) == oldNumber {
		values["name"] = newNumber
	}

	values["created_by"] = userID
	links, err := w.copiedLinksTx(ctx, tx, d, t, rowID, "")
	if err != nil {
		return nil, err
	}

	locks, err := rowLocksTx(ctx, tx, tableID, rowID)
	if err != nil {
		return nil, err
	}

	newID := model.NewID()
	err = w.createAppRowTx(ctx, tx, model.AppRowWrite{
		ID: newID, WorkspaceID: workspaceID, TableID: tableID, TableName: t.name, CreatedAt: now, Values: values, Links: links, LockFields: locks,
	}, d)
	if err != nil {
		return nil, err
	}

	if err := copyFiles(tableID, rowID, tableID, newID); err != nil {
		return nil, err
	}

	for _, linesID := range t.linesTables {
		if err := w.copyLinesTx(ctx, tx, d, workspaceID, linesID, rowID, newID, now, copyFiles); err != nil {
			return nil, err
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_document_amendments (row_id, table_id, amended_from, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		newID, tableID, rowID, userID, now); err != nil {
		return nil, err
	}

	if err := d.finishTx(ctx, tx); err != nil {
		return nil, err
	}

	from, into := model.DocumentRef{ID: rowID, Name: oldNumber}, model.DocumentRef{ID: newID, Name: newNumber}
	for _, a := range w.documentRules.AmendActivities(from, into) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO activity (id, app, type, user_id, affected_user, item_id, parent_id, parameters, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			model.NewID(), model.AppProjects, a.Kind, userID, userID, a.ItemID, tableID, fmt.Sprintf(`{%q:%q}`, a.Param, a.Value), now); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	kept = true

	return &model.DocumentRef{ID: newID, Name: newNumber}, nil
}

// copyAttachmentsTx gives the new row a copy of each file of the old one, in
// its file fields, with the file copied by files; it returns the copies it
// made, also when it fails part way.
func (w *workspaceRepository) copyAttachmentsTx(ctx context.Context, tx *sql.Tx, files model.AttachmentCopier, fromTable, fromRow, toTable, toRow, userID string) ([]model.WorkspaceAttachment, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id, a.workspace_id, a.field_id, a.name, a.size, a.mime_type, a.width, a.height, COALESCE(a.storage_id, ''), a.created_at
		FROM workspace_attachments a
		JOIN workspace_fields f ON f.id = a.field_id AND f.field_type = 'file' AND f.deleted_at = 0
		WHERE a.table_id = ? AND a.task_id = ? AND a.deleted_at = 0 ORDER BY a.created_at, a.id`, fromTable, fromRow)
	if err != nil {
		return nil, err
	}

	var found []model.WorkspaceAttachment
	for rows.Next() {
		a := model.WorkspaceAttachment{TableID: fromTable, TaskID: fromRow}
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &a.FieldID, &a.Name, &a.Size, &a.MimeType, &a.Width, &a.Height, &a.StorageID, &a.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}

		found = append(found, a)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var made []model.WorkspaceAttachment
	for _, from := range found {
		to := from
		to.ID, to.TableID, to.TaskID, to.UserID = model.NewID(), toTable, toRow, userID
		to.UpdatedAt = from.CreatedAt
		if err := files.CopyAttachmentFile(ctx, from, to); err != nil {
			return made, err
		}

		made = append(made, to)
		if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_attachments (id, workspace_id, table_id, field_id, task_id, user_id, name, size, mime_type, width, height, storage_id, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, 0)`,
			to.ID, to.WorkspaceID, to.TableID, to.FieldID, to.TaskID, to.UserID, to.Name, to.Size, to.MimeType, to.Width, to.Height, to.StorageID, to.CreatedAt, to.UpdatedAt); err != nil {
			return made, err
		}
	}

	return made, nil
}

func amendedValue(row *map[string]any, column string) any {
	if row == nil {
		return nil
	}

	return (*row)[column]
}

// originalNumberTx is the number of the document the chain of amendments
// started from, so that an amendment of X-1 is numbered X-2, not X-1-1. It is
// the row's own number when the row is no amendment or the original is gone.
// The original stays locked until the amendment is saved, so two amendments
// of one chain at once do not take the same number.
func originalNumberTx(ctx context.Context, tx *sql.Tx, tableName, field, rowID, own string) (string, error) {
	root := rowID
	for range maxAmendments {
		var from string
		err := tx.QueryRowContext(ctx, `SELECT amended_from FROM workspace_document_amendments WHERE row_id = ?`, root).Scan(&from)
		if err == sql.ErrNoRows {
			break
		}

		if err != nil {
			return "", err
		}

		root = from
	}

	if root == rowID {
		return own, nil
	}

	table, err := quoteIdent(tableName)
	if err != nil {
		return "", err
	}

	column, err := quoteIdent(field)
	if err != nil {
		return "", err
	}

	var number sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT "+column+" FROM "+table+" WHERE id = ? AND (deleted_at IS NULL OR deleted_at = 0) FOR UPDATE", root).Scan(&number)
	if err == sql.ErrNoRows || (err == nil && number.String == "") {
		return own, nil
	}

	return number.String, err
}

// freeAmendmentNumberTx gives// freeAmendmentNumberTx gives the old number with the first -1, -2... that no
// live row of the column has.
func freeAmendmentNumberTx(ctx context.Context, tx *sql.Tx, tableName, field, old string) (string, error) {
	table, err := quoteIdent(tableName)
	if err != nil {
		return "", err
	}

	column, err := quoteIdent(field)
	if err != nil {
		return "", err
	}

	candidates := make([]any, maxAmendments)
	for i := range candidates {
		candidates[i] = old + "-" + strconv.Itoa(i+1)
	}

	taken := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "SELECT "+column+" FROM "+table+" WHERE "+column+" IN ("+sqlPlaceholders(len(candidates))+") AND (deleted_at IS NULL OR deleted_at = 0)", candidates...)
	if err != nil {
		return "", err
	}

	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return "", err
		}

		taken[v] = true
	}

	if err := rows.Err(); err != nil {
		return "", err
	}

	for _, c := range candidates {
		if !taken[c.(string)] {
			return c.(string), nil
		}
	}

	return "", fmt.Errorf("document %q has %d amendments", old, maxAmendments)
}

// copiedValuesTx is the values of a row an amendment keeps: its own columns,
// not its links, calculations or files, nor what the table's rules keep.
func (w *workspaceRepository) copiedValuesTx(ctx context.Context, tx *sql.Tx, d *docSave, t *docTable, row map[string]any) (map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `SELECT field_name FROM workspace_fields WHERE table_id = ? AND deleted_at = 0
		AND field_type IN ('link', 'master link', 'calculations', 'file')`, t.id)
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	skip := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}

		skip[name] = true
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	values := map[string]any{}
	for column, v := range row {
		if slices.Contains(notCopied, column) || skip[column] || t.kept(column) || v == nil {
			continue
		}

		if b, ok := v.([]byte); ok {
			v = string(b)
		}

		values[column] = v
	}

	return values, nil
}

// rowLocksTx names the locked fields of a row, so that a copy of a row made
// through an app is locked as the app locked the row.
func rowLocksTx(ctx context.Context, tx *sql.Tx, tableID, rowID string) ([]string, error) {
	return queryIDsTx(ctx, tx, `SELECT field_name FROM workspace_row_locks WHERE table_id = ? AND row_id = ? ORDER BY field_name`, tableID, rowID)
}

// copiedLinksTx lists what a row links to, by link field. The field that
// links a line to its parent, and a parent's field that links back to its
// lines, are left out: the copy gets its own.
func (w *workspaceRepository) copiedLinksTx(ctx context.Context, tx *sql.Tx, d *docSave, t *docTable, rowID, parentField string) (map[string][]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.table_name, l.name, l.id, COALESCE(l.parent_table_id, '') FROM workspace_relationships r
		JOIN workspace_tables l ON l.id = r.linked_table_id AND l.single_select = 0
		WHERE r.table_id = ? AND r.deleted_at = 0 ORDER BY r.created_at DESC`, t.id)
	if err != nil {
		return nil, err
	}

	type link struct{ field, junction, id, target string }
	var found []link
	seen := map[string]bool{}
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.field, &l.junction, &l.id, &l.target); err != nil {
			rows.Close()
			return nil, err
		}

		if !seen[l.field] {
			seen[l.field] = true
			found = append(found, l)
		}
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	links := map[string][]string{}
	for _, l := range found {
		if l.field == parentField || slices.Contains(t.linesTables, l.target) {
			continue
		}

		junction, err := quoteIdent(l.junction)
		if err != nil {
			return nil, err
		}

		ids, err := queryIDsTx(ctx, tx, "SELECT parent_table_item_id FROM "+junction+" WHERE table_item_id = ? AND parent_table_id = ?", rowID, l.id)
		if err != nil {
			return nil, err
		}

		if len(ids) > 0 {
			links[l.field] = ids
		}
	}

	return links, nil
}

// copyLinesTx copies the live lines of a document, in their order, under the
// copy: each line is linked to its new parent as it is made, so the lines are
// placed in the order they are made in.
func (w *workspaceRepository) copyLinesTx(ctx context.Context, tx *sql.Tx, d *docSave, workspaceID, linesID, oldParent, newParent string, now int64, copyFiles func(fromTable, fromRow, toTable, toRow string) error) error {
	lines, err := d.table(ctx, tx, linesID)
	if err != nil || lines == nil {
		return err
	}

	ids, err := queryIDsTx(ctx, tx, `SELECT row_id FROM workspace_line_positions WHERE table_id = ? AND parent_id = ? ORDER BY position, row_id`, linesID, oldParent)
	if err != nil {
		return err
	}

	for _, id := range ids {
		row, err := w.SelectTaskByIDTx(tx, lines.name, id)
		if err != nil {
			return err
		}

		if deleted, _ := strconv.ParseInt(fmt.Sprint(amendedValue(row, "deleted_at")), 10, 64); row == nil || deleted > 0 {
			continue
		}

		values, err := w.copiedValuesTx(ctx, tx, d, lines, *row)
		if err != nil {
			return err
		}

		links, err := w.copiedLinksTx(ctx, tx, d, lines, id, lines.linkField)
		if err != nil {
			return err
		}

		links[lines.linkField] = []string{newParent}
		locks, err := rowLocksTx(ctx, tx, linesID, id)
		if err != nil {
			return err
		}

		newLine := model.NewID()
		err = w.createAppRowTx(ctx, tx, model.AppRowWrite{
			ID: newLine, WorkspaceID: workspaceID, TableID: linesID, TableName: lines.name, CreatedAt: now, Values: values, Links: links, LockFields: locks,
		}, d)
		if err != nil {
			return err
		}

		if err := copyFiles(linesID, id, linesID, newLine); err != nil {
			return err
		}
	}

	return nil
}

// amendmentsOfTx tells which document a row was amended from and which
// documents amend it, by name; a deleted one is left out.
func (w *workspaceRepository) amendmentsOfTx(ctx context.Context, q querier, tableName, rowID string) (from *model.DocumentRef, by []model.DocumentRef, err error) {
	var fromID string
	err = q.QueryRowContext(ctx, `SELECT amended_from FROM workspace_document_amendments WHERE row_id = ?`, rowID).Scan(&fromID)
	if err != nil && err != sql.ErrNoRows {
		return nil, nil, err
	}

	byIDs, err := queryIDsTx(ctx, q, `SELECT row_id FROM workspace_document_amendments WHERE amended_from = ? ORDER BY created_at, row_id`, rowID)
	if err != nil {
		return nil, nil, err
	}

	ids := slices.Clone(byIDs)
	if fromID != "" {
		ids = append(ids, fromID)
	}

	if len(ids) == 0 {
		return nil, nil, nil
	}

	table, err := quoteIdent(tableName)
	if err != nil {
		return nil, nil, err
	}

	rows, err := q.QueryContext(ctx, "SELECT id, COALESCE(name, '') FROM "+table+" WHERE id IN ("+sqlPlaceholders(len(ids))+") AND (deleted_at IS NULL OR deleted_at = 0)", toInterfaceSlice(ids)...)
	if err != nil {
		return nil, nil, err
	}

	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, nil, err
		}

		names[id] = name
	}

	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	if name, ok := names[fromID]; ok {
		from = &model.DocumentRef{ID: fromID, Name: name}
	}

	for _, id := range byIDs {
		if name, ok := names[id]; ok {
			by = append(by, model.DocumentRef{ID: id, Name: name})
		}
	}

	// Made in the same second they have no order of their own, so the
	// numbers give it.
	slices.SortFunc(by, func(x, y model.DocumentRef) int {
		return cmp.Or(cmp.Compare(len(x.Name), len(y.Name)), cmp.Compare(x.Name, y.Name))
	})

	return from, by, nil
}
