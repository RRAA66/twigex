// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// automationCalls are the app calls behind the 13 automation endpoints,
// each as the user would make it on the automation.
func automationCalls(s *automationScene, auto *model.Automation, runID string) map[string]func(ws string, user model.User) *model.AppError {
	ctx := context.Background()
	def := *auto
	def.ID = ""

	return map[string]func(ws string, user model.User) *model.AppError{
		"GET automations": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.ListAutomations(ctx, ws, "", 0, 10, u)
			return appErr
		},
		"POST automations": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.SaveAutomation(ctx, ws, def, u)
			return appErr
		},
		"GET channels": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.AutomationChannels(ctx, ws, "", u)
			return appErr
		},
		"POST test": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.TestAutomation(ctx, ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0]}, u)
			return appErr
		},
		"POST check": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.CheckAutomation(ctx, ws, def, u)
			return appErr
		},
		"GET automation": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.GetAutomation(ctx, ws, auto.ID, u)
			return appErr
		},
		"PUT automation": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.SaveAutomation(ctx, ws, *auto, u)
			return appErr
		},
		"DELETE automation": func(ws string, u model.User) *model.AppError {
			return s.a.DeleteAutomation(ctx, ws, auto.ID, u)
		},
		"POST state": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.SetAutomationState(ctx, ws, auto.ID, model.AutomationStatePaused, u)
			return appErr
		},
		"GET runs": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.ListAutomationRuns(ctx, ws, auto.ID, "", 0, 10, u)
			return appErr
		},
		"POST retry": func(ws string, u model.User) *model.AppError {
			return s.a.RetryAutomationRun(ctx, ws, auto.ID, runID, u)
		},
		"POST take-over": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.TakeOverAutomation(ctx, ws, auto.ID, u)
			return appErr
		},
		"GET activity": func(ws string, u model.User) *model.AppError {
			_, appErr := s.a.ListAutomationActivity(ctx, ws, auto.ID, 0, 10, u)
			return appErr
		},
	}
}

// failedRun records a failed run of the automation and gives its id.
func (s *automationScene) failedRun(auto *model.Automation) string {
	s.t.Helper()

	now := time.Now().Unix()
	run := model.AutomationRun{
		ID: model.NewID(), AutomationID: auto.ID, WorkspaceID: auto.WorkspaceID, AutomationVersion: auto.Version,
		EventID: model.NewID(), RowID: s.lineIDs[0], RowIDs: []string{s.lineIDs[0]}, RowsCount: 1,
		Status: model.AutomationRunFailed, Error: "failed", CreatedAt: now, FinishedAt: now,
	}

	if err := s.a.Store.Automations.AddRun(context.Background(), run); err != nil {
		s.t.Fatal(err)
	}

	return run.ID
}

func TestEveryAutomationCallRefusesAMemberWhoMayNotManageAutomations(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	calls := automationCalls(s, auto, s.failedRun(auto))
	if len(calls) != 13 {
		t.Fatalf("%d calls, want one for each of the 13 endpoints", len(calls))
	}

	for name, call := range calls {
		if appErr := call(s.ws, s.clerk); appErr == nil || appErr.ID != "automation.forbidden" || appErr.Status != http.StatusForbidden {
			t.Errorf("%s by the clerk: %v, want 403 automation.forbidden", name, appErr)
		}
	}

	if got := s.reload(auto); got == nil || got.State != model.AutomationStateOn || got.OwnerID != s.boss.ID {
		t.Errorf("the automation after the clerk's calls: %+v, want it on and the boss's", got)
	}
}

func TestAnAutomationIDOfAnotherWorkspaceIsNotFoundThere(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	other, appErr := s.a.CreateProjectWorkspace(s.boss.ID, "Other", "")
	if appErr != nil {
		t.Fatal(appErr)
	}

	calls := automationCalls(s, auto, s.failedRun(auto))
	for _, name := range []string{"GET automation", "PUT automation", "DELETE automation", "POST state", "GET runs", "POST retry", "POST take-over", "GET activity"} {
		if appErr := calls[name](other.ID, s.boss); appErr == nil || appErr.Status != http.StatusNotFound {
			t.Errorf("%s in another workspace: %v, want 404", name, appErr)
		}
	}

	list, appErr := s.a.ListAutomations(context.Background(), other.ID, "", 0, 10, s.boss)
	if appErr != nil || len(list.Items) != 0 {
		t.Errorf("the other workspace lists %v (%v), want nothing", list, appErr)
	}

	if got := s.reload(auto); got == nil || got.State != model.AutomationStateOn {
		t.Errorf("the automation after calls through another workspace: %+v, want it untouched", got)
	}
}

