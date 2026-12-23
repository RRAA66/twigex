// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const (
	// taskExportDirectRows is how many rows an export has at most to be
	// streamed to the browser at once; a larger one is written to a file in
	// the background.
	taskExportDirectRows = 200_000
	// taskExportRoot holds the files of exports written in the background.
	taskExportRoot = "exports"
	// taskExportAge is how long such a file is kept.
	taskExportAge = 24 * time.Hour
)

// RowCount counts the rows the export writes.
func (e *TaskExport) RowCount(ctx context.Context) (int, error) {
	total := 0
	for _, t := range e.tables {
		n, err := e.a.Store.Workspace.CountTableRowsWhere(ctx, t.table.Name, t.filter)
		if err != nil {
			return 0, err
		}

		total += n
	}

	return total, nil
}

// StartTaskExport readies an export as PrepareTaskExport does, and has one
// of more than taskExportDirectRows rows written in the background. It gives
// the id of that job, or "" for an export small enough to stream at once.
func (a *App) StartTaskExport(ctx context.Context, workspaceIDs []string, user model.User, filters model.FilterPayload, timezone, clock string, labels map[string]string) (string, *model.AppError) {
	return a.startTaskExport(ctx, workspaceIDs, user, filters, timezone, clock, labels, taskExportDirectRows)
}

func (a *App) startTaskExport(ctx context.Context, workspaceIDs []string, user model.User, filters model.FilterPayload, timezone, clock string, labels map[string]string, directRows int) (string, *model.AppError) {
	export, appErr := a.PrepareTaskExport(ctx, workspaceIDs, user, filters, timezone, clock, labels)
	if appErr != nil {
		return "", appErr
	}

	rows, err := export.RowCount(ctx)
	if err != nil {
		tlog.Errorw("Failed to count the rows of a task export", "user_id", user.ID, "error", err)
		return "", model.NewAppError("workspace.tasks_retrieval_failed", http.StatusInternalServerError)
	}

	if rows <= directRows {
		return "", nil
	}

	payload, err := json.Marshal(model.TaskExportPayload{
		UserID: user.ID, WorkspaceIDs: workspaceIDs, Filters: filters,
		Timezone: timezone, Clock: clock, Labels: labels, FileName: export.FileName(),
	})
	if err != nil {
		return "", model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	now := time.Now().Unix()
	job, err := a.Store.Jobs.Create(model.Job{
		ID: model.NewID(), Type: model.JobTypeTaskExport, Status: model.JobStatusPending,
		Payload: payload, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		tlog.Errorw("Failed to queue a task export", "user_id", user.ID, "error", err)
		return "", model.NewAppError("workspace.tasks_retrieval_failed", http.StatusInternalServerError)
	}

	tlog.Infow("Queued a task export", "user_id", user.ID, "job_id", job.ID, "rows", rows)

	return job.ID, nil
}

func taskExportPath(jobID string) string {
	return taskExportRoot + "/" + jobID + ".csv.gz"
}

// taskExportJob writes an export to a gzipped file and tells the user who
// asked for it where to download it. The user's access is checked again as
// it starts.
type taskExportJob struct{ a *App }

func (taskExportJob) Type() string { return model.JobTypeTaskExport }

func (j taskExportJob) Run(ctx context.Context, job *model.Job) error {
	var p model.TaskExportPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return err
	}

	user, err := j.a.Store.User.Get(p.UserID)
	if err != nil {
		return err
	}

	export, appErr := j.a.PrepareTaskExport(ctx, p.WorkspaceIDs, *user, p.Filters, p.Timezone, p.Clock, p.Labels)
	if appErr != nil {
		return fmt.Errorf("%s", appErr.ID)
	}

	file, err := os.CreateTemp("", "task-export-*.csv.gz")
	if err != nil {
		return err
	}

	defer os.Remove(file.Name())
	defer file.Close()

	zipped := gzip.NewWriter(file)
	if err := export.WriteCSV(ctx, zipped, nil); err != nil {
		return err
	}

	if err := zipped.Close(); err != nil {
		return err
	}

	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}

	if err := j.a.writeProjectFile(ctx, "", taskExportPath(job.ID), file, size); err != nil {
		return err
	}

	if j.a.Server.NotificationHub == nil {
		return nil
	}

	return j.a.sendPushNotifications(*user, model.WebsocketEvent{Event: "task_export_ready", App: model.AppProjects,
		Data: map[string]any{"job_id": job.ID, "file_name": p.FileName}})
}

// OpenTaskExport opens the file of an export written in the background for
// the user who asked for it, unzipped, with its name.
func (a *App) OpenTaskExport(ctx context.Context, jobID string, user model.User) (io.ReadCloser, string, *model.AppError) {
	if user.Role != model.SystemAdminRoleId {
		return nil, "", model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	job, err := a.Store.Jobs.Get(jobID)
	if err != nil || job == nil || job.Type != model.JobTypeTaskExport {
		return nil, "", model.NewAppError("file.not_found", http.StatusNotFound)
	}

	var p model.TaskExportPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil || p.UserID != user.ID {
		return nil, "", model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if job.Status != model.JobStatusCompleted {
		return nil, "", model.NewAppError("file.not_found", http.StatusNotFound)
	}

	backend, path, err := a.projectFile("", taskExportPath(job.ID))
	if err != nil {
		return nil, "", model.NewAppError("file.not_found", http.StatusNotFound)
	}

	file, err := backend.ReadFile(ctx, path)
	if err != nil {
		return nil, "", model.NewAppError("file.not_found", http.StatusNotFound)
	}

	unzipped, err := gzip.NewReader(file)
	if err != nil {
		file.Close()
		return nil, "", model.NewAppError("file.not_found", http.StatusNotFound)
	}

	return readCloser{Reader: unzipped, close: func() error { return errors.Join(unzipped.Close(), file.Close()) }}, p.FileName, nil
}

type readCloser struct {
	io.Reader
	close func() error
}

func (r readCloser) Close() error { return r.close() }

// sweepTaskExports removes the files of exports older than taskExportAge.
func (a *App) sweepTaskExports(ctx context.Context) error {
	return a.removePendingFiles(ctx, taskExportRoot, time.Now().Add(-taskExportAge))
}
