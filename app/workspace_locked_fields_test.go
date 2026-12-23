// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"slices"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type lockedFieldsAccess struct {
	openAccess
	grantedTable string
}

func (l lockedFieldsAccess) CanPerformRowAction(tableID, _, action string) bool {
	return action == model.PermissionEditLockedFields && tableID == l.grantedTable
}

type lockedFieldsRoles struct{ access lockedFieldsAccess }

func (l lockedFieldsRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess {
	return l.access
}

// Overriding a locked field stays an explicit grant: the workspace-wide
// permission, or a per-table role's entry for that one table.
func TestCanEditLockedFields(t *testing.T) {
	cases := []struct {
		name     string
		perTable bool
		resolver interfaces.WorkspaceRoles
		table    string
		want     bool
	}{
		{"workspace-level role without the permission", false, nil, "t1", false},
		{"per-table role with the entry on this table", true, lockedFieldsRoles{lockedFieldsAccess{grantedTable: "t1"}}, "t1", true},
		{"per-table role with the entry on another table", true, lockedFieldsRoles{lockedFieldsAccess{grantedTable: "t2"}}, "t1", false},
		{"per-table role without the enterprise roles module", true, nil, "t1", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			role := workspaceRole("member")
			if c.perTable {
				role = perTableRole("member")
			}

			a := accessApp(&fakeAccessWorkspaceStore{memberRoleName: "member", roles: []model.ProjectWorkspaceRole{role}})
			if c.resolver != nil {
				a.WorkspaceRoles = c.resolver
			}

			if got := a.canEditLockedFields(model.User{ID: "u1"}, "ws1", c.table); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestTheAdminRoleCanAlwaysEditLockedFields(t *testing.T) {
	admin := *model.MakeDefaultProjectWorkspaceRoles()[model.ProjectWorkspaceAdminRoleID]
	if slices.Contains(admin.Permissions, model.PermissionEditLockedFields) {
		t.Fatal("the admin role's defaults must not change: no edit_locked_fields entry")
	}

	a := accessApp(&fakeAccessWorkspaceStore{memberRoleName: admin.Name, roles: []model.ProjectWorkspaceRole{admin}})
	if !a.canEditLockedFields(model.User{ID: "u1"}, "ws1", "t1") {
		t.Error("want the admin role allowed to edit locked fields")
	}
}
