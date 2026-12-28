// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/twigex/twigex/model"
)

func pricedOver(price string) model.FilterPayload {
	return model.FilterPayload{FlatFilters: []model.Filter{{Field: price, Operator: model.FilterOpGreater, Value: "0"}}}
}

func TestATesterCannotLearnAHiddenFieldThroughAConditionOrTheTrigger(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	ctx := context.Background()
	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
	byPrice, _ := json.Marshal(model.AutomationFieldChange{Field: s.price, To: []string{"11"}})

	cases := map[string]model.Automation{
		"a condition on the price": {
			Name: "x", ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated, Conditions: pricedOver(s.price),
		},
		"the price as the trigger": {
			Name: "x", ScopeID: s.lines, TriggerType: model.AutomationTriggerFieldChanged, TriggerConfig: byPrice,
		},
	}

	for name, def := range cases {
		def.Actions = []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}}
		got, appErr := s.a.TestAutomation(ctx, s.ws, model.AutomationTest{Automation: def, RowID: s.lineIDs[0]}, s.clerk)
		if appErr == nil || appErr.ID != "automation.field_hidden" || got != nil {
			t.Errorf("%s: %+v %v, want automation.field_hidden and no answer", name, got, appErr)
		}

		if _, appErr := s.a.SaveAutomation(ctx, s.ws, def, s.clerk); appErr == nil || appErr.ID != "automation.field_hidden" {
			t.Errorf("%s: saving gave %v, want automation.field_hidden", name, appErr)
		}

		if _, appErr := s.a.CheckAutomation(ctx, s.ws, def, s.clerk); appErr == nil || appErr.ID != "automation.field_hidden" {
			t.Errorf("%s: checking gave %v, want automation.field_hidden", name, appErr)
		}
	}
}

func TestARunWhoseConditionAMemberCannotSeeIsSkipped(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automationIf(pricedOver(s.price), model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")

	post := s.prepare(auto, s.boss, "{{f:name}}", []string{s.lineIDs[0]})
	if len(post.blocked) != 1 || post.blocked[0].ID != s.clerk.ID {
		t.Fatalf("blocked %v, want the clerk, who cannot see the price the condition tests", post.blocked)
	}

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunSkipped {
		t.Errorf("run %s (%s), want skipped", got.Status, got.Error)
	}

	if n := s.posts(); n != 0 {
		t.Errorf("%d posts, want none", n)
	}
}

func TestATriggerFieldAMemberCannotSeeBlocksThem(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerFieldChanged, model.AutomationFieldChange{Field: s.price, To: []string{"11"}}, "{{f:name}}")

	post := s.prepare(auto, s.boss, "{{f:name}}", []string{s.lineIDs[0]})
	if len(post.blocked) != 1 || post.blocked[0].ID != s.clerk.ID {
		t.Errorf("blocked %v, want the clerk, who cannot see the price that fired it", post.blocked)
	}
}

func TestConditionsOnAFieldHiddenFromTheOwnerLetNoRowThrough(t *testing.T) {
	s := newAutomationScene(t)
	auto := &model.Automation{WorkspaceID: s.ws, ScopeID: s.lines, Conditions: pricedOver(s.price)}

	met, err := s.a.automationConditions(context.Background(), auto, s.clerk, s.tableName(s.lines), s.lineIDs[:1])
	if err == nil || len(met) != 0 {
		t.Errorf("rows %v, error %v: want none and an error, not the condition left out", met, err)
	}
}
