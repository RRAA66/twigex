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
	a, _ := fileFieldApp()

	var appErr *model.AppError
	for range 31 {
		_, appErr = a.CheckAppUpload(context.Background(), "tok", testAppUser)
	}

	if appErr == nil || appErr.Status != http.StatusTooManyRequests {
		t.Fatalf("31st upload within a minute: want 429, got %v", appErr)
	}

	if _, appErr = a.CheckAppUpload(context.Background(), "tok", &model.User{ID: "u2"}); appErr != nil {
		t.Fatalf("another user shares the first one's limit: %v", appErr)
	}
}

type fakeAppFileStore struct {
	*fakeAppSubmitStore
	deletedApp string
}

func (f *fakeAppFileStore) GetApp(_ context.Context, appID, workspaceID string) (*model.WorkspaceApp, error) {
	if appID != f.app.ID || workspaceID != f.app.WorkspaceID {
		return nil, nil
	}

	app := *f.app
	return &app, nil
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
	ws := &fakeAppFileStore{fakeAppSubmitStore: &fakeAppSubmitStore{app: app}}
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

func submitFiles(a *App, user *model.User, fields map[string]interface{}) *model.AppError {
	req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{{SectionID: "sec-form", Fields: fields}}}
	_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, user, "1.2.3.4")

	return appErr
}

func TestSubmitPublicAppAttachesUploadedFilesToTheRow(t *testing.T) {
	a, ws := fileFieldApp()
	root := usePrimaryStorage(t, a)

	uploaded := uploadToApp(t, a, testAppUser, "report.pdf", "%PDF-1.4")

	if appErr := submitFiles(a, testAppUser, map[string]interface{}{"docs": uploaded.ID}); appErr != nil {
		t.Fatalf("SubmitPublicApp: %v", appErr)
	}

	if len(ws.attachments) != 1 || ws.attachments[0].FieldID != "fld-docs" || ws.attachments[0].TaskID == "" {
		t.Fatalf("attachments %+v, want one on the row's docs field", ws.attachments)
	}

	if content := readFile(t, filepath.Join(root, attachmentPath(ws.attachments[0]))); content != "%PDF-1.4" {
		t.Errorf("row's file holds %q", content)
	}

	if pending, _ := os.ReadDir(filepath.Join(root, "app-uploads", "app1")); len(pending) != 0 {
		t.Errorf("pending area holds %v, want it empty", pending)
	}
}

func TestSubmitPublicAppRefusesFileIDs(t *testing.T) {
	cases := []struct {
		name   string
		fields func(uploaded string) map[string]interface{}
	}{
		{"outside the pending area", func(string) map[string]interface{} { return map[string]interface{}{"docs": "../../../etc/passwd"} }},
		{"never uploaded", func(string) map[string]interface{} { return map[string]interface{}{"docs": model.NewID()} }},
		{"in two fields", func(id string) map[string]interface{} { return map[string]interface{}{"docs": id, "more": id} }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ws := fileFieldApp()
			usePrimaryStorage(t, a)
			uploaded := uploadToApp(t, a, testAppUser, "report.pdf", "%PDF-1.4")

			appErr := submitFiles(a, testAppUser, tc.fields(uploaded.ID))
			if appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Fatalf("want 400, got %v", appErr)
			}

			if len(ws.rows) != 0 || len(ws.attachments) != 0 {
				t.Errorf("wrote %d rows and %d attachments, want none", len(ws.rows), len(ws.attachments))
			}
		})
	}
}

func TestSubmitPublicAppRefusesAFileSomeoneElseUploaded(t *testing.T) {
	a, ws := fileFieldApp()
	usePrimaryStorage(t, a)

	uploaded := uploadToApp(t, a, &model.User{ID: "u2"}, "report.pdf", "%PDF-1.4")

	appErr := submitFiles(a, testAppUser, map[string]interface{}{"docs": uploaded.ID})
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("want 400, got %v", appErr)
	}

	if len(ws.rows) != 0 {
		t.Errorf("wrote %d rows, want none", len(ws.rows))
	}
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

func TestUploadAppFilesStopsWhenTooMuchIsWaitingToBeSent(t *testing.T) {
	a, _ := fileFieldApp()
	usePrimaryStorage(t, a)

	userCap, appCap := maxPendingFormBytesPerUser, maxPendingFormBytesPerForm
	t.Cleanup(func() { maxPendingFormBytesPerUser, maxPendingFormBytesPerForm = userCap, appCap })
	maxPendingFormBytesPerUser, maxPendingFormBytesPerForm = 20, 30

	app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	upload := func(user *model.User, name, content string) *model.AppError {
		_, appErr := a.UploadAppFiles(context.Background(), app, uploadedFiles(t, "files", map[string]string{name: content}), *user)
		return appErr
	}

	uploadToApp(t, a, testAppUser, "a.txt", "0123456789")

	if appErr := upload(testAppUser, "b.txt", "0123456789A"); appErr == nil || appErr.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("a second file past the uploader's cap: got %v, want 413", appErr)
	}

	other := &model.User{ID: "u2"}
	uploadToApp(t, a, other, "c.txt", "0123456789")

	if appErr := upload(other, "d.txt", "0123456789"); appErr != nil {
		t.Fatalf("another uploader within their own cap: got %v", appErr)
	}

	if appErr := upload(testAppUser, "e.txt", "0"); appErr == nil || appErr.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("past the app's cap: got %v, want 413", appErr)
	}
}

// A file can be sent only through a file field the user sees and may fill in,
// in a section they add rows in.
func TestCheckAppUploadNeedsAFileFieldTheUserMayFill(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(s *model.WorkspaceAppSection)
		roles interfaces.WorkspaceRoles
	}{
		{"no file field", func(s *model.WorkspaceAppSection) { s.Fields = s.Fields[:0] }, nil},
		{"file fields not shown", func(s *model.WorkspaceAppSection) {
			for i := range s.Fields {
				s.Fields[i].Visible = false
			}
		}, nil},
		{"a list section", func(s *model.WorkspaceAppSection) { s.SectionType = "list" }, nil},
		{"rows not added", func(s *model.WorkspaceAppSection) { s.AllowCreate = false }, nil},
		{"no create rights", func(*model.WorkspaceAppSection) {}, stubAppRoles{stubAppAccess{noCreate: true}}},
		{"file fields hidden by the role", func(*model.WorkspaceAppSection) {}, fixedRoles{restrictedFieldsAccess{fields: map[string]string{
			"docs": model.FieldAccessHidden, "more": model.FieldAccessHidden,
		}}}},
		{"file fields read-only for the role", func(*model.WorkspaceAppSection) {}, fixedRoles{restrictedFieldsAccess{fields: map[string]string{
			"docs": model.FieldAccessReadOnly, "more": model.FieldAccessReadOnly,
		}}}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws := fileFieldApp()
			c.edit(&ws.app.Sections[0])
			if c.roles != nil {
				a.WorkspaceRoles = c.roles
			}

			if _, appErr := a.CheckAppUpload(context.Background(), "tok", testAppUser); appErr == nil || appErr.Status != http.StatusBadRequest {
				t.Fatalf("got %v, want 400", appErr)
			}
		})
	}

	a, _ := fileFieldApp()
	if _, appErr := a.CheckAppUpload(context.Background(), "tok", testAppUser); appErr != nil {
		t.Fatalf("a file field the user may fill: got %v", appErr)
	}
}
