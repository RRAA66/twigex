// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// documentMoves is the one state each state may move to, and the entry the
// move keeps in the document's history.
var documentMoves = map[string]struct{ to, activity string }{
	model.DocumentDraft:     {model.DocumentSubmitted, model.ActivityDocumentSubmitted},
	model.DocumentSubmitted: {model.DocumentCancelled, model.ActivityDocumentCancelled},
}

// MoveDocument submits a draft and cancels a submitted document, but for a
// draft closed with a document it belongs to.
func (documentRules) MoveDocument(from, to string, closed bool) (string, error) {
	if from == model.DocumentDraft && closed {
		return "", model.ErrDocumentClosed
	}

	move, ok := documentMoves[from]
	if !ok || move.to != to {
		return "", model.ErrDocumentStateMove
	}

	return move.activity, nil
}

// AmendDocument lets only a cancelled document be amended.
func (documentRules) AmendDocument(state string) error {
	if state != model.DocumentCancelled {
		return model.ErrDocumentNotCancelled
	}

	return nil
}

// AmendActivities keep on the amendment the number it was amended from, and
// on the document the number it was amended into.
func (documentRules) AmendActivities(from, into model.DocumentRef) []model.DocumentActivity {
	return []model.DocumentActivity{
		{ItemID: into.ID, Kind: model.ActivityDocumentAmended, Param: "from", Value: from.Name},
		{ItemID: from.ID, Kind: model.ActivityDocumentAmendedInto, Param: "to", Value: into.Name},
	}
}

// SaveActivities keep a save's changes in the history of each row it
// changed, but of a row it added, whose creation is its history.
func (documentRules) SaveActivities(rows []model.SavedRow) ([]model.SaveActivity, error) {
	var entries []model.SaveActivity
	for _, row := range rows {
		changes := row.Changes
		if row.Added || len(changes.Fields) == 0 && len(changes.LinesAdded) == 0 && len(changes.LinesRemoved) == 0 {
			continue
		}

		parameters, err := json.Marshal(changes)
		if err != nil {
			return nil, err
		}

		entries = append(entries, model.SaveActivity{TableID: row.TableID, ItemID: row.ID, Kind: model.ActivityTaskChanged, Parameters: string(parameters)})
	}

	return entries, nil
}

// GetDocumentState gives the state of the document a row is, or is a line
// of.
func (a *App) GetDocumentState(ctx context.Context, workspaceID, tableID, taskID string, user model.User) (*model.DocumentState, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	state, err := a.Store.Workspace.GetDocumentState(ctx, tableID, taskID)
	if err != nil {
		tlog.Errorw("Failed to read a document's state", "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.table_rules_failed", http.StatusInternalServerError)
	}

	return state, nil
}

// AmendDocument makes a draft copy of a cancelled document, for whoever may
// edit it and add rows to its table and to the tables of its lines.
func (a *App) AmendDocument(ctx context.Context, workspaceID, tableID, taskID string, user model.User) (*model.DocumentRef, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) ||
		!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) ||
		!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateTask, model.PermissionCreateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireLinesCreate(ctx, user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	storages, err := a.Store.Storage.GetAll()
	if err != nil {
		tlog.Errorw("Failed to read the file storages to amend a document", "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	files := projectFiles{a: a, dirs: map[string]string{}}
	for _, s := range storages {
		files.dirs[s.ID] = s.Directory
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	amended, err := a.Store.Workspace.AmendDocument(dbCtx, workspaceID, tableID, taskID, user.ID, files)
	switch {
	case errors.Is(err, model.ErrNotADocument):
		return nil, model.NewAppError("workspace.not_a_document", http.StatusBadRequest)
	case errors.Is(err, model.ErrDocumentNotCancelled):
		return nil, model.NewAppError("workspace.document_not_cancelled", http.StatusConflict)
	case errors.Is(err, sql.ErrNoRows):
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	case err != nil:
		tlog.Errorw("Failed to amend a document", "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	a.publishTaskRow(ctx, "task_created", workspaceID, tableID, amended.ID)
	a.publishTaskRow(ctx, "task_updated", workspaceID, tableID, taskID)

	// The amendment has copies of the document's lines.
	lines, err := a.Store.Workspace.GetLinesOf(dbCtx, tableID, []string{amended.ID})
	if err != nil {
		tlog.Warnw("Failed to read an amended document's lines to send them", "table_id", tableID, "task_id", amended.ID, "error", err)
	}

	for _, l := range lines {
		for _, id := range l.TaskIDs {
			a.publishTaskRow(ctx, "task_created", workspaceID, l.TableID, id)
		}
	}

	return amended, nil
}

// MoveDocument submits a draft document or cancels a submitted one, for
// whoever may edit the row.
func (a *App) MoveDocument(ctx context.Context, workspaceID, tableID, taskID, to string, user model.User) (*model.DocumentState, *model.AppError) {
	if to != model.DocumentSubmitted && to != model.DocumentCancelled {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if !a.canReadTable(ctx, user, workspaceID, tableID) || !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	locked, err := a.Store.Workspace.AnyRowLocked(dbCtx, tableID, []string{taskID})
	if err != nil {
		tlog.Errorw("Failed to check the locks of a document", "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	if locked && !a.canEditLockedFields(user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.row_locked", http.StatusForbidden)
	}

	state, err := a.Store.Workspace.SetDocumentState(dbCtx, tableID, taskID, to, user.ID)
	switch {
	case errors.Is(err, model.ErrNotADocument):
		return nil, model.NewAppError("workspace.not_a_document", http.StatusBadRequest)
	case errors.Is(err, model.ErrDocumentStateMove):
		return nil, model.NewAppError("workspace.document_state_move", http.StatusConflict)
	case errors.Is(err, model.ErrDocumentClosed):
		return nil, model.NewAppError("workspace.document_closed", http.StatusConflict)
	case errors.Is(err, sql.ErrNoRows):
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	case err != nil:
		tlog.Errorw("Failed to move a document", "table_id", tableID, "task_id", taskID, "to", to, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	a.publishTaskRow(ctx, "task_updated", workspaceID, tableID, taskID)

	// The lines close with their document.
	lines, err := a.Store.Workspace.GetLinesOf(dbCtx, tableID, []string{taskID})
	if err != nil {
		tlog.Warnw("Failed to read a document's lines to send them", "table_id", tableID, "task_id", taskID, "error", err)
	}

	for _, l := range lines {
		for _, id := range l.TaskIDs {
			a.publishTaskRow(ctx, "task_updated", workspaceID, l.TableID, id)
		}
	}

	return state, nil
}

func (a *App) requireLinesCreate(ctx context.Context, user model.User, workspaceID, tableID, taskID string) *model.AppError {
	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	lines, err := a.Store.Workspace.GetLinesOf(dbCtx, tableID, []string{taskID})
	if err != nil {
		tlog.Errorw("Failed to find the lines of a document to amend", "table_id", tableID, "task_id", taskID, "error", err)
		return model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	for _, l := range lines {
		if !a.CanPerformRowAction(user, workspaceID, l.TableID, model.PermissionCreateTask, model.PermissionCreateTask) {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
	}

	return nil
}
