// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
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

type adminSessionStore struct {
	store.AuthStore
}

func (adminSessionStore) GetUserID(*http.Request) (*string, error) {
	id := "u1"
	return &id, nil
}

type adminUserStore struct {
	store.UserStore
}

func (adminUserStore) Get(id string) (*model.User, error) {
	return &model.User{ID: id, Role: model.SystemAdminRoleId}, nil
}

func TestUpdateTaskLinkRefusesABodyItCannotApply(t *testing.T) {
	if err := i18n.Init("../i18n"); err != nil {
		t.Fatalf("i18n: %v", err)
	}

	a := &API{app: &app.App{Store: store.Store{Auth: adminSessionStore{}, User: adminUserStore{}}}}

	router := mux.NewRouter()
	router.HandleFunc("/{id}/table/{tid}/task/{taskid}/update-link", a.updateWorkspaceTaskLink)

	for name, body := range map[string]string{
		"linked_ids on a multi-record link": `{"linked_ids":["r2"],"field":"customer","field_id":"f1"}`,
		"add on a single-select field":      `{"add":["r2"],"single_select":true,"field":"status"}`,
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ws/table/t1/task/r1/update-link", strings.NewReader(body)))

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, rec.Code)
		}
	}
}

// The grid that made a locking status move shows the locks from the answer,
// as it does for a move saved through the task update.
func TestASingleSelectAnswerCarriesTheRowsNewLocks(t *testing.T) {
	option := &model.TaskOrderField{ID: "done", Name: "Done"}

	locked := map[string]interface{}{"status": "done", "locked_fields": []string{"notes"}}
	b, _ := json.Marshal(linkAnswer(option, &locked))
	if got := string(b); !strings.Contains(got, `"locked_fields":["notes"]`) || !strings.Contains(got, `"id":"done"`) {
		t.Errorf("answer = %s, want the option with the row's locks", got)
	}

	unlocked := map[string]interface{}{"status": "done"}
	b, _ = json.Marshal(linkAnswer(option, &unlocked))
	if got := string(b); strings.Contains(got, "locked_fields") {
		t.Errorf("answer = %s, want no locks when the move locked nothing", got)
	}
}
