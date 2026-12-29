// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
	"github.com/twigex/twigex/store/sqlstore"
)

// automationScene is a realtime scene with a #support channel of the boss
// and the clerk, who sees only the lines of the first order and not their
// price.
type automationScene struct {
	*realtimeScene
	channel string
}

func newAutomationScene(t *testing.T) *automationScene {
	t.Helper()

	return newAutomationSceneOf(t, false)
}

// newAutomationSceneOf is newAutomationScene whose orders, withRollups,
// roll up their lines.
func newAutomationSceneOf(t *testing.T, withRollups bool) *automationScene {
	t.Helper()
	loadTranslations(t)

	s := &automationScene{realtimeScene: newRealtimeScene(t, 2, 2, withRollups)}
	channels, err := sqlstore.NewChannelsRepository(s.db)
	if err != nil {
		t.Fatal(err)
	}

	posts, err := sqlstore.NewPostRepository(s.db)
	if err != nil {
		t.Fatal(err)
	}

	preferences, err := sqlstore.NewPreferencesRepository(s.db)
	if err != nil {
		t.Fatal(err)
	}

	s.a.Store.Channels = channels
	s.a.Store.Posts = posts
	s.a.Store.Preferences = preferences
	s.a.Store.Automations = sqlstore.NewAutomationRepository(s.db)
	s.a.ConfigStore.Config.FeatureFlags.Automations = model.NewBool(true)
	s.a.ConfigStore.Config.ServerSettings.DefaultLocale = model.NewString("en")
	s.a.ConfigStore.Config.ServerSettings.AllowUserLanguageOverride = model.NewBool(false)

	s.channel = model.NewID()
	if _, err := channels.Create(&model.Channel{ID: s.channel, Type: model.ChannelTypePrivate, DisplayName: "support", Name: "support", CreatedBy: s.boss.ID}); err != nil {
		t.Fatal(err)
	}

	s.join(s.boss, s.clerk)
	return s
}

func (s *automationScene) join(users ...model.User) {
	s.t.Helper()

	var members []model.ChannelMember
	for _, u := range users {
		members = append(members, model.ChannelMember{ID: model.NewID(), ChannelID: s.channel, UserID: u.ID, Role: "member"})
	}

	if err := s.a.Store.Channels.CreateOrPromoteMembers(context.Background(), members); err != nil {
		s.t.Fatal(err)
	}
}

func (s *automationScene) automation(trigger string, cfg any, template string) *model.Automation {
	s.t.Helper()

	return s.automationIf(model.FilterPayload{}, trigger, cfg, template)
}

// automationIf saves an automation of the boss on the lines with
// conditions, posting to the scene's channel, and turns it on.
func (s *automationScene) automationIf(conditions model.FilterPayload, trigger string, cfg any, template string) *model.Automation {
	s.t.Helper()

	raw, _ := json.Marshal(cfg)
	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: template})
	saved, appErr := s.a.SaveAutomation(context.Background(), s.ws, model.Automation{
		Name: "Lines", ScopeType: model.AutomationScopeTable, ScopeID: s.lines, TriggerType: trigger, TriggerConfig: raw,
		Conditions: conditions, Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
	}, s.boss)
	if appErr != nil {
		s.t.Fatalf("save automation: %v", appErr)
	}

	if saved, appErr = s.a.SetAutomationState(context.Background(), s.ws, saved.ID, model.AutomationStateOn, s.boss); appErr != nil {
		s.t.Fatalf("turn on: %v", appErr)
	}

	return saved
}

// prepare renders the message an automation posting the template to the
// scene's channel would send for the rows, with who could not read it.
func (s *automationScene) prepare(auto *model.Automation, owner model.User, template string, rowIDs []string) automationDelivery {
	s.t.Helper()

	cfg, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: template})
	action := model.AutomationAction{Type: model.AutomationActionChatPost, Config: cfg}
	deliveries, err := s.a.prepareAutomationAction(context.Background(), auto, owner, action, rowIDs)
	if err != nil {
		s.t.Fatalf("prepare the message: %v", err)
	}

	return deliveries[0]
}

