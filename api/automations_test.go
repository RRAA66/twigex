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
	"github.com/twigex/twigex/store"
)

func TestEveryAutomationRouteNeedsASession(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	root := mux.NewRouter()
	a := &API{
		app:        &app.App{Store: store.Store{Auth: noSessionStore{}}},
		BaseRoutes: &Routes{Workspaces: root.PathPrefix("/workspaces").Subrouter()},
	}
	a.initAutomations()

	routes := []struct{ method, path string }{
		{http.MethodGet, "/workspaces/w1/automations"},
		{http.MethodPost, "/workspaces/w1/automations"},
		{http.MethodGet, "/workspaces/w1/automations/channels"},
		{http.MethodPost, "/workspaces/w1/automations/test"},
		{http.MethodPost, "/workspaces/w1/automations/check"},
		{http.MethodGet, "/workspaces/w1/automations/a1"},
		{http.MethodPut, "/workspaces/w1/automations/a1"},
		{http.MethodDelete, "/workspaces/w1/automations/a1"},
		{http.MethodPost, "/workspaces/w1/automations/a1/state"},
		{http.MethodGet, "/workspaces/w1/automations/a1/runs"},
		{http.MethodPost, "/workspaces/w1/automations/a1/runs/r1/retry"},
		{http.MethodPost, "/workspaces/w1/automations/a1/take-over"},
		{http.MethodGet, "/workspaces/w1/automations/a1/activity"},
	}

	for _, route := range routes {
		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, strings.NewReader("{}")))

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: status %d, want 401", route.method, route.path, rec.Code)
		}
	}
}
