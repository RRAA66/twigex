// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/twigex/twigex/app"
	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

func TestUploadPublicAppFilesRefusesAGuestBeforeReadingTheFiles(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	a := &API{app: &app.App{Store: store.Store{Auth: noSessionStore{}}}}

	router := mux.NewRouter()
	router.HandleFunc("/public/{token}/files", a.uploadPublicAppFiles)

	body := &readCounter{Reader: strings.NewReader("--x\r\nContent-Disposition: form-data; name=\"files\"; filename=\"a.pdf\"\r\n\r\n%PDF\r\n--x--\r\n")}
	r := httptest.NewRequest(http.MethodPost, "/public/token-1/files", body)
	r.Header.Set("Content-Type", "multipart/form-data; boundary=x")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d, want 401", rec.Code)
	}
	if body.read != 0 {
		t.Errorf("read %d bytes of the body, want none", body.read)
	}
}

func TestPublicAppPostsNeedTheCSRFToken(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	root := mux.NewRouter()
	a := &API{
		app:        &app.App{Store: store.Store{Auth: noSessionStore{}}, ConfigStore: appBuilderConfig(true)},
		BaseRoutes: &Routes{Apps: root.PathPrefix("/apps").Subrouter()},
	}
	a.initApps()

	for _, path := range []string{"/apps/public/token-1/submit", "/apps/public/token-1/files"} {
		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("POST %s without a session: status %d, want 401", path, rec.Code)
		}
	}
}

type csrfSessionStore struct {
	store.AuthStore
}

func (csrfSessionStore) Get(_ string, v any) error {
	v.(*model.SessionDetails).CSRF = "token-csrf"
	return nil
}

func TestPublicAppPostsWithoutTheCSRFTokenAreRefused(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	root := mux.NewRouter()
	a := &API{
		app:        &app.App{Store: store.Store{Auth: csrfSessionStore{}}, ConfigStore: appBuilderConfig(true)},
		BaseRoutes: &Routes{Apps: root.PathPrefix("/apps").Subrouter()},
	}
	a.initApps()

	for _, path := range []string{"/apps/public/token-1/submit", "/apps/public/token-1/files"} {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		r.AddCookie(&http.Cookie{Name: model.SessionCookieToken, Value: "session-1"})

		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, r)

		if rec.Code != http.StatusForbidden {
			t.Errorf("POST %s with a session but no CSRF token: status %d, want 403", path, rec.Code)
		}
	}
}
