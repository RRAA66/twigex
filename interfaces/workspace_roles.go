// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package interfaces

import "github.com/twigex/twigex/model"

type AccessInput struct {
	Roles      []model.ProjectWorkspaceRole
	TablePerms []model.TablePermission
	AppPerms   []model.AppPermission
	RowRules   []model.RowRule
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
	CanPerformRowAction(tableID, workspacePerm, tableAction string) bool
	TableHasPermission(tableID, action string) bool
	AppVisible(appID string) bool
	AppLevel(appID string) int
	CanViewAppSubmissions(appID string) bool
}

type WorkspaceRoles interface {
	Resolve(in AccessInput) WorkspaceAccess
}
