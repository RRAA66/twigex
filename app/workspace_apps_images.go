// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// An app's cover and logo are stored as workspace files of the app itself,
// under no table, as a form's are of its form.
const appImageTable = "app"

func appImageFieldID(kind string) string {
	return "app_" + kind
}

func (a *App) SetAppImage(ctx context.Context, workspaceID, appID, kind string, image *multipart.FileHeader, user model.User) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.appForImageChange(ctx, workspaceID, appID, kind, user)
	if appErr != nil {
		return nil, appErr
	}

	if image.Size > maxFormImageSize {
		return nil, model.NewAppError("workspace.form_file_too_large", http.StatusRequestEntityTooLarge)
	}

	ext := strings.ToLower(filepath.Ext(image.Filename))
	if formImageTypes[ext] == "" {
		return nil, model.NewAppError("workspace.form_image_type_not_allowed", http.StatusBadRequest)
	}

	f, err := image.Open()
	if err != nil {
		tlog.Errorw("Failed to open an uploaded app image", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	defer f.Close()

	mimeType, err := sniffContentType(f)
	if err != nil {
		tlog.Errorw("Failed to read an uploaded app image", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if mimeType != formImageTypes[ext] {
		return nil, model.NewAppError("workspace.form_image_type_not_allowed", http.StatusBadRequest)
	}

	replaced, appErr := a.appImageAttachment(app, kind)
	if appErr != nil {
		return nil, appErr
	}

	storageID, err := a.primaryStorageID()
	if err != nil {
		tlog.Errorw("Failed to get primary storage", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	now := time.Now().Unix()
	attachment := model.WorkspaceAttachment{
		ID:          model.NewID(),
		WorkspaceID: workspaceID,
		TableID:     appImageTable,
		FieldID:     appImageFieldID(kind),
		TaskID:      appID,
		UserID:      user.ID,
		Name:        kind + ext,
		Size:        image.Size,
		MimeType:    mimeType,
		StorageID:   storageID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := a.writeProjectFile(ctx, storageID, attachmentPath(attachment), f, image.Size); err != nil {
		tlog.Errorw("Failed to write an app image", "app_id", appID, "storage_id", storageID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.SetAppImage(ctx, appID, kind, &attachment, replaced.ID); err != nil {
		a.removeFormImageFile(ctx, attachment)
		tlog.Errorw("Failed to set an app image", "app_id", appID, "kind", kind, "error", err)
		return nil, model.NewAppError("workspace.app_update_failed", http.StatusInternalServerError)
	}

	a.removeFormImageFile(ctx, replaced)

	return a.appImageChanged(ctx, workspaceID, appID)
}

func (a *App) RemoveAppImage(ctx context.Context, workspaceID, appID, kind string, user model.User) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.appForImageChange(ctx, workspaceID, appID, kind, user)
	if appErr != nil {
		return nil, appErr
	}

	replaced, appErr := a.appImageAttachment(app, kind)
	if appErr != nil {
		return nil, appErr
	}

	if err := a.Store.Workspace.SetAppImage(ctx, appID, kind, nil, replaced.ID); err != nil {
		tlog.Errorw("Failed to remove an app image", "app_id", appID, "kind", kind, "error", err)
		return nil, model.NewAppError("workspace.app_update_failed", http.StatusInternalServerError)
	}

	a.removeFormImageFile(ctx, replaced)

	return a.appImageChanged(ctx, workspaceID, appID)
}

// Images change with the app, so whoever may change the app may change them.
func (a *App) appForImageChange(ctx context.Context, workspaceID, appID, kind string, user model.User) (*model.WorkspaceApp, *model.AppError) {
	if kind != model.FormImageCover && kind != model.FormImageLogo {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	app, appErr := a.getAppForWorkspace(ctx, appID, workspaceID)
	if appErr != nil {
		return nil, appErr
	}

	if appErr := a.enforceAppAccess(ctx, app, &user); appErr != nil {
		return nil, appErr
	}

	return app, nil
}

func (a *App) appImageAttachment(app *model.WorkspaceApp, kind string) (model.WorkspaceAttachment, *model.AppError) {
	id := app.Logo
	if kind == model.FormImageCover {
		id = app.CoverImage
	}

	if id == "" {
		return model.WorkspaceAttachment{}, nil
	}

	attachment, err := a.Store.Workspace.GetAttachment(id, app.WorkspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve an app image", "app_id", app.ID, "file_id", id, "error", err)
		return model.WorkspaceAttachment{}, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if attachment == nil || attachment.TaskID != app.ID {
		return model.WorkspaceAttachment{ID: id}, nil
	}

	return *attachment, nil
}

func (a *App) appImageChanged(ctx context.Context, workspaceID, appID string) (*model.WorkspaceApp, *model.AppError) {
	updated, appErr := a.getAppForWorkspace(ctx, appID, workspaceID)
	if appErr != nil {
		return nil, appErr
	}

	if updated.PublicToken != "" {
		a.publishProjectChange(ctx, projectChange{kind: "APP_CONFIG_CHANGED", workspaceID: workspaceID})
	}

	return updated, nil
}

// appOfImage gives the app an attachment is the cover or logo of, if it is
// one.
func (a *App) appOfImage(ctx context.Context, attachment *model.WorkspaceAttachment) (*model.WorkspaceApp, *model.AppError) {
	if attachment.TableID != appImageTable ||
		(attachment.FieldID != appImageFieldID(model.FormImageCover) && attachment.FieldID != appImageFieldID(model.FormImageLogo)) {
		return nil, nil
	}

	app, err := a.Store.Workspace.GetApp(ctx, attachment.TaskID, attachment.WorkspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve the app of an image", "file_id", attachment.ID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if app == nil || (attachment.ID != app.CoverImage && attachment.ID != app.Logo) {
		return nil, nil
	}

	return app, nil
}

// appImages are an app's cover and logo files, removed with the app.
func (a *App) appImages(app *model.WorkspaceApp) []model.WorkspaceAttachment {
	var images []model.WorkspaceAttachment
	for _, kind := range []string{model.FormImageCover, model.FormImageLogo} {
		if image, appErr := a.appImageAttachment(app, kind); appErr == nil && image.TaskID != "" {
			images = append(images, image)
		}
	}

	return images
}
