// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

type fakeAppLookStore struct {
	*fakeAppExportStore
	saved *model.WorkspaceApp
}

func (f *fakeAppLookStore) UpdateApp(_ context.Context, app *model.WorkspaceApp) error {
	f.saved = app
	return nil
}

func lookApp() (*App, *fakeAppLookStore) {
	ws := &fakeAppLookStore{fakeAppExportStore: &fakeAppExportStore{app: &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1", AccentColor: "#112233", CoverImage: "f-cover", CoverPosition: 30, Logo: "f-logo",
	}}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	return a, ws
}

// Saving the builder keeps the images, which change only through their own
// calls, and its accent.
func TestUpdateWorkspaceAppKeepsItsImages(t *testing.T) {
	a, ws := lookApp()

	_, appErr := a.UpdateWorkspaceApp(context.Background(), "app1", "ws1",
		model.WorkspaceApp{Name: "Invoice", AccentColor: "#0f766e", CoverImage: "other", Logo: "other"}, model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("update: %+v", appErr)
	}

	if ws.saved.CoverImage != "f-cover" || ws.saved.Logo != "f-logo" || ws.saved.CoverPosition != 30 {
		t.Errorf("saved images = %q %q %d, want the app's own", ws.saved.CoverImage, ws.saved.Logo, ws.saved.CoverPosition)
	}
	if ws.saved.AccentColor != "#0f766e" {
		t.Errorf("accent = %q, want the new one", ws.saved.AccentColor)
	}
}

func TestUpdateWorkspaceAppRefusesAnUnknownLook(t *testing.T) {
	for name, req := range map[string]model.WorkspaceApp{
		"an accent that is not a colour": {AccentColor: "red;background:url(x)"},
		"an unknown field default": {Sections: []model.WorkspaceAppSection{{
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "due", DefaultValue: "tomorrow"}},
		}}},
	} {
		t.Run(name, func(t *testing.T) {
			a, ws := lookApp()

			_, appErr := a.UpdateWorkspaceApp(context.Background(), "app1", "ws1", req, model.User{ID: "u1"})
			if appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Errorf("got %v, want 400", appErr)
			}
			if ws.saved != nil {
				t.Error("saved anyway")
			}
		})
	}
}

// A date field the page hides is given today when it defaults to today.
func TestSubmitPublicApp_GivesAHiddenDateItsDefault(t *testing.T) {
	a, ws := ruleApp(
		model.WorkspaceAppSectionField{HeaderName: "name", Visible: true},
		model.WorkspaceAppSectionField{HeaderName: "invoice_date", Visible: false, FieldType: "date", DefaultValue: model.AppFieldDefaultToday},
		model.WorkspaceAppSectionField{HeaderName: "due", Visible: false, FieldType: "date"},
	)

	if appErr := submitForm(a, map[string]interface{}{"name": "INV-1"}); appErr != nil {
		t.Fatalf("submit: %+v", appErr)
	}

	if got, want := ws.rows[0]["invoice_date"], time.Now().UTC().Format("2006-01-02"); got != want {
		t.Errorf("invoice_date = %v, want today %s", got, want)
	}
	if _, ok := ws.rows[0]["due"]; ok {
		t.Error("a hidden date without a default was filled")
	}
}

// Only who may change the app changes its images, and only its cover or logo.
func TestRemoveAppImageAsksForTheRightToChangeTheApp(t *testing.T) {
	a, ws := lookApp()

	if _, appErr := a.RemoveAppImage(context.Background(), "ws1", "app1", "favicon", model.User{ID: "u1"}); appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Errorf("an unknown image: got %v, want 400", appErr)
	}

	ws.memberRole = noGridRole
	if _, appErr := a.RemoveAppImage(context.Background(), "ws1", "app1", model.FormImageLogo, model.User{ID: "u1"}); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("a member who may not change apps: got %v, want 403", appErr)
	}
}

type fakeHiddenAppStore struct {
	*fakeAppLookStore
	deleted bool
}

func (f *fakeHiddenAppStore) DeleteApp(context.Context, string, string) (bool, error) {
	f.deleted = true
	return true, nil
}

