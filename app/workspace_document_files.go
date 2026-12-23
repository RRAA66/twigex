// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// projectFiles copies and removes the files of a table's attachments, which
// are kept by workspace, table and row, so a copied row needs files of its own.
// It works inside the amendment's transaction, so the storages' directories
// are read before it starts: reading one then would take a second connection.
type projectFiles struct {
	a    *App
	dirs map[string]string
}

func (p projectFiles) filePath(storageID, subPath string) (string, error) {
	dir, ok := p.dirs[storageID]
	if !ok {
		return "", fmt.Errorf("storage %s not found", storageID)
	}

	return path.Join(dir, "projects", subPath), nil
}

func (p projectFiles) CopyAttachmentFile(ctx context.Context, from, to model.WorkspaceAttachment) error {
	ext := filepath.Ext(from.Name)
	if from.StorageID == "" {
		src := path.Join("data", "projects", from.WorkspaceID, from.TableID, from.TaskID, from.ID+ext)
		dir := path.Join("data", "projects", to.WorkspaceID, to.TableID, to.TaskID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}

		in, err := os.Open(src)
		if err != nil {
			return err
		}

		defer in.Close()
		out, err := os.Create(path.Join(dir, to.ID+ext))
		if err != nil {
			return err
		}

		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}

		return out.Close()
	}

	backend, ok := p.a.FileStorageObjects[from.StorageID]
	if !ok {
		return fmt.Errorf("storage backend %s not available", from.StorageID)
	}

	src, err := p.filePath(from.StorageID, projectFileSubPath(from, ext))
	if err != nil {
		return err
	}

	dst, err := p.filePath(to.StorageID, projectFileSubPath(to, ext))
	if err != nil {
		return err
	}

	reader, err := backend.ReadFile(ctx, src)
	if err != nil {
		return err
	}

	defer reader.Close()

	return backend.WriteFile(ctx, dst, reader, from.Size)
}

func (p projectFiles) RemoveAttachmentFile(ctx context.Context, attachment model.WorkspaceAttachment) {
	ext := filepath.Ext(attachment.Name)
	if attachment.StorageID == "" {
		_ = os.Remove(path.Join("data", "projects", attachment.WorkspaceID, attachment.TableID, attachment.TaskID, attachment.ID+ext))
		return
	}

	backend, ok := p.a.FileStorageObjects[attachment.StorageID]
	if !ok {
		return
	}

	filePath, err := p.filePath(attachment.StorageID, projectFileSubPath(attachment, ext))
	if err != nil {
		return
	}

	if err := backend.RemoveFile(ctx, filePath); err != nil {
		tlog.Warnw("Failed to remove the file of an amendment that was not kept", "attachment_id", attachment.ID, "error", err)
	}
}

func projectFileSubPath(a model.WorkspaceAttachment, ext string) string {
	return a.WorkspaceID + "/" + a.TableID + "/" + a.TaskID + "/" + a.ID + ext
}
