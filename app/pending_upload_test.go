// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/twigex/twigex/internal/filestore"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

// fakeUploadStorageStore reuses the shape already proven out by
// fakePhotoStorageStore/files_move_test.go's disk-move tests, kept local to
// this file so these tests don't depend on another test file's fixtures.
type fakeUploadStorageStore struct {
	store.StorageStore
	primary  *model.Storage
	storages map[string]*model.Storage
}

func (f *fakeUploadStorageStore) GetPrimary() (*model.Storage, error) {
	return f.primary, nil
}

func (f *fakeUploadStorageStore) GetByID(id string) (*model.Storage, error) {
	return f.storages[id], nil
}

// fakeFileHeaders builds real *multipart.FileHeader values from in-memory
// content, the same way parsing an actual upload request would.
func fakeFileHeaders(t *testing.T, name, content string) []*multipart.FileHeader {
	t.Helper()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("files", name)
	if err != nil {
		t.Fatalf("failed to create form file: %v", err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatalf("failed to write form file content: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("failed to close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if err := req.ParseMultipartForm(10 << 20); err != nil {
		t.Fatalf("failed to parse multipart form: %v", err)
	}

	return req.MultipartForm.File["files"]
}

func newUploadTestApp(primary *model.Storage, storages map[string]*model.Storage) *App {
	backends := map[string]filestore.FileBackend{}
	for id := range storages {
		backends[id] = &filestore.LocalFileBackend{}
	}

	return &App{
		Store: store.Store{
			Storage: &fakeUploadStorageStore{primary: primary, storages: storages},
		},
		FileStorageObjects: backends,
	}
}

func TestSavePendingUpload_NoPrimaryStorage_WritesToLocalDisk(t *testing.T) {
	a := newUploadTestApp(nil, nil)
	localDir := filepath.Join(t.TempDir(), "pending")

	files := fakeFileHeaders(t, "doc.pdf", "hello world")
	uploaded, appErr := a.savePendingUpload(context.Background(), "ws1/t1/pending", localDir, files)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	if len(uploaded) != 1 {
		t.Fatalf("expected 1 uploaded file, got %d", len(uploaded))
	}

	fileID := uploaded[0].ID
	content, err := os.ReadFile(filepath.Join(localDir, fileID+".pdf"))
	if err != nil {
		t.Fatalf("expected file on local disk: %v", err)
	}
	if string(content) != "hello world" {
		t.Errorf("got content %q, want %q", content, "hello world")
	}

	sidecar, err := os.ReadFile(filepath.Join(localDir, fileID+".json"))
	if err != nil {
		t.Fatalf("expected sidecar metadata on local disk: %v", err)
	}
	if bytes.Contains(sidecar, []byte("storage_id")) {
		t.Errorf("sidecar should not record a storage_id with no primary storage: %s", sidecar)
	}
}

func TestSavePendingUpload_WithPrimaryStorage_WritesThroughBackend(t *testing.T) {
	storageDir := t.TempDir()
	primary := &model.Storage{ID: "disk-a", Directory: storageDir}
	a := newUploadTestApp(primary, map[string]*model.Storage{"disk-a": primary})
	localDir := filepath.Join(t.TempDir(), "pending")

	files := fakeFileHeaders(t, "photo.png", "fake-png-bytes")
	uploaded, appErr := a.savePendingUpload(context.Background(), "ws1/t1/pending", localDir, files)
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}

	fileID := uploaded[0].ID

	// The file content goes through the backend (storageDir/projects/...), not localDir.
	if _, err := os.Stat(filepath.Join(localDir, fileID+".png")); !os.IsNotExist(err) {
		t.Errorf("file content should not be written to localDir when a primary storage is configured")
	}
	backendPath := filepath.Join(storageDir, "projects", "ws1/t1/pending", fileID+".png")
	content, err := os.ReadFile(backendPath)
	if err != nil {
		t.Fatalf("expected file written through the storage backend: %v", err)
	}
	if string(content) != "fake-png-bytes" {
		t.Errorf("got content %q, want %q", content, "fake-png-bytes")
	}

	// The metadata sidecar always stays on local disk, and records which backend holds the file.
	sidecar, err := os.ReadFile(filepath.Join(localDir, fileID+".json"))
	if err != nil {
		t.Fatalf("expected sidecar metadata on local disk: %v", err)
	}
	if !bytes.Contains(sidecar, []byte(`"storage_id":"disk-a"`)) {
		t.Errorf("expected sidecar to record storage_id disk-a, got %s", sidecar)
	}
}

func TestPromotePendingFile_Local(t *testing.T) {
	a := newUploadTestApp(nil, nil)
	pendingDir := t.TempDir()
	finalDir := filepath.Join(t.TempDir(), "task1")

	if err := os.WriteFile(filepath.Join(pendingDir, "f1.pdf"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pendingDir, "f1.json"),
		[]byte(`{"name":"doc.pdf","size":7,"mime_type":"application/pdf","ext":".pdf"}`), 0600); err != nil {
		t.Fatal(err)
	}

	meta, ok := a.promotePendingFile(context.Background(), pendingDir, "unused", finalDir, "unused", "f1")
	if !ok {
		t.Fatal("expected promotion to succeed")
	}
	if meta.Name != "doc.pdf" || meta.Size != 7 {
		t.Errorf("got meta %+v, want name=doc.pdf size=7", meta)
	}

	if _, err := os.Stat(filepath.Join(pendingDir, "f1.pdf")); !os.IsNotExist(err) {
		t.Error("expected the pending file to be moved away")
	}
	if _, err := os.Stat(filepath.Join(pendingDir, "f1.json")); !os.IsNotExist(err) {
		t.Error("expected the sidecar to be removed")
	}
	if content, err := os.ReadFile(filepath.Join(finalDir, "f1.pdf")); err != nil || string(content) != "content" {
		t.Errorf("expected the file at its final location, got content=%q err=%v", content, err)
	}
}

func TestPromotePendingFile_Backend(t *testing.T) {
	storageDir := t.TempDir()
	storages := map[string]*model.Storage{"disk-a": {ID: "disk-a", Directory: storageDir}}
	a := newUploadTestApp(nil, storages)
	pendingDir := t.TempDir()

	backendPendingPath := filepath.Join(storageDir, "projects", "ws1/t1/pending", "f1.png")
	if err := os.MkdirAll(filepath.Dir(backendPendingPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backendPendingPath, []byte("img-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pendingDir, "f1.json"),
		[]byte(`{"name":"photo.png","size":9,"mime_type":"image/png","ext":".png","storage_id":"disk-a"}`), 0600); err != nil {
		t.Fatal(err)
	}

	meta, ok := a.promotePendingFile(context.Background(), pendingDir, "ws1/t1/pending", "unused", "ws1/t1/task1", "f1")
	if !ok {
		t.Fatal("expected promotion to succeed")
	}
	if meta.StorageID != "disk-a" {
		t.Errorf("got storage id %q, want disk-a", meta.StorageID)
	}

	if _, err := os.Stat(backendPendingPath); !os.IsNotExist(err) {
		t.Error("expected the pending backend file to be moved away")
	}
	finalPath := filepath.Join(storageDir, "projects", "ws1/t1/task1", "f1.png")
	if content, err := os.ReadFile(finalPath); err != nil || string(content) != "img-bytes" {
		t.Errorf("expected the file moved to its final backend location, got content=%q err=%v", content, err)
	}
}

func TestPromotePendingFile_NoSidecarIsNotOk(t *testing.T) {
	a := newUploadTestApp(nil, nil)
	pendingDir := t.TempDir()

	if _, ok := a.promotePendingFile(context.Background(), pendingDir, "unused", t.TempDir(), "unused", "missing"); ok {
		t.Error("expected promotion to fail when no pending file exists")
	}
}
