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
