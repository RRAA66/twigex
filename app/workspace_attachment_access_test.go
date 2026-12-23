// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type fakeFieldFileStore struct {
	*fakeAssignedOnlyStore
}

func (f fakeFieldFileStore) GetAttachment(fileID, _ string) (*model.WorkspaceAttachment, error) {
	return f.GetUserAttachment(fileID)
}

func (f fakeFieldFileStore) GetUserAttachment(fileID string) (*model.WorkspaceAttachment, error) {
	return &model.WorkspaceAttachment{ID: fileID, WorkspaceID: "ws-a", TableID: "t-mine", TaskID: "own", FieldID: "fid-" + fileID}, nil
}

func (f fakeFieldFileStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
		"files":  {ID: "fid-files"},
		"secret": {ID: "fid-secret"},
	}}, nil
}

func TestAFileIsRefusedFromAFieldOrTableTheRolesHide(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}

	for _, tc := range []struct {
		name  string
		roles interfaces.WorkspaceRoles
		file  string
		ok    bool
	}{
		{"a shown field", fieldAccessRoles{restricted: map[string]string{"secret": model.FieldAccessHidden}}, "files", true},
		{"a hidden field", fieldAccessRoles{restricted: map[string]string{"secret": model.FieldAccessHidden}}, "secret", false},
		{"a hidden table", onlyTableRoles{table: "t-open"}, "files", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, ws := assignedOnlyApp(nil)
			a.Store.Workspace = fakeFieldFileStore{ws}
			a.WorkspaceRoles = tc.roles

			_, viaWorkspace := a.GetWorkspaceAttachment(context.Background(), tc.file, "ws-a", anna)
			_, viaEditor := a.GetUserWorkspaceAttachment(tc.file, anna)
			for _, appErr := range []*model.AppError{viaWorkspace, viaEditor} {
				if tc.ok && appErr != nil {
					t.Errorf("got %v, want the file", appErr)
				}

				if !tc.ok && (appErr == nil || appErr.Status != http.StatusForbidden) {
					t.Errorf("got %v, want 403", appErr)
				}
			}
		})
	}
}
