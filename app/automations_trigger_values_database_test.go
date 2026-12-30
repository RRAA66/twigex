// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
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
		_, appErr := saveFieldChange(s, field, to...)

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

func saveFieldChange(s *automationScene, field string, to ...string) (*model.Automation, *model.AppError) {
	s.t.Helper()

	raw, _ := json.Marshal(model.AutomationFieldChange{Field: field, To: to})
	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})

	return s.a.SaveAutomation(context.Background(), s.ws, model.Automation{
		Name: "Lines", ScopeType: model.AutomationScopeTable, ScopeID: s.lines,
		TriggerType: model.AutomationTriggerFieldChanged, TriggerConfig: raw,
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
	}, s.boss)
}

func TestACheckboxOrDateTriggerTakesTheValueAsTypedAndFires(t *testing.T) {
	s := newAutomationScene(t)
	flag := s.field(s.lines, "bool", "", "Flag", nil)
	when := s.field(s.lines, "date", "", "When", nil)
	line := s.lineIDs[0]

	for _, tc := range []struct {
		name  string
		field string
		to    []string
		want  []string
	}{
		{"a ticked box", flag, []string{"true"}, []string{"1"}},
		{"an unticked box", flag, []string{"false"}, []string{"0"}},
		{"a box as stored", flag, []string{"1"}, []string{"1"}},
		{"a day", when, []string{"2027-01-15"}, []string{"2027-01-15T00:00:00Z"}},
		{"a day as stored", when, []string{"2027-01-15T00:00:00Z"}, []string{"2027-01-15T00:00:00Z"}},
		{"a built-in day", "due_date", []string{"2027-01-15"}, []string{"2027-01-15T00:00:00Z"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved, appErr := saveFieldChange(s, tc.field, tc.to...)
			if appErr != nil {
				t.Fatalf("got %v, want it saved", appErr)
			}

			var cfg model.AutomationFieldChange
			if err := json.Unmarshal(saved.TriggerConfig, &cfg); err != nil || !slices.Equal(cfg.To, tc.want) {
				t.Fatalf("saved %s, want %v", saved.TriggerConfig, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		field string
		to    string
	}{
		{"a word for a box", flag, "banana"},
		{"a day in another order", when, "15.01.2027"},
		{"no day", "due_date", "tomorrow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, appErr := saveFieldChange(s, tc.field, tc.to); appErr == nil || appErr.ID != "automation.invalid_trigger_value" {
				t.Fatalf("got %v, want automation.invalid_trigger_value", appErr)
			}
		})
	}

	ticked := s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": flag, "to": []string{"true"}}, "{{f:name}}")
	day := s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": when, "to": []string{"2027-01-15"}}, "{{f:name}}")
	s.pendingEvents()

	s.set(s.boss, s.lines, line, flag, "true")
	if got := s.fired(ticked); !slices.Equal(got, []string{line}) {
		t.Errorf("ticking the box fired %v, want %s", got, line)
	}

	s.set(s.boss, s.lines, line, when, "2027-01-15")
	if got := s.fired(day); !slices.Equal(got, []string{line}) {
		t.Errorf("setting the day fired %v, want %s", got, line)
	}
}
