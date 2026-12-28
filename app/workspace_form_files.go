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
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const (
	maxFormFileSize = 25 << 20
	maxFormFiles    = 10
	maxFileNameLen  = 255

	pendingFormRoot    = "form-uploads"
	pendingFormFileTTL = 24 * time.Hour
)

// Files uploaded to a form and not yet submitted wait for pendingFormFileTTL.
// The caps bound what they can fill meanwhile.
var (
	maxPendingFormBytesPerUser int64 = 250 << 20
	maxPendingFormBytesPerForm int64 = 2 << 30
)

const maxPendingFormFiles = 500

var formFileExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".svg": true,
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true,
	".ppt": true, ".pptx": true, ".csv": true, ".txt": true, ".rtf": true,
	".zip": true, ".mp4": true, ".mov": true, ".mp3": true, ".wav": true,
}

var errPendingFileMissing = errors.New("pending form file missing")

// Written next to the file, in the same storage, so whichever server takes the
// submission can read it.
type pendingFormFile struct {
	FormID   string `json:"form_id"`
	UserID   string `json:"user_id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MimeType string `json:"mime_type"`
}

// CheckFormUpload answers the form a user may upload files to through its
// link. It is asked before the files are read, so a request that would be
// refused is not made to send them.
func (a *App) CheckFormUpload(ctx context.Context, token string, user *model.User) (*model.WorkspaceFormWithFields, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	form, appErr := a.getFormByToken(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if !a.canSubmitForm(*user, form) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if !formShows(form, isFileField) {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	allowed, err := a.formUploadLimiter().Allow(user.ID, token)
	if err != nil {
		tlog.Errorw("Failed to check form upload rate limit", "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if !allowed {
		return nil, model.NewAppError("link.rate_limited", http.StatusTooManyRequests)
	}

	return form, nil
}

func (a *App) UploadFormFiles(ctx context.Context, form *model.WorkspaceFormWithFields, files []*multipart.FileHeader, user model.User) ([]model.ProjectFileMetadata, *model.AppError) {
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
		tlog.Errorw("Failed to get primary storage", "form_id", form.ID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if appErr := a.checkPendingFormRoom(ctx, storageID, form, user.ID, files); appErr != nil {
		return nil, appErr
	}

	uploaded := make([]model.ProjectFileMetadata, 0, len(files))
	for _, fh := range files {
		file, err := a.savePendingFormFile(ctx, storageID, form, user.ID, fh)
		if err != nil {
			tlog.Errorw("Failed to save a file uploaded to a form",
				"form_id", form.ID,
				"storage_id", storageID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
		}

		uploaded = append(uploaded, file)
	}

	return uploaded, nil
}

func (a *App) checkPendingFormRoom(ctx context.Context, storageID string, form *model.WorkspaceFormWithFields, userID string, files []*multipart.FileHeader) *model.AppError {
	fits, err := a.pendingRoom(ctx, storageID, pendingFormDir(form.ID), userID, files, func(id string) (string, int64, error) {
		pending, err := a.readPendingFormFile(ctx, storageID, form, id)
		if err != nil {
			return "", 0, err
		}

		return pending.UserID, pending.Size, nil
	})
	if err != nil {
		tlog.Errorw("Failed to list a form's pending files", "form_id", form.ID, "error", err)
		return model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if !fits {
		return model.NewAppError("workspace.form_pending_full", http.StatusRequestEntityTooLarge)
	}

	return nil
}

// pendingRoom is whether files fit beside those already waiting in dir, for
// the uploader and for all of them; read gives who sent a waiting file and
// its size.
func (a *App) pendingRoom(ctx context.Context, storageID, dir, userID string, files []*multipart.FileHeader, read func(id string) (string, int64, error)) (bool, error) {
	backend, dirPath, err := a.projectFile(storageID, dir)
	if err != nil {
		return false, err
	}

	waiting, err := backend.ListFiles(ctx, dirPath)
	if err != nil {
		return false, err
	}

	var allBytes, userBytes int64
	var count int
	for _, f := range waiting {
		name := path.Base(f.Path)
		if !strings.HasSuffix(name, ".json") {
			continue
		}

		count++
		uploader, size, err := read(strings.TrimSuffix(name, ".json"))
		if err != nil {
			continue
		}

		allBytes += size
		if uploader == userID {
			userBytes += size
		}
	}

	var adding int64
	for _, fh := range files {
		adding += fh.Size
	}

	return count+len(files) <= maxPendingFormFiles && allBytes+adding <= maxPendingFormBytesPerForm && userBytes+adding <= maxPendingFormBytesPerUser, nil
}

func checkFormFile(fh *multipart.FileHeader) *model.AppError {
	if fh.Size > maxFormFileSize {
		return model.NewAppError("workspace.form_file_too_large", http.StatusRequestEntityTooLarge)
	}

	if !formFileExtensions[strings.ToLower(filepath.Ext(fh.Filename))] {
		return model.NewAppError("workspace.form_file_type_not_allowed", http.StatusBadRequest)
	}

	if utf8.RuneCountInString(fh.Filename) > maxFileNameLen {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	return nil
}

func (a *App) savePendingFormFile(ctx context.Context, storageID string, form *model.WorkspaceFormWithFields, userID string, fh *multipart.FileHeader) (model.ProjectFileMetadata, error) {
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
	if err := a.writeProjectFile(ctx, storageID, pendingFormPath(form, id, filepath.Ext(fh.Filename)), f, fh.Size); err != nil {
		return model.ProjectFileMetadata{}, err
	}

	meta, err := json.Marshal(pendingFormFile{FormID: form.ID, UserID: userID, Name: fh.Filename, Size: fh.Size, MimeType: mimeType})
	if err != nil {
		return model.ProjectFileMetadata{}, err
	}

	if err := a.writeProjectFile(ctx, storageID, pendingFormPath(form, id, ".json"), bytes.NewReader(meta), int64(len(meta))); err != nil {
		return model.ProjectFileMetadata{}, err
	}

	return model.ProjectFileMetadata{ID: id, Name: fh.Filename, Size: fh.Size, Type: mimeType}, nil
}

// A file uploaded by someone else or to another form counts as missing.
func (a *App) pendingFormAttachments(ctx context.Context, storageID string, form *model.WorkspaceFormWithFields, task model.FormTask, field model.WorkspaceFormField, ids []string) ([]model.WorkspaceAttachment, error) {
	attachments := make([]model.WorkspaceAttachment, 0, len(ids))
	for _, id := range ids {
		pending, err := a.readPendingFormFile(ctx, storageID, form, id)
		if err != nil {
			return nil, err
		}

		if pending.FormID != form.ID || pending.UserID != task.CreatedBy {
			return nil, errPendingFileMissing
		}

		attachments = append(attachments, model.WorkspaceAttachment{
			ID:          id,
			WorkspaceID: form.WorkspaceID,
			TableID:     form.TableID,
			FieldID:     field.HeaderID,
			TaskID:      task.ID,
			UserID:      task.CreatedBy,
			Name:        pending.Name,
			Size:        pending.Size,
			MimeType:    pending.MimeType,
			StorageID:   storageID,
			CreatedAt:   task.CreatedAt,
			UpdatedAt:   task.CreatedAt,
		})
	}

	return attachments, nil
}

func (a *App) readPendingFormFile(ctx context.Context, storageID string, form *model.WorkspaceFormWithFields, id string) (*pendingFormFile, error) {
	backend, metaPath, err := a.projectFile(storageID, pendingFormPath(form, id, ".json"))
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

	var pending pendingFormFile
	if err := json.NewDecoder(r).Decode(&pending); err != nil {
		return nil, err
	}

	return &pending, nil
}

// promoteFormFiles moves a submission's files from the pending area to
// their row. When one cannot be moved, those already moved go back, so the
// submission can be sent again.
func (a *App) promoteFormFiles(ctx context.Context, form *model.WorkspaceFormWithFields, files []model.WorkspaceAttachment) error {
	for i, f := range files {
		err := a.moveProjectFile(ctx, f.StorageID, pendingFormPath(form, f.ID, filepath.Ext(f.Name)), attachmentPath(f))
		if err != nil {
			a.demoteFormFiles(ctx, form, files[:i])
			return err
		}
	}

	return nil
}

func (a *App) demoteFormFiles(ctx context.Context, form *model.WorkspaceFormWithFields, files []model.WorkspaceAttachment) {
	for _, f := range files {
		err := a.moveProjectFile(ctx, f.StorageID, attachmentPath(f), pendingFormPath(form, f.ID, filepath.Ext(f.Name)))
		if err != nil {
			tlog.Warnw("Failed to return a form file to its pending area",
				"form_id", form.ID,
				"file_id", f.ID,
				"error", err,
			)
		}
	}
}

func (a *App) dropPendingFormFiles(ctx context.Context, form *model.WorkspaceFormWithFields, files []model.WorkspaceAttachment) {
	for _, f := range files {
		if err := a.removeProjectFile(ctx, f.StorageID, pendingFormPath(form, f.ID, ".json")); err != nil {
			tlog.Warnw("Failed to remove a submitted form file's pending record",
				"form_id", form.ID,
				"file_id", f.ID,
				"error", err,
			)
		}
	}
}

// pendingFileSweeps gives the cleanup job its sweeps of pending form and app
// uploads, each only with its feature flag on; the app sweep also needs the
// licence and the enterprise module.
func (a *App) pendingFileSweeps() []func(context.Context) error {
	var sweeps []func(context.Context) error
	if *a.ConfigStore.Config.FeatureFlags.Forms {
		sweeps = append(sweeps, a.SweepPendingFormFiles)
	}

	if *a.ConfigStore.Config.FeatureFlags.AppBuilder {
		sweeps = append(sweeps, a.sweepLicensedPendingAppFiles)
	}

	return sweeps
}

func (a *App) SweepPendingFormFiles(ctx context.Context) error {
	return a.removePendingFiles(ctx, pendingFormRoot, time.Now().Add(-pendingFormFileTTL))
}

func (a *App) removePendingFormFiles(ctx context.Context, formID string) {
	if err := a.removePendingFiles(ctx, pendingFormDir(formID), time.Time{}); err != nil {
		tlog.Warnw("Failed to remove a deleted form's uploaded files",
			"form_id", formID,
			"error", err,
		)
	}
}

// Each storage is looked through, as the primary one may have changed since the
// files were uploaded.
func (a *App) removePendingFiles(ctx context.Context, dir string, before time.Time) error {
	storageIDs := append([]string{""}, slices.Sorted(maps.Keys(a.FileStorageObjects))...)

	var errs []error
	for _, storageID := range storageIDs {
		backend, path, err := a.projectFile(storageID, dir)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		files, err := backend.ListFiles(ctx, path)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		for _, f := range files {
			if !before.IsZero() && !f.ModTime.Before(before) {
				continue
			}

			if err := backend.RemoveFile(ctx, f.Path); err != nil {
				errs = append(errs, err)
			}
		}
	}

	return errors.Join(errs...)
}

func pendingFormDir(formID string) string {
	return pendingFormRoot + "/" + formID
}

func pendingFormPath(form *model.WorkspaceFormWithFields, id, ext string) string {
	return pendingFormDir(form.ID) + "/" + id + ext
}

func isFileField(f model.WorkspaceFormField) bool {
	return f.FieldType == "file"
}
