// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestCheckAppUploadIsRateLimited(t *testing.T) {
	app := &model.WorkspaceApp{ID: "app1", WorkspaceID: "ws1"}
	a := newSubmitAppTestApp(&fakeAppSubmitStore{app: app, appMembers: map[string]int{}}, &fakeAuthCounter{})

	var appErr *model.AppError
	for range 31 {
		_, appErr = a.CheckAppUpload(context.Background(), "tok", testAppUser, "9.9.9.9")
	}

	if appErr == nil || appErr.Status != http.StatusTooManyRequests {
		t.Fatalf("31st upload within a minute: want 429, got %v", appErr)
	}
}
