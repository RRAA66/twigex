// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

type fakeAppUpdateStore struct {
	*fakeAppExportStore
	updated bool
}

func (f *fakeAppUpdateStore) UpdateApp(context.Context, *model.WorkspaceApp) error {
	f.updated = true
	return nil
}

func TestUpdateWorkspaceAppFromAnotherWorkspaceWritesNothing(t *testing.T) {
	ws := &fakeAppUpdateStore{fakeAppExportStore: &fakeAppExportStore{}}
	a := exportAppTestApp(ws.fakeAppExportStore)
	a.Store.Workspace = ws

	_, appErr := a.UpdateWorkspaceApp(context.Background(), "app-in-other-ws", "ws1", model.WorkspaceApp{}, model.User{ID: "u1"})
	if appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404, got %v", appErr)
	}

	if ws.updated {
		t.Error("UpdateApp ran for an app outside the workspace")
	}
}
