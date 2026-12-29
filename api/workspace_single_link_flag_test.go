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
	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/model"
)

func singleLinkAPI(on bool) *API {
	a := &API{
		app: &app.App{ConfigStore: config.ConfigStore{Config: &model.ServerConfig{
			FeatureFlags: model.FeatureFlags{Forms: model.NewBool(false), AppBuilder: model.NewBool(on), Automations: model.NewBool(false)},
		}}},
		BaseRoutes: &Routes{Workspaces: mux.NewRouter()},
	}
	a.initWorkspaces()

	return a
}

func TestSingleLinkRouteFollowsTheAppBuilderFlag(t *testing.T) {
	if routes := routesUnder(t, singleLinkAPI(false).BaseRoutes.Workspaces, "/single-link"); len(routes) != 0 {
		t.Fatalf("want no single-link route with AppBuilder off, got %v", routes)
	}

	want := "POST /{id}/table/{tid}/field/single-link"
	if routes := routesUnder(t, singleLinkAPI(true).BaseRoutes.Workspaces, "/single-link"); len(routes) != 1 || routes[0] != want {
		t.Fatalf("want %q with AppBuilder on, got %v", want, routes)
	}
}

func TestSingleLinkRouteNeedsTheWorkspaceRolesLicence(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	a := singleLinkAPI(true)

	var h http.Handler
	_ = a.BaseRoutes.Workspaces.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		if path, _ := route.GetPathTemplate(); strings.HasSuffix(path, "/single-link") {
			h = route.GetHandler()
		}

		return nil
	})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ws/table/t1/field/single-link", strings.NewReader(`{}`)))

	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("want 402 without a licence, got %d", rec.Code)
	}
}
