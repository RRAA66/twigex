// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

func fullName(u model.User) string {
	return strings.TrimSpace(u.Name + " " + u.LastName)
}

// historyOf gives the automation's runs as the viewer reads them in its
// run history, newest first.
func (s *automationScene) historyOf(auto *model.Automation, viewer model.User) []model.AutomationRun {
	s.t.Helper()

	list, appErr := s.a.ListAutomationRuns(context.Background(), s.ws, auto.ID, "", 0, 100, viewer)
	if appErr != nil {
		s.t.Fatalf("list runs: %v", appErr)
	}

	return list.Items
}

func TestARunSkippedForAHiddenFieldNamesTheMemberAndTheFieldAsTheyAreNow(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:"+s.price+"}}")
	s.runOnce(auto)

	saved := s.runs(auto.ID)[0].Steps[0].Reasons
	want := model.AutomationReason{Code: model.AutomationWhyField, UserID: s.clerk.ID, Field: s.price, ChannelID: s.channel}
	if len(saved) != 1 || saved[0] != want {
		t.Fatalf("saved reasons %+v, want %+v with ids only", saved, want)
	}

	if _, err := s.db.Exec(`UPDATE workspace_fields SET field_display_name = 'Unit price' WHERE table_id = ? AND field_name = ?`, s.lines, s.price); err != nil {
		t.Fatal(err)
	}

	got := s.historyOf(auto, s.boss)[0].Steps[0].Reasons
	if len(got) != 1 || got[0].UserName != fullName(s.clerk) || got[0].FieldName != "Unit price" || got[0].ChannelName != "support" {
		t.Errorf("reasons %+v, want the clerk, the field's new name and the channel", got)
	}
}

func TestARunSkippedForAHiddenRowNamesTheMember(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[2]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)

	got := s.historyOf(auto, s.boss)[0]
	if got.Error != "members_blocked:1" || len(got.Steps[0].Reasons) != 1 {
		t.Fatalf("run %s %+v, want one member blocked with a reason", got.Error, got.Steps)
	}

	if r := got.Steps[0].Reasons[0]; r.Code != model.AutomationWhyRow || r.UserName != fullName(s.clerk) {
		t.Errorf("reason %+v, want the clerk cannot see the row", r)
	}
}

func TestRunReasonsNameOnlyWhatTheViewerMaySee(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:"+s.price+"}}")
	s.runOnce(auto)

	got := s.historyOf(auto, s.clerk)[0].Steps[0].Reasons
	if len(got) != 1 || got[0].Code != model.AutomationWhyField || got[0].UserName != "" || got[0].FieldName != "" || got[0].Field != "" {
		t.Errorf("reasons %+v, want the code alone for a manager who cannot see the price", got)
	}

	if _, err := s.db.Exec(`DELETE FROM channel_members WHERE channel_id = ? AND user_id = ?`, s.channel, s.boss.ID); err != nil {
		t.Fatal(err)
	}

	got = s.historyOf(auto, s.boss)[0].Steps[0].Reasons
	if len(got) != 1 || got[0].UserName != "" || got[0].ChannelName != "" || got[0].FieldName == "" {
		t.Errorf("reasons %+v, want no member or channel named to a viewer out of the channel", got)
	}
}

func TestADirectMessageReceiverSkippedNamesWhyOnTheReceiver(t *testing.T) {
	s := newAutomationScene(t)
	hidden := s.lineIDs[2]
	s.set(s.boss, s.lines, hidden, "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "Assigned: {{f:name}}")
	s.runOn(auto, []string{hidden})

	for _, r := range s.historyOf(auto, s.boss)[0].Steps[0].Receivers {
		switch r.UserID {
		case s.clerk.ID:
			if r.Reason == nil || r.Reason.Code != model.AutomationWhyRow || r.Reason.UserName != fullName(s.clerk) {
				t.Errorf("the clerk's reason %+v, want they cannot see the row", r.Reason)
			}
		case s.viewer.ID:
			if r.Reason != nil {
				t.Errorf("the viewer, who got it, has reason %+v", r.Reason)
			}
		}
	}
}

func TestARunWhoseOwnerLostThePermissionNamesIt(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	if _, err := s.db.Exec(`UPDATE workspace_automations SET owner_id = ? WHERE id = ?`, s.clerk.ID, auto.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.db.Exec(`UPDATE workspace_roles SET permissions = REPLACE(permissions, ?, '') WHERE workspace_id = ? AND name = 'clerk'`,
		model.PermissionManageAutomations, s.ws); err != nil {
		t.Fatal(err)
	}

	run := s.runOnce(auto)
	want := model.AutomationReason{Code: model.AutomationWhyOwnerPermission, UserID: s.clerk.ID, Permission: model.PermissionManageAutomations}
	if run.Error != "owner_lost_access" || len(run.Steps) != 1 || fmt.Sprint(run.Steps[0].Reasons) != fmt.Sprint([]model.AutomationReason{want}) {
		t.Errorf("run %s %+v, want owner_lost_access naming the permission", run.Error, run.Steps)
	}
}

func TestARunToAChannelThatBecamePublicNamesTheChannel(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	s.makePublic()
	s.runOnce(auto)

	got := s.historyOf(auto, s.boss)[0]
	if got.Error != "public_fields" || len(got.Steps[0].Reasons) != 1 {
		t.Fatalf("run %s %+v, want public_fields with a reason", got.Error, got.Steps)
	}

	if r := got.Steps[0].Reasons[0]; r.Code != model.AutomationWhyChannelPublic || r.ChannelName != "support" {
		t.Errorf("reason %+v, want the channel named", r)
	}
}