func (s *automationScene) event(rowIDs []string, depth int, origin string) *model.AutomationEvent {
	s.t.Helper()

	ids, _ := json.Marshal(rowIDs)
	id := model.NewID()
	_, err := s.db.Exec(`INSERT INTO workspace_automation_events (id, workspace_id, table_id, kind, row_ids, origin_run_id, depth, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, s.ws, s.lines, model.AutomationEventRowCreated, ids, origin, depth, model.AutomationEventPending, time.Now().Unix())
	if err != nil {
		s.t.Fatal(err)
	}

	e, err := s.a.Store.Automations.GetEvent(context.Background(), id)
	if err != nil {
		s.t.Fatal(err)
	}

	return e
}

func (s *automationScene) runs(automationID string) []model.AutomationRun {
	s.t.Helper()

	list, err := s.a.Store.Automations.ListRuns(context.Background(), automationID, "", 0, 100)
	if err != nil {
		s.t.Fatal(err)
	}

	return list.Items
}

func (s *automationScene) posts() int {
	s.t.Helper()

	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM posts WHERE channel_id = ?`, s.channel).Scan(&n); err != nil {
		s.t.Fatal(err)
	}

	return n
}

func TestASaveOfATaskGivesOneRunEvenWhenItsEventIsDispatchedTwice(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	line := s.task(s.lines, "Fresh line")
	event, err := s.a.Store.Automations.ClaimEvent(ctx, "test")
	if err != nil || event == nil {
		t.Fatalf("claim the event of the save: %v %v", event, err)
	}

	if err := s.a.dispatchAutomationEvent(ctx, event); err != nil {
		t.Fatal(err)
	}

	if err := s.a.dispatchAutomationEvent(ctx, event); err != nil {
		t.Fatal(err)
	}

	runs := s.runs(auto.ID)
	if len(runs) != 1 || runs[0].RowID != line || runs[0].Status != model.AutomationRunQueued {
		t.Fatalf("runs %+v, want one queued run for %s", runs, line)
	}
}

func TestABulkEventQueuesOneSummaryRun(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()

	var ids []string
	for i := range 25 {
		ids = append(ids, s.task(s.lines, fmt.Sprintf("Bulk %02d", i)))
	}

	s.join(s.viewer)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event(ids, 0, "")); err != nil {
		t.Fatal(err)
	}

	runs := s.runs(auto.ID)
	if len(runs) != 1 || runs[0].RowID != model.AutomationBatchRowID || runs[0].RowsCount != 25 {
		t.Fatalf("runs %+v, want one summary run of 25 rows", runs)
	}

	post := s.prepare(auto, s.boss, actionTemplate(auto.Actions[0].Config), runs[0].RowIDs)
	if !strings.HasPrefix(post.message, "25 rows matched") || !strings.Contains(post.message, "Bulk 00, Bulk 01, Bulk 02") || !strings.Contains(post.message, "22 more") {
		t.Errorf("summary %q, want 25 rows with the first three names in order and 22 more", post.message)
	}
}

func TestTheLoopGuardSkipsDeepEventsAndAnAutomationsOwnChain(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	line := s.lineIDs[0]

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{line}, model.AutomationMaxDepth, "")); err != nil {
		t.Fatal(err)
	}

	first := s.event([]string{line}, 0, "")
	if err := s.a.dispatchAutomationEvent(ctx, first); err != nil {
		t.Fatal(err)
	}

	var own string
	for _, run := range s.runs(auto.ID) {
		if run.EventID == first.ID {
			own = run.ID
		}
	}

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{line}, 1, own)); err != nil {
		t.Fatal(err)
	}

	skipped, queued := 0, 0
	for _, run := range s.runs(auto.ID) {
		switch {
		case run.Status == model.AutomationRunSkipped && run.Error == "loop_guard":
			skipped++
		case run.Status == model.AutomationRunQueued:
			queued++
		}
	}

	if skipped != 2 || queued != 1 {
		t.Errorf("skipped %d by the loop guard and queued %d, want 2 and 1", skipped, queued)
	}
}

