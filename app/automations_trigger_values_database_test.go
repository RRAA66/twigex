// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestAFieldChangeTriggerTakesOnlyValuesOfItsField(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()

	statuses, err := s.a.Store.Workspace.GetStatusOptions(ctx, s.lines)
	if err != nil || len(statuses) == 0 {
		t.Fatalf("statuses %v: %v", statuses, err)
	}

	status := statuses[0]["id"]
	order := s.orderIDs[0]
	gone := s.task(s.orders, "Gone")
	if _, appErr := s.a.DeleteWorkspaceTask(ctx, s.ws, s.orders, gone, s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	save := func(field string, to ...string) *model.AppError {
		raw, _ := json.Marshal(model.AutomationFieldChange{Field: field, To: to})
		post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
		_, appErr := s.a.SaveAutomation(ctx, s.ws, model.Automation{
			Name: "Lines", ScopeType: model.AutomationScopeTable, ScopeID: s.lines,
			TriggerType: model.AutomationTriggerFieldChanged, TriggerConfig: raw,
			Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
		}, s.boss)

		return appErr
	}

	for _, tc := range []struct {
		name  string
		field string
		to    []string
		ok    bool
	}{
		{"a status", "status", []string{status}, true},
		{"an order for the status", "status", []string{order}, false},
		{"an order", s.order, []string{order}, true},
		{"a status for the order", s.order, []string{order, status}, false},
		{"an id of no row", s.order, []string{model.NewID()}, false},
		{"a typed number", s.qty, []string{"5"}, true},
		{"a deleted order", s.order, []string{gone}, false},
		{"a person", "assignee", []string{s.clerk.ID}, true},
		{"a typed name for a person", "assignee", []string{"Clerk Name"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			appErr := save(tc.field, tc.to...)
			if tc.ok && appErr != nil {
				t.Fatalf("got %v, want it saved", appErr)
			}

			if !tc.ok && (appErr == nil || appErr.Status != http.StatusBadRequest || appErr.ID != "automation.invalid_trigger_value") {
				t.Fatalf("got %v, want automation.invalid_trigger_value", appErr)
			}
		})
	}
}
