// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"path/filepath"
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
func (a *App) CheckAppUpload(ctx context.Context, token string, user *model.User, clientIP string) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	if appErr := a.checkSubmitRateLimit(a.appUploadLimiter(), clientIP, token, "Failed to check app upload rate limit"); appErr != nil {
		return nil, appErr
	}

	return app, nil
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
