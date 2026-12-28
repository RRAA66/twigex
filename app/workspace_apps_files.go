// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const pendingAppRoot = "app-uploads"

// Written next to the file, in the same storage, so whichever server takes the
// submission can read it.
type pendingAppFile struct {
	AppID    string `json:"app_id"`
	UserID   string `json:"user_id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MimeType string `json:"mime_type"`
}

// CheckAppUpload answers the app a user may upload files to through its
// link. It is asked before the files are read, so a request that would be
// refused is not made to send them.
func (a *App) CheckAppUpload(ctx context.Context, token string, user *model.User) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	if !a.appTakesFiles(ctx, *user, app) {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if appErr := a.checkSubmitRateLimit(a.appUploadLimiter(), user.ID, token, "Failed to check app upload rate limit"); appErr != nil {
		return nil, appErr
	}

	return app, nil
}

// appTakesFiles is whether a section the user adds rows in shows them a file
// field they may fill in.
func (a *App) appTakesFiles(ctx context.Context, user model.User, app *model.WorkspaceApp) bool {
	sections, _ := a.sectionsForUser(ctx, &user, app, app.Sections)
	for _, s := range sections {
		if s.SectionType == "list" || !s.AllowCreate {
			continue
		}

		takesFile := slices.ContainsFunc(s.Fields, func(f model.WorkspaceAppSectionField) bool {
			return f.FieldType == "file" && f.Visible && !f.ReadOnly
		})
		if takesFile {
			return true
		}
	}

	return false
}

func (a *App) UploadAppFiles(ctx context.Context, app *model.WorkspaceApp, files []*multipart.FileHeader, user model.User) ([]model.ProjectFileMetadata, *model.AppError) {
	if len(files) == 0 || len(files) > maxFormFiles {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	for _, fh := range files {
		if appErr := checkFormFile(fh); appErr != nil {
			return nil, appErr
		}
	}

	storageID, err := a.primaryStorageID()
	if err != nil {
		tlog.Errorw("Failed to get primary storage", "app_id", app.ID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if appErr := a.checkPendingAppRoom(ctx, storageID, app.ID, user.ID, files); appErr != nil {
		return nil, appErr
	}

	uploaded := make([]model.ProjectFileMetadata, 0, len(files))
	for _, fh := range files {
		file, err := a.savePendingAppFile(ctx, storageID, app.ID, user.ID, fh)
		if err != nil {
			tlog.Errorw("Failed to save a file uploaded to an app",
				"app_id", app.ID,
				"storage_id", storageID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
		}

		uploaded = append(uploaded, file)
	}

	return uploaded, nil
}

// checkPendingAppRoom holds an app's files waiting to be submitted to the
// caps a form's are held to.
func (a *App) checkPendingAppRoom(ctx context.Context, storageID, appID, userID string, files []*multipart.FileHeader) *model.AppError {
	fits, err := a.pendingRoom(ctx, storageID, pendingAppDir(appID), userID, files, func(id string) (string, int64, error) {
		pending, err := a.readPendingAppFile(ctx, storageID, appID, id)
		if err != nil {
			return "", 0, err
		}

		return pending.UserID, pending.Size, nil
	})
	if err != nil {
		tlog.Errorw("Failed to list an app's pending files", "app_id", appID, "error", err)
		return model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if !fits {
		return model.NewAppError("workspace.app_pending_full", http.StatusRequestEntityTooLarge)
	}

	return nil
}

func (a *App) savePendingAppFile(ctx context.Context, storageID, appID, userID string, fh *multipart.FileHeader) (model.ProjectFileMetadata, error) {
	f, err := fh.Open()
	if err != nil {
		return model.ProjectFileMetadata{}, err
	}

	defer f.Close()

	mimeType, err := sniffContentType(f)
	if err != nil {
		return model.ProjectFileMetadata{}, err
	}

	id := model.NewID()
	if err := a.writeProjectFile(ctx, storageID, pendingAppPath(appID, id, filepath.Ext(fh.Filename)), f, fh.Size); err != nil {
		return model.ProjectFileMetadata{}, err
	}

	meta, err := json.Marshal(pendingAppFile{AppID: appID, UserID: userID, Name: fh.Filename, Size: fh.Size, MimeType: mimeType})
	if err != nil {
		return model.ProjectFileMetadata{}, err
	}

	if err := a.writeProjectFile(ctx, storageID, pendingAppPath(appID, id, ".json"), bytes.NewReader(meta), int64(len(meta))); err != nil {
		return model.ProjectFileMetadata{}, err
	}

	return model.ProjectFileMetadata{ID: id, Name: fh.Filename, Size: fh.Size, Type: mimeType}, nil
}

// appRowFiles reads the files a row's file fields name. One upload can be
// sent once in a submission, as the first row would take it from the rest.
func (a *App) appRowFiles(ctx context.Context, storageID, appID, userID string, fields map[string]interface{}, fileFieldIDs map[string]string, sent map[string]bool) ([]model.WorkspaceAttachment, *model.AppError) {
	var files []model.WorkspaceAttachment
	for _, name := range slices.Sorted(maps.Keys(fileFieldIDs)) {
		ids, ok := formFileIDs(fields[name])
		if !ok {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}

		for _, id := range ids {
			if sent[id] {
				return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
			}

			sent[id] = true
		}

		attachments, err := a.pendingAppAttachments(ctx, storageID, appID, userID, ids)
		if errors.Is(err, errPendingFileMissing) {
			return nil, model.NewAppError("workspace.form_file_missing", http.StatusBadRequest)
		}

		if err != nil {
			tlog.Errorw("Failed to read an app's uploaded files",
				"app_id", appID,
				"storage_id", storageID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
		}

		for i := range attachments {
			attachments[i].FieldID = fileFieldIDs[name]
		}

		files = append(files, attachments...)
	}

	return files, nil
}

// A file uploaded by someone else or to another app counts as missing. The
// ids were checked with validLinkID, so none can step out of the app's
// directory.
func (a *App) pendingAppAttachments(ctx context.Context, storageID, appID, userID string, ids []string) ([]model.WorkspaceAttachment, error) {
	attachments := make([]model.WorkspaceAttachment, 0, len(ids))
	for _, id := range ids {
		pending, err := a.readPendingAppFile(ctx, storageID, appID, id)
		if err != nil {
			return nil, err
		}

		if pending.AppID != appID || pending.UserID != userID {
			return nil, errPendingFileMissing
		}

		attachments = append(attachments, model.WorkspaceAttachment{
			ID:        id,
			UserID:    userID,
			Name:      pending.Name,
			Size:      pending.Size,
			MimeType:  pending.MimeType,
			StorageID: storageID,
		})
	}

	return attachments, nil
}

func (a *App) readPendingAppFile(ctx context.Context, storageID, appID, id string) (*pendingAppFile, error) {
	backend, metaPath, err := a.projectFile(storageID, pendingAppPath(appID, id, ".json"))
	if err != nil {
		return nil, err
	}

	exists, err := backend.FileExists(ctx, metaPath)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errPendingFileMissing
	}

	r, err := backend.ReadFile(ctx, metaPath)
	if err != nil {
		return nil, err
	}

	defer r.Close()

	var pending pendingAppFile
	if err := json.NewDecoder(r).Decode(&pending); err != nil {
		return nil, err
	}

	return &pending, nil
}

// promoteAppFiles moves a submission's files from the pending area to their
// rows. When one cannot be moved, those already moved go back, so the
// submission can be sent again.
func (a *App) promoteAppFiles(ctx context.Context, appID string, files []model.WorkspaceAttachment) error {
	for i, f := range files {
		if err := a.moveProjectFile(ctx, f.StorageID, pendingAppPath(appID, f.ID, filepath.Ext(f.Name)), attachmentPath(f)); err != nil {
			a.demoteAppFiles(ctx, appID, files[:i])
			return err
		}
	}

	return nil
}

func (a *App) demoteAppFiles(ctx context.Context, appID string, files []model.WorkspaceAttachment) {
	for _, f := range files {
		if err := a.moveProjectFile(ctx, f.StorageID, attachmentPath(f), pendingAppPath(appID, f.ID, filepath.Ext(f.Name))); err != nil {
			tlog.Warnw("Failed to return an app file to its pending area",
				"app_id", appID,
				"file_id", f.ID,
				"error", err,
			)
		}
	}
}

func (a *App) dropPendingAppFiles(ctx context.Context, appID string, files []model.WorkspaceAttachment) {
	for _, f := range files {
		if err := a.removeProjectFile(ctx, f.StorageID, pendingAppPath(appID, f.ID, ".json")); err != nil {
			tlog.Warnw("Failed to remove a submitted app file's pending record",
				"app_id", appID,
				"file_id", f.ID,
				"error", err,
			)
		}
	}
}

// SweepPendingAppFiles removes the files uploaded to apps and not submitted
// within a day, as is done for forms.
func (a *App) SweepPendingAppFiles(ctx context.Context) error {
	return a.removePendingFiles(ctx, pendingAppRoot, time.Now().Add(-pendingFormFileTTL))
}

// sweepLicensedPendingAppFiles sweeps only while App Builder is available. The
// licence can be added or lapse while the server runs, so it is checked on
// each run rather than when the job is set up.
func (a *App) sweepLicensedPendingAppFiles(ctx context.Context) error {
	if a.RequireWorkspaceRoles() != nil {
		return nil
	}

	return a.SweepPendingAppFiles(ctx)
}

func (a *App) removePendingAppFiles(ctx context.Context, appID string) {
	if err := a.removePendingFiles(ctx, pendingAppDir(appID), time.Time{}); err != nil {
		tlog.Warnw("Failed to remove a deleted app's uploaded files",
			"app_id", appID,
			"error", err,
		)
	}
}

func pendingAppDir(appID string) string {
	return pendingAppRoot + "/" + appID
}

func pendingAppPath(appID, id, ext string) string {
	return pendingAppDir(appID) + "/" + id + ext
}
