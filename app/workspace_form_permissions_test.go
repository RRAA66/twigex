// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
)

// A role holding only the generic create_task/update_task permissions must
// not be able to administer a form — each action needs its own form
// permission, the same shape as App Builder's create_app/update_app/
// delete_app.
func TestFormAdminActionsRequireFormPermissionsNotTaskPermissions(t *testing.T) {
	ws := fakeAccessWorkspaceStore{
		memberRoleName: "has-task-only",
		roles:          []model.ProjectWorkspaceRole{workspaceRole("has-task-only")},
		onlyMember:     accessUser().ID,
	}
	a := accessApp(&ws)
	user := accessUser()
	ctx := context.Background()

	checks := map[string]*model.AppError{}
	_, checks["CreateForm"] = a.CreateForm(ctx, wsID, tbl1, model.WorkspaceForm{}, nil, user)
	_, checks["GetForm"] = a.GetForm(ctx, "form-1", wsID, user)
	_, checks["GetFormsByTable"] = a.GetFormsByTable(ctx, wsID, tbl1, user)
	_, checks["UpdateForm"] = a.UpdateForm(ctx, wsID, model.WorkspaceForm{}, nil, user)
	checks["DeleteForm"] = a.DeleteForm(ctx, wsID, "form-1", user)
	_, checks["GetFormSubmissions"] = a.GetFormSubmissions(ctx, wsID, "form-1", user)

	for name, appErr := range checks {
		if appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("%s for a role with only create_task/update_task: got %v, want 403", name, appErr)
		}
	}
}

func TestFormAdminActionsAllowedWithFormPermissions(t *testing.T) {
	role := model.ProjectWorkspaceRole{
		ID:   "form-admin-id",
		Name: "form-admin",
		Permissions: []string{
			model.PermissionCreateForm,
			model.PermissionUpdateForm,
			model.PermissionDeleteForm,
		},
	}
	ws := &fakeFormPermissionsStore{
		fakeAccessWorkspaceStore: fakeAccessWorkspaceStore{
			memberRoleName: role.Name,
			roles:          []model.ProjectWorkspaceRole{role},
			onlyMember:     accessUser().ID,
		},
		form: &model.WorkspaceFormWithFields{WorkspaceForm: model.WorkspaceForm{ID: "form-1"}},
	}
	a := accessApp(&ws.fakeAccessWorkspaceStore)
	a.Store.Workspace = ws
	a.ConfigStore = config.ConfigStore{
		Config: &model.ServerConfig{SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)}},
	}
	user := accessUser()

	_, appErr := a.GetForm(context.Background(), "form-1", wsID, user)
	if appErr != nil {
		t.Errorf("GetForm for a role with update_form: got %v, want nil", appErr)
	}
}

type fakeFormPermissionsStore struct {
	fakeAccessWorkspaceStore
	form *model.WorkspaceFormWithFields
}

func (f *fakeFormPermissionsStore) GetForm(context.Context, string) (*model.WorkspaceFormWithFields, error) {
	return f.form, nil
}
