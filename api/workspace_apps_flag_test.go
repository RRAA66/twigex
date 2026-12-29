// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"slices"
	"testing"

	"github.com/gorilla/mux"
	"github.com/twigex/twigex/app"
	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
)

func appBuilderConfig(on bool) config.ConfigStore {
	return config.ConfigStore{Config: &model.ServerConfig{
		FeatureFlags: model.FeatureFlags{Forms: model.NewBool(false), AppBuilder: model.NewBool(on), Automations: model.NewBool(false)},
	}}
}

func appRoutes(t *testing.T, appBuilderOn bool) []string {
	t.Helper()

	a := &API{
		app:        &app.App{ConfigStore: appBuilderConfig(appBuilderOn)},
		BaseRoutes: &Routes{Workspaces: mux.NewRouter(), Apps: mux.NewRouter()},
	}
	a.initWorkspaces()
	a.initApps()

	routes := routesUnder(t, a.BaseRoutes.Apps, "/")
	for _, part := range appBuilderRoutePaths {
		routes = append(routes, routesUnder(t, a.BaseRoutes.Workspaces, part)...)
	}
	slices.Sort(routes)

	return slices.Compact(routes)
}

func TestAppRoutesAreNotRegisteredWithAppBuilderOff(t *testing.T) {
	if routes := appRoutes(t, false); len(routes) != 0 {
		t.Fatalf("want no app or role rule routes, got %v", routes)
	}
}

func TestAppRoutesAreRegisteredWithAppBuilderOn(t *testing.T) {
	want := []string{
		"GET /{id}/table/{tid}/link-fields-for-role-editor",
		"GET /{id}/member/role/{rid}/row-rules",
		"PUT /{id}/member/role/{rid}/row-rules",
		"GET /{id}/table/{tid}/fields-for-role-editor",
		"GET /{id}/table/{tid}/statuses-for-role-editor",
		"GET /{id}/member/role/{rid}/status-moves",
		"PUT /{id}/member/role/{rid}/status-moves",
		"GET /{id}/member/role/{rid}/field-permissions",
		"PUT /{id}/member/role/{rid}/field-permissions",
		"GET /{id}/apps/for-role-editor",
		"GET /{id}/member/role/{rid}/app-permissions",
		"PUT /{id}/member/role/{rid}/app-permissions",
		"GET /{id}/apps/all-tables",
		"GET /{id}/apps/table-fields/{tableId}",
		"GET /{id}/apps",
		"POST /{id}/apps",
		"GET /{id}/apps/{appId}",
		"PUT /{id}/apps/{appId}",
		"DELETE /{id}/apps/{appId}",
		"POST /{id}/apps/{appId}/images/{kind}",
		"DELETE /{id}/apps/{appId}/images/{kind}",
		"GET /{id}/apps/{appId}/sessions",
		"GET /{id}/apps/{appId}/sessions/export",
		"GET /{id}/apps/{appId}/sessions/{sessionId}/detail",
		"GET /public/{token}",
		"POST /public/{token}/submit",
		"GET /public/{token}/linked/{tableId}",
		"GET /public/{token}/list/{sectionId}",
		"POST /public/{token}/files",
		"GET /public/{token}/my-submissions",
		"GET /public/{token}/my-submissions/{sessionId}",
	}

	slices.Sort(want)

	if routes := appRoutes(t, true); !slices.Equal(routes, want) {
		t.Fatalf("want %v, got %v", want, routes)
	}
}
