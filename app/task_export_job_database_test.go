// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

// An export too large to stream is written by a job to a file that holds
// what streaming it gives, which only the admin who asked for it may
// download, and which is removed a day later.
func TestALargeTaskExportIsWrittenInTheBackgroundForItsAdmin(t *testing.T) {
	t.Chdir(t.TempDir())
	s := newRealtimeScene(t, 3, 2, false)
	s.a.Store.Jobs = sqlstore.NewJobsRepository(s.db)
	ctx := context.Background()

	if jobID, appErr := s.a.startTaskExport(ctx, []string{s.ws}, s.boss, model.FilterPayload{}, "UTC", "24h", nil, 9); appErr != nil || jobID != "" {
		t.Fatalf("an export of 9 rows queued job %q (%v), want it streamed", jobID, appErr)
	}

	jobID, appErr := s.a.startTaskExport(ctx, []string{s.ws}, s.boss, model.FilterPayload{}, "UTC", "24h", nil, 8)
	if appErr != nil || jobID == "" {
		t.Fatalf("an export of 9 rows over a limit of 8 queued no job (%v)", appErr)
	}

	if _, appErr := s.a.StartTaskExport(ctx, []string{s.ws}, s.clerk, model.FilterPayload{}, "UTC", "24h", nil); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("a member started an export (%v)", appErr)
	}

	job, err := s.a.Store.Jobs.Get(jobID)
	if err != nil {
		t.Fatal(err)
	}

	if err := (taskExportJob{s.a}).Run(ctx, job); err != nil {
		t.Fatalf("run: %v", err)
	}

	if err := s.a.Store.Jobs.UpdateStatus(jobID, model.JobStatusCompleted, ""); err != nil {
		t.Fatal(err)
	}

	export, appErr := s.a.PrepareTaskExport(ctx, []string{s.ws}, s.boss, model.FilterPayload{}, "UTC", "24h", nil)
	if appErr != nil {
		t.Fatal(appErr)
	}

	var streamed bytes.Buffer
	if err := export.WriteCSV(ctx, &streamed, nil); err != nil {
		t.Fatal(err)
	}

	file, name, appErr := s.a.OpenTaskExport(ctx, jobID, s.boss)
	if appErr != nil {
		t.Fatalf("open: %v", appErr)
	}

	written, err := io.ReadAll(file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(written, streamed.Bytes()) {
		t.Errorf("the job's file holds %d bytes unlike the %d streamed:\n%s\nwant\n%s", len(written), streamed.Len(), written, streamed.Bytes())
	}

	if name != export.FileName() {
		t.Errorf("file name %q, want %q", name, export.FileName())
	}

	other := createRealUser(t, s.a, "other-admin", model.SystemAdminRoleId)
	for _, user := range []model.User{other, s.clerk} {
		if _, _, appErr := s.a.OpenTaskExport(ctx, jobID, user); appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("%s opened the export (%v), want 403", user.Username, appErr)
		}
	}

	path := filepath.Join("data", "projects", taskExportPath(jobID))
	if err := s.a.sweepTaskExports(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a new export's file was swept: %v", err)
	}

	old := time.Now().Add(-taskExportAge - time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	if err := s.a.sweepTaskExports(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a day-old export's file is still there (%v)", err)
	}
}
