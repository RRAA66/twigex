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
	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/model"
)

type enterpriseRoles struct{}

func (enterpriseRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return nil }

func rolesLicense() *model.License {
	on := true

	return &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{WorkspaceRoles: &on},
	}
}

var appBuilderRoutePaths = []string{
	"/apps", "/app-permissions", "/row-rules", "/field-permissions", "/status-moves",
	"/link-fields-for-role-editor", "/fields-for-role-editor", "/statuses-for-role-editor",
}

// appBuilderHandlers gives the handler of every App Builder route without the
// router's middleware, so each is called as it would be after a session check.
func appBuilderHandlers(t *testing.T, a *app.App) map[string]http.Handler {
	t.Helper()

	api := &API{app: a, BaseRoutes: &Routes{Workspaces: mux.NewRouter(), Apps: mux.NewRouter()}}
	api.initWorkspaces()
	api.initApps()

	handlers := map[string]http.Handler{}
	for _, router := range []*mux.Router{api.BaseRoutes.Workspaces, api.BaseRoutes.Apps} {
		err := router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
			path, _ := route.GetPathTemplate()
			methods, _ := route.GetMethods()
			if len(methods) == 0 || (router == api.BaseRoutes.Workspaces && !isAppBuilderPath(path)) {
				return nil
			}

			handlers[strings.Join(methods, ",")+" "+path] = route.GetHandler()

			return nil
		})
		if err != nil {
			t.Fatalf("walk routes: %v", err)
		}
	}

	return handlers
}

func isAppBuilderPath(path string) bool {
	for _, part := range appBuilderRoutePaths {
		if strings.Contains(path, part) {
			return true
		}
	}

	return false
}

func TestAppBuilderEndpointsNeedTheLicenceAndTheEnterpriseModule(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	for _, tc := range []struct {
		name    string
		license *model.License
		module  interfaces.WorkspaceRoles
		status  int
		id      string
	}{
		{"no licence, no module", nil, nil, http.StatusPaymentRequired, "workspace.roles_license_required"},
		{"module, no licence", nil, enterpriseRoles{}, http.StatusPaymentRequired, "workspace.roles_license_required"},
		{"licence, no module", rolesLicense(), nil, http.StatusNotImplemented, "workspace.roles_enterprise_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app.App{ConfigStore: appBuilderConfig(true), WorkspaceRoles: tc.module}
			a.Server.License = tc.license

			handlers := appBuilderHandlers(t, a)
			if len(handlers) != 31 {
				t.Fatalf("want 31 App Builder routes, got %d", len(handlers))
			}

			for route, h := range handlers {
				method, path, _ := strings.Cut(route, " ")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(strings.Split(method, ",")[0], path, strings.NewReader("[]")))

				if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"id":"`+tc.id+`"`) {
					t.Errorf("%s: got %d %s, want %d %s", route, rec.Code, rec.Body.String(), tc.status, tc.id)
				}
			}
		})
	}
}

func TestAppBuilderEndpointsRunWithTheLicenceAndTheEnterpriseModule(t *testing.T) {
	a := &app.App{WorkspaceRoles: enterpriseRoles{}}
	a.Server.License = rolesLicense()
	api := &API{app: a}

	called := false
	h := api.requireWorkspaceRoles(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusTeapot)
	})

	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if !called || rec.Code != http.StatusTeapot {
		t.Errorf("want the handler run, got called=%v status %d", called, rec.Code)
	}
}
