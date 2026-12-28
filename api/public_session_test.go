// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/twigex/twigex/app"
	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

type leftoverSessionStore struct {
	store.AuthStore
	expires int64
}

func (s leftoverSessionStore) Get(_ string, v any) error {
	*v.(*model.SessionDetails) = model.SessionDetails{UserID: "u1", Authorized: true, CSRF: "token-csrf", Expires: s.expires}
	return nil
}

func (leftoverSessionStore) GetUserID(*http.Request) (*string, error) {
	id := "u1"
	return &id, nil
}

type sessionUserStore struct {
	store.UserStore
	deactivatedAt int64
}

func (s sessionUserStore) Get(id string) (*model.User, error) {
	return &model.User{ID: id, Role: model.SystemUserRoleId, DeactivatedAt: s.deactivatedAt}, nil
}

var publicGetPaths = []string{
	"/public/forms/token-1",
	"/public/forms/token-1/linked/table-1",
	"/apps/public/token-1",
	"/apps/public/token-1/list/section-1",
	"/apps/public/token-1/linked/table-1",
	"/apps/public/token-1/my-submissions",
	"/apps/public/token-1/my-submissions/session-1",
}

var publicPostPaths = []string{
	"/public/forms/token-1/submit",
	"/public/forms/token-1/files",
	"/apps/public/token-1/submit",
	"/apps/public/token-1/files",
}

func publicRouter(t *testing.T, auth store.AuthStore, users store.UserStore) *mux.Router {
	t.Helper()

	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	cfg := &model.ServerConfig{
		FeatureFlags:   model.FeatureFlags{Forms: model.NewBool(true), AppBuilder: model.NewBool(true)},
		ServerSettings: model.ServerSettings{SiteURL: model.NewString("http://localhost")},
		SqlSettings:    model.SqlSettings{QueryTimeout: model.NewInt(25)},
	}
	a := &app.App{Store: store.Store{Auth: auth, User: users}, ConfigStore: config.ConfigStore{Config: cfg}, WorkspaceRoles: enterpriseRoles{}}
	a.Server.License = rolesLicense()

	root := mux.NewRouter()
	api := &API{app: a, BaseRoutes: &Routes{
		PublicSharedFiles: root.PathPrefix("/public").Subrouter(),
		Apps:              root.PathPrefix("/apps").Subrouter(),
	}}
	api.initPublicForms()
	api.initApps()

	return root
}

func TestPublicFormAndAppRoutesRefuseAGuest(t *testing.T) {
	root := publicRouter(t, noSessionStore{}, sessionUserStore{})

	for _, path := range publicGetPaths {
		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s as a guest: status %d, want 401", path, rec.Code)
		}
	}
}

// A session left behind by an expired login or a deactivated account opens
// no form or app, as it opens nothing else.
func TestPublicFormAndAppRoutesRefuseALeftoverSession(t *testing.T) {
	cases := []struct {
		name  string
		auth  store.AuthStore
		users store.UserStore
	}{
		{"expired", leftoverSessionStore{expires: time.Now().Add(-time.Hour).Unix()}, sessionUserStore{}},
		{"deactivated", leftoverSessionStore{expires: time.Now().Add(time.Hour).Unix()}, sessionUserStore{deactivatedAt: 1}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := publicRouter(t, c.auth, c.users)

			for _, path := range append(publicGetPaths, publicPostPaths...) {
				method := http.MethodGet
				if strings.HasSuffix(path, "/submit") || strings.HasSuffix(path, "/files") {
					method = http.MethodPost
				}

				r := httptest.NewRequest(method, path, strings.NewReader("{}"))
				r.AddCookie(&http.Cookie{Name: model.SessionCookieToken, Value: "session-1"})
				r.Header.Set("X-CSRF-TOKEN", "token-csrf")

				rec := httptest.NewRecorder()
				root.ServeHTTP(rec, r)

				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s %s: status %d, want 401", method, path, rec.Code)
				}
			}
		})
	}
}