func TestTheLeakCheckBlocksMembersWhoCannotSeeTheRowOrAField(t *testing.T) {
	s := newAutomationScene(t)
	outsider := createRealUser(t, s.a, "outsider", model.SystemUserRoleId)

	seen, unseen := s.lineIDs[0], s.lineIDs[2]
	cases := []struct {
		name     string
		template string
		row      string
		join     []model.User
		blocked  int
	}{
		{"a row the clerk sees", "{{f:name}}", seen, nil, 0},
		{"a row the clerk does not see", "{{f:name}}", unseen, nil, 1},
		{"a field hidden from the clerk", "{{f:name}} {{f:" + s.price + "}}", seen, nil, 1},
		{"a member out of the workspace", "{{f:name}}", seen, []model.User{outsider}, 1},
	}

	for _, c := range cases {
		s.join(c.join...)
		auto := &model.Automation{Name: "x", WorkspaceID: s.ws, ScopeType: model.AutomationScopeTable, ScopeID: s.lines}
		post := s.prepare(auto, s.boss, c.template, []string{c.row})
		if len(post.blocked) != c.blocked {
			t.Errorf("%s: %d blocked, want %d", c.name, len(post.blocked), c.blocked)
		}
	}
}

func TestARunForARowAMemberCannotSeeIsSkippedAndPostsNothing(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[2]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, time.Now().Unix())
	if err != nil || run == nil {
		t.Fatalf("claim run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	got := s.runs(auto.ID)[0]
	if got.Status != model.AutomationRunSkipped || got.Error != "members_blocked:1" {
		t.Errorf("run %s (%s), want skipped by the leak check", got.Status, got.Error)
	}

	if n := s.posts(); n != 0 {
		t.Errorf("%d posts, want none", n)
	}
}

// failingChannels fails the membership check, as a lost connection would.
type failingChannels struct{ store.ChannelStore }

func (failingChannels) IsMember(string, string) (bool, error) {
	return false, errors.New("connection lost")
}

func TestARunThatFailsOnAPassingErrorIsRetriedWithBackoffThenFails(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	s.a.Store.Channels = failingChannels{s.a.Store.Channels}
	for attempt := 1; attempt <= len(automationBackoff)+1; attempt++ {
		run, err := s.a.Store.Automations.ClaimRun(ctx, time.Now().Add(24*time.Hour).Unix())
		if err != nil || run == nil {
			t.Fatalf("attempt %d: claim %v %v", attempt, run, err)
		}

		before := time.Now()
		s.a.executeAutomationRun(ctx, run)
		got := s.runs(auto.ID)[0]
		if attempt <= len(automationBackoff) {
			wait := time.Unix(got.NextAt, 0).Sub(before)
			if got.Status != model.AutomationRunQueued || got.Attempt != attempt || wait < automationBackoff[attempt-1]-time.Second {
				t.Fatalf("attempt %d: %s, attempt %d, next in %v; want queued again after %v", attempt, got.Status, got.Attempt, wait, automationBackoff[attempt-1])
			}

			continue
		}

		if got.Status != model.AutomationRunFailed || got.Error != "failed" {
			t.Fatalf("after the last attempt: %s (%s), want failed", got.Status, got.Error)
		}
	}
}

func TestARunToAnArchivedChannelFailsAtOnce(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	if err := s.a.Store.Channels.UpdateArchived(ctx, s.channel, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, time.Now().Unix())
	if err != nil || run == nil {
		t.Fatalf("claim run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunFailed || got.Attempt != 1 {
		t.Errorf("run %s on attempt %d, want failed on the first", got.Status, got.Attempt)
	}
}

func TestOnlyMembersWhoMayManageAutomationsManageThem(t *testing.T) {
	s := newAutomationScene(t)

	if _, appErr := s.a.ListAutomations(context.Background(), s.ws, "", 0, 10, s.clerk); appErr == nil || appErr.ID != "automation.forbidden" {
		t.Errorf("clerk without the permission listing automations: %v, want automation.forbidden", appErr)
	}

	if _, appErr := s.a.ListAutomations(context.Background(), s.ws, "", 0, 10, s.boss); appErr != nil {
		t.Errorf("admin listing automations: %v", appErr)
	}

	if _, err := s.db.Exec(`UPDATE workspace_roles SET permissions = CONCAT(permissions, ' manage_automations') WHERE workspace_id = ? AND name = 'clerk'`, s.ws); err != nil {
		t.Fatal(err)
	}

	if _, appErr := s.a.ListAutomations(context.Background(), s.ws, "", 0, 10, s.clerk); appErr != nil {
		t.Errorf("clerk with the permission listing automations: %v", appErr)
	}
}
