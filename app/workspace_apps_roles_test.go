// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type stubAppAccess struct {
	openAccess
	noCreate    bool
	hiddenTable string
	ownOnly     string
	noCreateIn  string
}

func (s stubAppAccess) RowScopes(tableID string) []model.RowScope {
	if tableID == s.ownOnly {
		return []model.RowScope{{OwnerColumn: "assignee"}}
	}
	return nil
}

func (s stubAppAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	visible := make([]model.WorkspaceTable, 0, len(tables))
	for _, t := range tables {
		if t.ID != s.hiddenTable {
			visible = append(visible, t)
		}
	}
	return visible
}

func (s stubAppAccess) CanPerformRowAction(tableID, _, action string) bool {
	if action != model.PermissionCreateTask {
		return true
	}
	return !s.noCreate && tableID != s.noCreateIn
}

type stubAppRoles struct{ access stubAppAccess }

func (s stubAppRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return s.access }

type fixedRoles struct{ access interfaces.WorkspaceAccess }

func (f fixedRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return f.access }
