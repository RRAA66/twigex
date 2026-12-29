// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// pickField is a link field rows of a table pick records through.
type pickField struct {
	tableID, field string
}

// pickScope is the records of linkedTableID a user may pick through any of
// the fields: those they see and, where the row rules of a field's table show
// only rows whose field holds certain records, only those records, so a row
// the user adds stays one they see.
func (a *App) pickScope(user model.User, workspaceID, linkedTableID string, fields []pickField) model.SQLFilter {
	access := a.resolveAccess(a.buildAccessInput(user, workspaceID))
	scope := a.rowScopeFilter(access, user.ID, linkedTableID)
	if len(fields) == 0 {
		return scope
	}

	var allowed []string
	for _, f := range fields {
		ids, limited := ruleRecords(access.RowScopes(f.tableID), f.field)
		if !limited {
			return scope
		}

		allowed = append(allowed, ids...)
	}

	if len(allowed) == 0 {
		return model.SQLFilter{SQL: "1 = 0"}
	}

	slices.Sort(allowed)
	allowed = slices.Compact(allowed)

	return scope.And(model.SQLFilter{SQL: "main.id IN (" + placeholders(len(allowed)) + ")", Args: stringArgs(allowed)})
}

// ruleRecords is the records a row must link to through field for one of the
// scopes to show it; limited is false when a scope shows rows whatever the
// field holds.
func ruleRecords(scopes []model.RowScope, field string) (ids []string, limited bool) {
	if len(scopes) == 0 {
		return nil, false
	}

	for _, scope := range scopes {
		onField := len(scope.Conditions) > 0 && !slices.ContainsFunc(scope.Conditions, func(c model.RowCondition) bool {
			return c.Field != field
		})
		if !onField {
			return nil, false
		}

		for _, c := range scope.Conditions {
			ids = append(ids, c.RecordIDs...)
		}
	}

	return ids, true
}

// requirePickable refuses records of linkedTableID the user may not pick
// through the table's field, as its picker does not offer them.
func (a *App) requirePickable(ctx context.Context, user model.User, workspaceID, tableID, field, linkedTableID string, ids []string) *model.AppError {
	if len(ids) == 0 {
		return nil
	}

	scope := a.pickScope(user, workspaceID, linkedTableID, []pickField{{tableID, field}})
	if scope.SQL == "" {
		return nil
	}

	tableName, err := a.Store.Workspace.GetTableName(linkedTableID)
	if err != nil {
		tlog.Errorw("Failed to get a linked table", "table_id", linkedTableID, "error", err)
		return model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
	}

	visible, err := a.Store.Workspace.RowsMatching(ctx, tableName, ids, scope)
	if err != nil {
		tlog.Errorw("Failed to check the records a link picks", "table_id", linkedTableID, "error", err)
		return model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
	}

	for _, id := range ids {
		if !visible[id] {
			return model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
		}
	}

	return nil
}