func TestARunOfAnotherAutomationIsNotRetried(t *testing.T) {
	s := newAutomationScene(t)
	first := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	second := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{link}}")
	run := s.failedRun(second)

	appErr := s.a.RetryAutomationRun(context.Background(), s.ws, first.ID, run, s.boss)
	if appErr == nil || appErr.Status != http.StatusConflict {
		t.Errorf("retrying a run of another automation: %v, want 409", appErr)
	}

	if got := s.runs(second.ID); len(got) != 1 || got[0].Status != model.AutomationRunFailed {
		t.Errorf("the other automation's runs: %+v, want its run still failed and nothing queued", got)
	}
}

func TestATableRowOrChannelOutOfReachIsRefused(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")

	other, appErr := s.a.CreateProjectWorkspace(s.boss.ID, "Other", "")
	if appErr != nil {
		t.Fatal(appErr)
	}

	foreign, appErr := s.a.CreateWorkspaceTable(ctx, other.ID, "Foreign", false, "", s.boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatal(appErr)
	}

	elsewhere := *auto
	elsewhere.ID, elsewhere.ScopeID = "", foreign.ID
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, elsewhere, s.boss); appErr == nil || appErr.ID != "automation.invalid_table" {
		t.Errorf("saving on a table of another workspace: %v, want automation.invalid_table", appErr)
	}

	if _, appErr := s.a.CheckAutomation(ctx, s.ws, elsewhere, s.boss); appErr == nil || appErr.ID != "automation.invalid_table" {
		t.Errorf("checking on a table of another workspace: %v, want automation.invalid_table", appErr)
	}

	test := model.AutomationTest{Automation: elsewhere, RowID: s.lineIDs[0]}
	if _, appErr := s.a.TestAutomation(ctx, s.ws, test, s.boss); appErr == nil || appErr.ID != "automation.invalid_table" {
		t.Errorf("testing on a table of another workspace: %v, want automation.invalid_table", appErr)
	}

	test = model.AutomationTest{Automation: *auto, RowID: s.orderIDs[0]}
	if _, appErr := s.a.TestAutomation(ctx, s.ws, test, s.boss); appErr == nil || appErr.ID != "automation.invalid_row" {
		t.Errorf("testing on a row of another table: %v, want automation.invalid_row", appErr)
	}

	strange := model.NewID()
	if _, err := s.a.Store.Channels.Create(&model.Channel{ID: strange, Type: model.ChannelTypePrivate, DisplayName: "board", Name: "board", CreatedBy: s.clerk.ID}); err != nil {
		t.Fatal(err)
	}

	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: strange, Template: "{{f:name}}"})
	notMember := *auto
	notMember.ID, notMember.Actions = "", []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}}
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, notMember, s.boss); appErr == nil || appErr.ID != "automation.not_channel_member" {
		t.Errorf("saving to a channel the owner is not in: %v, want automation.not_channel_member", appErr)
	}

	test = model.AutomationTest{Automation: notMember, RowID: s.lineIDs[0]}
	if _, appErr := s.a.TestAutomation(ctx, s.ws, test, s.boss); appErr == nil || appErr.ID != "automation.not_channel_member" {
		t.Errorf("testing to a channel the tester is not in: %v, want automation.not_channel_member", appErr)
	}
}

func TestTheOwnerAndStateInTheBodyAreIgnored(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)

	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
	in := model.Automation{
		Name: "Lines", ScopeType: model.AutomationScopeTable, ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated,
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
		OwnerID: s.clerk.ID, State: model.AutomationStateOn, CreatedBy: s.clerk.ID,
	}

	created, appErr := s.a.SaveAutomation(ctx, s.ws, in, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if created.OwnerID != s.boss.ID || created.State != model.AutomationStateDraft || created.CreatedBy != s.boss.ID {
		t.Errorf("created as owner %s, state %s, by %s; want the boss's draft", created.OwnerID, created.State, created.CreatedBy)
	}

	in.ID, in.Version, in.OwnerID = created.ID, created.Version, s.viewer.ID
	updated, appErr := s.a.SaveAutomation(ctx, s.ws, in, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if updated.OwnerID != s.boss.ID || updated.State != model.AutomationStateDraft {
		t.Errorf("updated as owner %s, state %s; want the boss's draft", updated.OwnerID, updated.State)
	}
}

func TestARowNamedLikeAMentionNotifiesNoOne(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.set(s.boss, s.lines, s.lineIDs[0], "name", "<@"+s.clerk.ID+"> @here @all @clerk")
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New: {{f:name}}")

	run := s.runOnce(auto)
	if run.Status != model.AutomationRunDone {
		t.Fatalf("run %s (%s), want done", run.Status, run.Error)
	}

	posts, err := s.a.Store.Posts.GetByIDs(ctx, []string{run.Steps[0].PostID})
	if err != nil || len(posts) != 1 {
		t.Fatalf("the post: %v %v", posts, err)
	}

	got := s.a.resolvePostMentions(posts[0])
	if got.Broadcast || slices.Contains(got.UserIDs, s.clerk.ID) || len(got.UserIDs) > 0 {
		t.Errorf("the message %q mentions %+v, want no one", posts[0].Message, got)
	}
}
