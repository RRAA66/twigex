// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/twigex/twigex/model"
)

func (a *API) initAutomations() {
	if !*a.app.ConfigStore.Config.FeatureFlags.Automations {
		return
	}

	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations", a.listAutomations).Methods("GET")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations", a.saveAutomation).Methods("POST")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/channels", a.automationChannels).Methods("GET")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/test", a.testAutomation).Methods("POST")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/check", a.checkAutomation).Methods("POST")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}", a.getAutomation).Methods("GET")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}", a.saveAutomation).Methods("PUT")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}", a.deleteAutomation).Methods("DELETE")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}/state", a.setAutomationState).Methods("POST")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}/runs", a.listAutomationRuns).Methods("GET")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}/runs/{rid}/retry", a.retryAutomationRun).Methods("POST")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}/take-over", a.takeOverAutomation).Methods("POST")
	a.BaseRoutes.Workspaces.HandleFunc("/{id}/automations/{aid}/activity", a.listAutomationActivity).Methods("GET")
}

func pageFromQuery(r *http.Request) (int, int) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	return offset, limit
}

func (a *API) listAutomations(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	offset, limit := pageFromQuery(r)
	list, appErr := a.app.ListAutomations(r.Context(), mux.Vars(r)["id"], r.URL.Query().Get("table"), offset, limit, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, list)
}

func (a *API) getAutomation(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	params := mux.Vars(r)
	found, appErr := a.app.GetAutomation(r.Context(), params["id"], params["aid"], *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, found)
}

func (a *API) saveAutomation(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	var in model.Automation
	if !decodeBody(w, r, &in) {
		return
	}

	params := mux.Vars(r)
	in.ID = params["aid"]
	saved, appErr := a.app.SaveAutomation(r.Context(), params["id"], in, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, saved)
}

func (a *API) checkAutomation(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	var in model.Automation
	if !decodeBody(w, r, &in) {
		return
	}

	warnings, appErr := a.app.CheckAutomation(r.Context(), mux.Vars(r)["id"], in, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{"warnings": warnings})
}

func (a *API) setAutomationState(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	var in struct {
		State string `json:"state"`
	}

	if !decodeBody(w, r, &in) {
		return
	}

	params := mux.Vars(r)
	saved, appErr := a.app.SetAutomationState(r.Context(), params["id"], params["aid"], in.State, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, saved)
}

func (a *API) deleteAutomation(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	params := mux.Vars(r)
	if appErr := a.app.DeleteAutomation(r.Context(), params["id"], params["aid"], *user); appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listAutomationRuns(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	params := mux.Vars(r)
	offset, limit := pageFromQuery(r)
	list, appErr := a.app.ListAutomationRuns(r.Context(), params["id"], params["aid"], r.URL.Query().Get("status"), offset, limit, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, list)
}

func (a *API) automationChannels(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	channels, appErr := a.app.AutomationChannels(r.Context(), mux.Vars(r)["id"], r.URL.Query().Get("q"), *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, channels)
}

func (a *API) testAutomation(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	var in model.AutomationTest
	if !decodeBody(w, r, &in) {
		return
	}

	result, appErr := a.app.TestAutomation(r.Context(), mux.Vars(r)["id"], in, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, result)
}

func (a *API) retryAutomationRun(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	params := mux.Vars(r)
	if appErr := a.app.RetryAutomationRun(r.Context(), params["id"], params["aid"], params["rid"], *user); appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *API) takeOverAutomation(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	params := mux.Vars(r)
	saved, appErr := a.app.TakeOverAutomation(r.Context(), params["id"], params["aid"], *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, saved)
}

func (a *API) listAutomationActivity(w http.ResponseWriter, r *http.Request) {
	user, appErr := a.app.GetCurrentUser(r)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	params := mux.Vars(r)
	offset, limit := pageFromQuery(r)
	list, appErr := a.app.ListAutomationActivity(r.Context(), params["id"], params["aid"], offset, limit, *user)
	if appErr != nil {
		respondAppError(w, r, appErr)
		return
	}

	respondJSON(w, http.StatusOK, list)
}
