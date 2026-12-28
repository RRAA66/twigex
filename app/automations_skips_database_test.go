// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestRunsSkippedAsAMemberCannotSeeAlertTheOwnerOnceAndDoNotCountAsFailures(t *testing.T) {
	s := newAutomationScene(t)
	s.a.Store.Auth = &sharedAuth{}
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:"+s.price+"}}")
	if _, err := s.db.Exec(`UPDATE workspace_automations SET failures_in_row = ? WHERE id = ?`, model.AutomationPauseFailures-1, auto.ID); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if run := s.runOnce(auto); run.Status != model.AutomationRunSkipped {
			t.Fatalf("run %s (%s), want skipped as the clerk cannot see the price", run.Status, run.Error)
		}
	}

	if got := s.alerts(s.boss); !slices.Equal(got, []string{model.AutomationAlertSkipped}) {
		t.Errorf("owner alerts %v, want one skipped alert for two skipped runs", got)
	}

	got := s.reload(auto)
	if got.State != model.AutomationStateOn || got.FailuresInRow != model.AutomationPauseFailures-1 {
		t.Errorf("state %s with %d failures in a row, want on and the count untouched", got.State, got.FailuresInRow)
	}

	list, appErr := s.a.ListAutomations(context.Background(), s.ws, "", 0, 10, s.boss)
	if appErr != nil || len(list.Items) != 1 || list.Items[0].Skipped24h != 2 || list.Items[0].Failed24h != 0 {
		t.Errorf("list %+v %v, want 2 skipped and none failed in the last day", list, appErr)
	}
}

func TestADirectMessageSkippingAReceiverWhoCannotSeeTheRowAlertsTheOwner(t *testing.T) {
	s := newAutomationScene(t)
	hidden := s.lineIDs[2]
	s.set(s.boss, s.lines, hidden, "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "Assigned: {{f:name}}")

	if run := s.runOn(auto, []string{hidden}); run.Status != model.AutomationRunDone {
		t.Fatalf("run %s (%s), want done as the viewer got it", run.Status, run.Error)
	}

	if got := s.alerts(s.boss); !slices.Equal(got, []string{model.AutomationAlertSkipped}) {
		t.Errorf("owner alerts %v, want one skipped alert for the clerk left out", got)
	}
}

func TestAConditionOnAFieldHiddenFromTheOwnerSkipsTheRunAndAlertsThem(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automationIf(pricedOver(s.price), model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	if _, err := s.db.Exec(`UPDATE workspace_automations SET owner_id = ? WHERE id = ?`, s.clerk.ID, auto.ID); err != nil {
		t.Fatal(err)
	}

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	runs := s.runs(auto.ID)
	if len(runs) != 1 || runs[0].Status != model.AutomationRunSkipped || runs[0].Error != "field_hidden" {
		t.Fatalf("runs %+v, want one skipped for field_hidden", runs)
	}

	if got := s.alerts(s.clerk); !slices.Equal(got, []string{model.AutomationAlertSkipped}) {
		t.Errorf("owner alerts %v, want one skipped alert", got)
	}
}