func (f *fakeHiddenAppStore) GetRolesByName([]string, string) ([]model.ProjectWorkspaceRole, error) {
	return []model.ProjectWorkspaceRole{{ID: "r-editor", Name: "editor", Permissions: []string{
		model.PermissionUpdateApp, model.PermissionDeleteApp, model.PermissionViewGrid,
	}}}, nil
}

func (f *fakeHiddenAppStore) SetAppImage(context.Context, string, string, *model.WorkspaceAttachment, string) error {
	f.saved = &model.WorkspaceApp{}
	return nil
}

func (f *fakeHiddenAppStore) GetAttachment(fileID, workspaceID string) (*model.WorkspaceAttachment, error) {
	return &model.WorkspaceAttachment{ID: fileID, WorkspaceID: workspaceID, TableID: appImageTable, TaskID: "app1", FieldID: appImageFieldID(model.FormImageCover)}, nil
}

// An app the role hides is closed to someone who edits apps as it is to
// someone who fills it in: they neither change, delete nor see it.
func TestAnEditorReachesNoAppTheirRoleHides(t *testing.T) {
	a, look := lookApp()
	ws := &fakeHiddenAppStore{fakeAppLookStore: look}
	a.Store.Workspace = ws
	a.WorkspaceRoles = stubAppRoles{stubAppAccess{hidden: true}}
	editor := model.User{ID: "u1"}
	ctx := context.Background()

	checks := map[string]*model.AppError{}
	_, checks["update"] = a.UpdateWorkspaceApp(ctx, "app1", "ws1", model.WorkspaceApp{Name: "Renamed"}, editor)
	checks["delete"] = a.DeleteWorkspaceApp(ctx, "app1", "ws1", editor)
	_, checks["remove an image"] = a.RemoveAppImage(ctx, "ws1", "app1", model.FormImageCover, editor)
	_, checks["set an image"] = a.SetAppImage(ctx, "ws1", "app1", model.FormImageCover, nil, editor)
	_, checks["open the cover"] = a.GetWorkspaceAttachment(ctx, "f-cover", "ws1", editor)

	for name, appErr := range checks {
		if appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("%s: got %v, want 403", name, appErr)
		}
	}

	if ws.saved != nil || ws.deleted {
		t.Errorf("saved %v, deleted %v; want nothing written", ws.saved, ws.deleted)
	}

	a.WorkspaceRoles = stubAppRoles{stubAppAccess{}}
	if _, appErr := a.GetWorkspaceAttachment(ctx, "f-cover", "ws1", editor); appErr != nil {
		t.Errorf("the cover of an app the role opens: %v", appErr)
	}
	if appErr := a.DeleteWorkspaceApp(ctx, "app1", "ws1", editor); appErr != nil || !ws.deleted {
		t.Errorf("deleting an app the role opens: %v, deleted %v", appErr, ws.deleted)
	}
}

func TestAnAppNeedsAName(t *testing.T) {
	for _, name := range []string{"", "   "} {
		a, ws := lookApp()
		_, appErr := a.UpdateWorkspaceApp(context.Background(), "app1", "ws1", model.WorkspaceApp{Name: name}, model.User{ID: "u1"})
		if appErr == nil || appErr.Status != http.StatusBadRequest || appErr.ID != "workspace.app_name_required" || ws.saved != nil {
			t.Errorf("saving the name %q gave %v, saved %v; want workspace.app_name_required and nothing saved", name, appErr, ws.saved != nil)
		}

		created := &fakeAppCreateStore{fakeAppExportStore: &fakeAppExportStore{}}
		a = exportAppTestApp(created.fakeAppExportStore)
		a.Store.Workspace = created
		_, appErr = a.CreateWorkspaceApp(context.Background(), "ws1", model.WorkspaceApp{Name: name}, model.User{ID: "u1"})
		if appErr == nil || appErr.ID != "workspace.app_name_required" || created.created {
			t.Errorf("creating the name %q gave %v; want workspace.app_name_required and no app", name, appErr)
		}
	}
}
