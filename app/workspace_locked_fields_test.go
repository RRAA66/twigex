// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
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

func TestLockedFieldsCannotBeChangedAroundTheGrid(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}
	a, ws := assignedOnlyApp(nil)
	ws.lockedTasks = map[string]bool{"own": true}
	upload := httptest.NewRequest(http.MethodPost, "/", nil)

	checks := map[string]*model.AppError{}
	checks["delete a file"] = a.DeleteWorkspaceAttachment(context.Background(), "f-own", "ws-a", anna)
	_, checks["upload a file"] = a.UploadWorkspaceFiles("ws-a", "t-mine", "own", "files", "", anna, upload)
	_, checks["assign the task"] = a.AddMemberToTask(context.Background(), "ws-a", "t-mine", "own", "anna", "assignee", anna)

	for action, appErr := range checks {
		if appErr == nil || appErr.ID != "workspace.field_locked" {
			t.Errorf("%s: got %v, want field_locked", action, appErr)
		}
	}
	if len(ws.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", ws.deleted)
	}
}
