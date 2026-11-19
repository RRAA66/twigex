// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

func TestCheckAppUploadIsRateLimited(t *testing.T) {
	app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, &fakeAuthCounter{})

	var appErr *model.AppError
	for range 31 {
		_, appErr = a.CheckAppUpload(context.Background(), "tok", testAppUser, "9.9.9.9")
	}

	if appErr == nil || appErr.Status != http.StatusTooManyRequests {
		t.Fatalf("31st upload within a minute: want 429, got %v", appErr)
	}
}

type fakeAppFileStore struct {
	*fakeAppSubmitStore
	deletedApp string
}

func (f *fakeAppFileStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	return []model.ProjectWorkspaceRole{{ID: "r-member", Name: "member", Permissions: []string{model.PermissionDeleteApp, model.PermissionViewGrid, model.PermissionCreateTask}}}, nil
}

func (f *fakeAppFileStore) DeleteApp(_ context.Context, appID, workspaceID string) (bool, error) {
	f.deletedApp = appID
	return appID == f.app.ID && workspaceID == f.app.WorkspaceID, nil
}

func fileFieldApp() (*App, *fakeAppFileStore) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{
			{
				ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
				Fields: []model.WorkspaceAppSectionField{
					{HeaderName: "docs", Visible: true, FieldType: "file", WorkspaceFieldID: "fld-docs"},
					{HeaderName: "more", Visible: true, FieldType: "file", WorkspaceFieldID: "fld-more"},
				},
			},
		},
	}
	ws := &fakeAppFileStore{fakeAppSubmitStore: &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}}
	a := newSubmitAppTestApp(ws.fakeAppSubmitStore, &fakeAuthCounter{})
	a.Store.Workspace = ws

	return a, ws
}

func uploadToApp(t *testing.T, a *App, user *model.User, name, content string) model.ProjectFileMetadata {
	t.Helper()

	uploaded, appErr := a.UploadAppFiles(context.Background(), &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}, uploadedFiles(t, "files", map[string]string{name: content}), *user)
	if appErr != nil || len(uploaded) != 1 {
		t.Fatalf("UploadAppFiles: %v, %v", uploaded, appErr)
	}

	return uploaded[0]
}

func TestSweepPendingAppFilesRemovesOnlyOldUploads(t *testing.T) {
	a, _ := fileFieldApp()
	root := usePrimaryStorage(t, a)

	old := uploadToApp(t, a, testAppUser, "old.pdf", "%PDF-1.4 old")
	fresh := uploadToApp(t, a, testAppUser, "fresh.pdf", "%PDF-1.4 fresh")

	dir := filepath.Join(root, "app-uploads", "app1")
	longAgo := time.Now().Add(-25 * time.Hour)
	for _, name := range []string{old.ID + ".pdf", old.ID + ".json"} {
		if err := os.Chtimes(filepath.Join(dir, name), longAgo, longAgo); err != nil {
			t.Fatalf("Chtimes: %v", err)
		}
	}

	if err := a.SweepPendingAppFiles(context.Background()); err != nil {
		t.Fatalf("SweepPendingAppFiles: %v", err)
	}

	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}

	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}

	if want := []string{fresh.ID + ".json", fresh.ID + ".pdf"}; !slices.Equal(names, want) {
		t.Errorf("pending area holds %v, want %v", names, want)
	}
}

func TestTheCleanupJobSweepsPendingAppUploadsOnlyWithTheLicenceAndTheEnterpriseModule(t *testing.T) {
	licensed := &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{WorkspaceRoles: boolPtr(true)},
	}

	for _, tc := range []struct {
		name    string
		license *model.License
		module  interfaces.WorkspaceRoles
		swept   bool
	}{
		{"no licence, no module", nil, nil, false},
		{"licence, no module", licensed, nil, false},
		{"module, no licence", nil, enterpriseRoles{}, false},
		{"licence and module", licensed, enterpriseRoles{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := fileFieldApp()
			root := usePrimaryStorage(t, a)
			a.Server.License = tc.license
			a.WorkspaceRoles = tc.module

			old := uploadToApp(t, a, testAppUser, "old.pdf", "%PDF-1.4 old")
			path := filepath.Join(root, "app-uploads", "app1", old.ID+".pdf")
			longAgo := time.Now().Add(-25 * time.Hour)
			if err := os.Chtimes(path, longAgo, longAgo); err != nil {
				t.Fatalf("Chtimes: %v", err)
			}

			if err := a.sweepLicensedPendingAppFiles(context.Background()); err != nil {
				t.Fatalf("sweepLicensedPendingAppFiles: %v", err)
			}

			if _, err := os.Stat(path); os.IsNotExist(err) != tc.swept {
				t.Errorf("old upload swept: %v, want %v", os.IsNotExist(err), tc.swept)
			}
		})
	}
}

func TestDeleteWorkspaceAppRemovesItsPendingFiles(t *testing.T) {
	a, ws := fileFieldApp()
	ws.workspaceMembers = map[string]bool{testAppUser.ID: true}
	root := useLocalProjectFiles(t, a)

	uploadToApp(t, a, testAppUser, "report.pdf", "%PDF-1.4")

	if appErr := a.DeleteWorkspaceApp(context.Background(), "app1", "ws1", *testAppUser); appErr != nil {
		t.Fatalf("DeleteWorkspaceApp: %v", appErr)
	}

	if ws.deletedApp != "app1" {
		t.Fatalf("deleted %q, want app1", ws.deletedApp)
	}

	if left, _ := os.ReadDir(filepath.Join(root, "app-uploads", "app1")); len(left) != 0 {
		t.Errorf("deleted app's pending area holds %v", left)
	}
}

func TestDeleteWorkspaceAppKeepsFilesWhenNoAppWasDeleted(t *testing.T) {
	a, ws := fileFieldApp()
	ws.workspaceMembers = map[string]bool{testAppUser.ID: true}
	root := useLocalProjectFiles(t, a)

	uploadToApp(t, a, testAppUser, "report.pdf", "%PDF-1.4")
	ws.app.WorkspaceID = "ws2"

	appErr := a.DeleteWorkspaceApp(context.Background(), "app1", "ws1", *testAppUser)
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %v", appErr)
	}

	if left, _ := os.ReadDir(filepath.Join(root, "app-uploads", "app1")); len(left) == 0 {
		t.Error("removed the uploads of an app that was not deleted")
	}
}

func TestDeleteWorkspaceAppRefusesAnIDThatIsNotOne(t *testing.T) {
	a, ws := fileFieldApp()
	ws.workspaceMembers = map[string]bool{testAppUser.ID: true}

	appErr := a.DeleteWorkspaceApp(context.Background(), "../app1", "ws1", *testAppUser)
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", appErr)
	}

	if ws.deletedApp != "" {
		t.Errorf("deleted %q", ws.deletedApp)
	}
}
