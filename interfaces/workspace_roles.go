// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package interfaces

import "github.com/twigex/twigex/model"

type AccessInput struct {
	Roles       []model.ProjectWorkspaceRole
	TablePerms  []model.TablePermission
	AppPerms    []model.AppPermission
	RowRules    []model.RowRule
	FieldPerms  []model.FieldPermission
	StatusMoves []model.StatusMove
	// Unread marks an input whose roles or rules could not be read, which
	// grants no access at all.
	Unread bool
}

type WorkspaceAccess interface {
	VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable
	AssignedOnlyAll() bool
	AssignedOnly(tableID string) bool
	// OwnerColumn names the column, assignee or created_by, that decides
	// which rows are the user's own where they see only those; "" otherwise.
	OwnerColumn(tableID string) string
	// RowConditions lists the link conditions a row of the table must meet,
	// any one of them; none when no rule limits the table.
	RowConditions(tableID string) []model.RowCondition
	// RecordLimits maps each table whose records are limited to the record
	// ids the user may see; rows linking to such a table must point at them.
	RecordLimits() map[string][]string
	// RestrictedFields maps the table's fields the user may not edit to
	// read_only or hidden; editable fields are left out.
	RestrictedFields(tableID string) map[string]string
	// StatusMoves lists the status changes the user may make in the table;
	// limited is false when they may change it freely.
	StatusMoves(tableID string) (moves []model.StatusMove, limited bool)
	CanPerformRowAction(tableID, workspacePerm, tableAction string) bool
	TableHasPermission(tableID, action string) bool
	AppVisible(appID string) bool
	AppLevel(appID string) int
	CanViewAppSubmissions(appID string) bool
}

type WorkspaceRoles interface {
	Resolve(in AccessInput) WorkspaceAccess
}
