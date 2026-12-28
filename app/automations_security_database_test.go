// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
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

func TestAFieldHiddenFromTheEditorIsHiddenFromThemAndFromTheOwnerOnlyWhenTheyDiffer(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	ctx := context.Background()
	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
	def := model.Automation{
		Name: "Priced", ScopeType: model.AutomationScopeTable, ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated,
		TriggerConfig: json.RawMessage("{}"), Conditions: pricedOver(s.price),
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
	}

	_, appErr := s.a.SaveAutomation(ctx, s.ws, def, s.clerk)
	if appErr == nil || appErr.ID != "automation.field_hidden" || !strings.Contains(i18n.T("en", appErr.ID), "hidden from you") {
		t.Errorf("the clerk saving got %v, want automation.field_hidden worded as hidden from them", appErr)
	}

	auto := s.automationIf(pricedOver(s.price), model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	if _, err := s.db.Exec(`UPDATE workspace_automations SET owner_id = ?, state = ? WHERE id = ?`, s.clerk.ID, model.AutomationStatePaused, auto.ID); err != nil {
		t.Fatal(err)
	}

	_, appErr = s.a.SetAutomationState(ctx, s.ws, auto.ID, model.AutomationStateOn, s.boss)
	if appErr == nil || appErr.ID != "automation.field_hidden_owner" || !strings.Contains(i18n.T("en", appErr.ID), "owner") {
		t.Errorf("the boss turning on the clerk's automation got %v, want automation.field_hidden_owner", appErr)
	}

	if _, appErr = s.a.SetAutomationState(ctx, s.ws, auto.ID, model.AutomationStateOn, s.clerk); appErr == nil || appErr.ID != "automation.field_hidden" {
		t.Errorf("the clerk turning on their own automation got %v, want automation.field_hidden", appErr)
	}
}

func TestATableHiddenFromTheEditorIsHiddenFromThemAndFromTheOwnerOnlyWhenTheyDiffer(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{link}}")
	if _, err := s.db.Exec(`UPDATE workspace_automations SET owner_id = ?, state = ? WHERE id = ?`, s.clerk.ID, model.AutomationStatePaused, auto.ID); err != nil {
		t.Fatal(err)
	}

	s.a.WorkspaceRoles.(*limitedRoles).hideTable = s.lines

	fresh := *auto
	fresh.ID = ""
	_, appErr := s.a.SaveAutomation(ctx, s.ws, fresh, s.clerk)
	if appErr == nil || appErr.ID != "automation.table_hidden" || !strings.Contains(i18n.T("en", appErr.ID), "hidden from you") {
		t.Errorf("the clerk saving got %v, want automation.table_hidden worded as hidden from them", appErr)
	}

	_, appErr = s.a.SetAutomationState(ctx, s.ws, auto.ID, model.AutomationStateOn, s.boss)
	if appErr == nil || appErr.ID != "automation.table_hidden_owner" || !strings.Contains(i18n.T("en", appErr.ID), "owner") {
		t.Errorf("the boss turning on the clerk's automation got %v, want automation.table_hidden_owner", appErr)
	}
}

func TestARunWhoseConditionAMemberCannotSeeIsSkipped(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automationIf(pricedOver(s.price), model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")

	post := s.prepare(auto, s.boss, "{{f:name}}", []string{s.lineIDs[0]})
	if len(post.blocked) != 1 || post.blocked[0].user.ID != s.clerk.ID {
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
	if len(post.blocked) != 1 || post.blocked[0].user.ID != s.clerk.ID {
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

// makePublic turns the scene's channel public, as a channel admin may at
// any time.
func (s *automationScene) makePublic() {
	s.t.Helper()

	if _, err := s.db.Exec(`UPDATE channels SET type = ? WHERE id = ?`, model.ChannelTypePublic, s.channel); err != nil {
		s.t.Fatal(err)
	}
}

func TestAPublicChannelTakesOnlyLinkMessages(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.a.ConfigStore.Config.ServerSettings.SiteURL = model.NewString("https://twigex.example")
	s.makePublic()

	cases := map[string]string{
		"a field":   "New {{f:name}} {{link}}",
		"the table": "New row in {{table}} {{link}}",
		"the price": "{{f:" + s.price + "}}",
	}

	for name, template := range cases {
		post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: template})
		_, appErr := s.a.SaveAutomation(ctx, s.ws, model.Automation{
			Name: "x", ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated,
			Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
		}, s.boss)
		if appErr == nil || appErr.ID != "automation.public_channel_fields" {
			t.Errorf("%s: %v, want automation.public_channel_fields", name, appErr)
		}
	}

	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "A new line from {{automation}}: {{link}}")
	post := s.prepare(auto, s.boss, actionTemplate(auto.Actions[0].Config), []string{s.lineIDs[2]})
	if len(post.blocked) != 0 || !strings.Contains(post.message, "?task="+s.lineIDs[2]) || strings.Contains(post.message, "Line ") {
		t.Errorf("message %q blocked %v, want only the link, posted whoever joins", post.message, post.blocked)
	}

	var ids []string
	for i := range 25 {
		ids = append(ids, s.task(s.lines, fmt.Sprintf("Secret %02d", i)))
	}

	summary := s.prepare(auto, s.boss, actionTemplate(auto.Actions[0].Config), ids)
	if strings.Contains(summary.message, "Secret") || !strings.HasPrefix(summary.message, "25 rows matched") {
		t.Errorf("summary %q, want the count and link without the rows' names", summary.message)
	}
}

func TestALinkOnlyPostToAPublicChannelShowsNoRowAndNoPreview(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.a.ConfigStore.Config.ServerSettings.SiteURL = model.NewString("https://twigex.example")
	s.a.ConfigStore.Config.ChannelSettings.LinkPreviews = model.NewBool(true)
	s.makePublic()

	var previews int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM linkmetadata`).Scan(&previews); err != nil {
		t.Fatal(err)
	}

	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "A new line from {{automation}}: {{link}}")
	if run := s.runOnce(auto); run.Status != model.AutomationRunDone {
		t.Fatalf("run %s (%s), want done", run.Status, run.Error)
	}

	posts, appErr := s.a.GetChannelPosts(ctx, s.clerk, s.channel, "", "")
	if appErr != nil || len(posts.Posts) != 1 {
		t.Fatalf("posts %+v %v, want the one automation post", posts, appErr)
	}

	got := posts.Posts[0]
	if strings.Contains(got.Message, "Line ") || strings.Contains(got.Message, "10.00") || !strings.Contains(got.Message, "?task="+s.lineIDs[0]) {
		t.Errorf("message %q, want the link without the row's name or values", got.Message)
	}

	if len(got.Metadata.Links) != 0 {
		t.Errorf("preview %+v, want none for an automation's link", got.Metadata.Links)
	}

	var after int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM linkmetadata`).Scan(&after); err != nil || after != previews {
		t.Errorf("%d previews stored after the post, want %d: %v", after, previews, err)
	}
}

func TestARunToAChannelThatBecamePublicShowsNoFields(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	s.makePublic()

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

	if reason := s.a.automationFault(ctx, auto); reason != model.AutomationReasonChannelPublic {
		t.Errorf("health check reason %q, want %q", reason, model.AutomationReasonChannelPublic)
	}
}

func TestAnAutomationGivesTheTypeOfItsChannelForTheLinkOnlyHint(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{link}}")

	got, appErr := s.a.GetAutomation(ctx, s.ws, auto.ID, s.boss)
	if appErr != nil {
		t.Fatalf("private channel: %v", appErr)
	}

	if got.ChannelType != model.ChannelTypePrivate {
		t.Errorf("private channel: type %q, want %q", got.ChannelType, model.ChannelTypePrivate)
	}

	s.makePublic()

	got, appErr = s.a.GetAutomation(ctx, s.ws, auto.ID, s.boss)
	if appErr != nil {
		t.Fatalf("public channel: %v", appErr)
	}

	if got.ChannelType != model.ChannelTypePublic {
		t.Errorf("public channel: type %q, want %q", got.ChannelType, model.ChannelTypePublic)
	}
}

func TestARollupWorkedOutOverRowsAMemberCannotSeeBlocksThem(t *testing.T) {
	s := newAutomationSceneOf(t, true)
	auto := &model.Automation{Name: "Orders", WorkspaceID: s.ws, ScopeType: model.AutomationScopeTable, ScopeID: s.orders}
	order := s.orderIDs[0]

	cases := []struct {
		name     string
		template string
		blocked  int
	}{
		{"the order's own field and a stored total", "{{f:name}} {{f:" + s.net + "}}", 0},
		{"a rollup of the lines", "{{f:name}} {{f:" + s.count + "}}", 1},
		{"a calculation over rollups", "{{f:" + s.perLine + "}}", 1},
	}

	for _, c := range cases {
		post := s.prepare(auto, s.boss, c.template, []string{order})
		if len(post.blocked) != c.blocked {
			t.Errorf("%s: %d blocked, want %d", c.name, len(post.blocked), c.blocked)
		}
	}
}

// failingMembers fails to list a channel's members, as a lost connection
// would.
type failingMembers struct{ store.ChannelStore }

func (failingMembers) GetMembers(string) ([]model.ChannelMember, error) {
	return nil, errors.New("connection lost to 10.0.0.7")
}

func TestATesterWhoCannotSeeTheRowGetsNoAnswerAboutIt(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	s.makePublic()
	auto := s.automationIf(model.FilterPayload{FlatFilters: []model.Filter{{Field: "name", Operator: model.FilterOpIs, Value: "Line 2.1"}}},
		model.AutomationTriggerRowCreated, map[string]any{}, "{{link}}")

	got, appErr := s.a.TestAutomation(context.Background(), s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[2]}, s.clerk)
	if appErr == nil || appErr.ID != "automation.test_row_hidden" || got != nil {
		t.Errorf("the clerk testing a row hidden from them: %+v %v, want automation.test_row_hidden and no conditions answer", got, appErr)
	}
}

func TestATestThatFailsGivesAnErrorIDNotTheErrorText(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	s.a.Store.Channels = failingMembers{s.a.Store.Channels}

	got, appErr := s.a.TestAutomation(context.Background(), s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0]}, s.boss)
	if appErr == nil || appErr.ID != "automation.test_failed" || got != nil {
		t.Errorf("a test whose channel members cannot be read: %+v %v, want automation.test_failed", got, appErr)
	}
}

func TestAnEventBeyondTheBacklogIsSkippedNotQueued(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")

	now := time.Now().Unix()
	for chunk := range slices.Chunk(make([]struct{}, model.AutomationMaxQueued), 500) {
		var values []string
		var args []any
		for range chunk {
			id := model.NewID()
			values = append(values, "(?, ?, ?, 1, ?, 'r', ?, ?, ?)")
			args = append(args, id, auto.ID, s.ws, id, model.AutomationRunQueued, now+3600, now)
		}

		if _, err := s.db.Exec(`INSERT INTO workspace_automation_runs (id, automation_id, workspace_id, automation_version, event_id, row_id, status, next_at, created_at)
			VALUES `+strings.Join(values, ", "), args...); err != nil {
			t.Fatal(err)
		}
	}

	event := s.event([]string{s.lineIDs[0]}, 0, "")
	if err := s.a.dispatchAutomationEvent(ctx, event); err != nil {
		t.Fatal(err)
	}

	var status, reason string
	if err := s.db.QueryRow(`SELECT status, error FROM workspace_automation_runs WHERE event_id = ?`, event.ID).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}

	if status != model.AutomationRunSkipped || reason == "" {
		t.Errorf("the event's run is %s (%s), want skipped with a reason", status, reason)
	}
}

// exhaustedAuth answers every rate limit as used up.
type exhaustedAuth struct{ countingAuth }

func (exhaustedAuth) Incr(string, time.Duration) (int64, error) { return 1 << 30, nil }

func TestARunHeldByTheRateLimitIsSkippedOnceItWaitedTooLong(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	s.a.Store.Auth = exhaustedAuth{}

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunQueued || got.Attempt != 0 {
		t.Fatalf("a fresh run at the limit is %s on attempt %d, want queued again without an attempt", got.Status, got.Attempt)
	}

	run, err = s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run again: %v %v", run, err)
	}

	run.CreatedAt -= int64((automationWaitLimit + time.Minute).Seconds())
	s.a.executeAutomationRun(ctx, run)
	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunSkipped {
		t.Errorf("a run held past the wait limit is %s, want skipped", got.Status)
	}

	if n := s.posts(); n != 0 {
		t.Errorf("%d posts, want none", n)
	}
}

func TestRunHistoryHidesByWhatTheRunShowedAndFailsClosed(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	at := time.Now().Unix()
	add := func(tableID string, fields []string) {
		t.Helper()
		at++
		if err := s.a.Store.Automations.AddRun(ctx, model.AutomationRun{
			ID: model.NewID(), AutomationID: auto.ID, WorkspaceID: s.ws, AutomationVersion: 1, EventID: model.NewID(), RowID: s.lineIDs[0],
			RowIDs: []string{s.lineIDs[0]}, RowsCount: 1, Status: model.AutomationRunDone, CreatedAt: at,
			Steps: []model.AutomationStep{{
				Type: model.AutomationActionChatPost, Status: model.AutomationRunDone, Output: "Line 1.1 at 10", ChannelID: s.channel,
				TableID: tableID, Fields: fields,
			}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	add(s.lines, []string{"name", s.price})
	clerk, appErr := s.a.ListAutomationRuns(ctx, s.ws, auto.ID, "", 0, 10, s.clerk)
	if appErr != nil || clerk.Items[0].Steps[0].Output != "" || clerk.Items[0].Steps[0].Fields != nil {
		t.Errorf("the clerk's history %+v %v, want the message that showed the price left out and the fields not given", clerk, appErr)
	}

	add("a-table-that-is-gone", []string{"name"})
	boss, appErr := s.a.ListAutomationRuns(ctx, s.ws, auto.ID, "", 0, 10, s.boss)
	if appErr != nil || boss.Items[0].Steps[0].Output != "" {
		t.Errorf("the boss's history %+v %v, want the message of a run whose table cannot be read left out", boss, appErr)
	}
}

func TestAManagerNeitherSeesNorChangesAutomationsOfATableHiddenFromThem(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	s.a.WorkspaceRoles.(*limitedRoles).hideTable = s.lines

	list, appErr := s.a.ListAutomations(ctx, s.ws, "", 0, 10, s.clerk)
	if appErr != nil || list.Total != 0 || len(list.Items) != 0 {
		t.Errorf("the clerk's list %+v %v, want no automation of the hidden table", list, appErr)
	}

	if _, appErr := s.a.GetAutomation(ctx, s.ws, auto.ID, s.clerk); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("get: %v, want 404", appErr)
	}

	if appErr := s.a.DeleteAutomation(ctx, s.ws, auto.ID, s.clerk); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("delete: %v, want 404", appErr)
	}

	if _, appErr := s.a.SetAutomationState(ctx, s.ws, auto.ID, model.AutomationStatePaused, s.clerk); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Errorf("pause: %v, want 404", appErr)
	}

	fresh := *auto
	fresh.ID = ""
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, fresh, s.clerk); appErr == nil || appErr.ID != "automation.table_hidden" {
		t.Errorf("a new automation on the hidden table: %v, want automation.table_hidden", appErr)
	}

	if list, appErr := s.a.ListAutomations(ctx, s.ws, "", 0, 10, s.boss); appErr != nil || list.Total != 1 {
		t.Errorf("the boss's list %+v %v, want the automation", list, appErr)
	}
}

// stealingChannels lets another server queue the run again and claim it
// while the first worker reads the channel's members, as when that worker
// stalls past the claim's five minutes.
type stealingChannels struct {
	store.ChannelStore
	steal func()
}

func (c stealingChannels) GetMembers(channelID string) ([]model.ChannelMember, error) {
	c.steal()
	return c.ChannelStore.GetMembers(channelID)
}

func TestARunQueuedAgainUnderItsWorkerPostsOnce(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	first, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || first == nil {
		t.Fatalf("claim the run: %v %v", first, err)
	}

	var second *model.AutomationRun
	channels := s.a.Store.Channels
	s.a.Store.Channels = stealingChannels{ChannelStore: channels, steal: func() {
		if second != nil {
			return
		}

		if _, err := s.db.Exec(`UPDATE workspace_automation_runs SET started_at = started_at - 600 WHERE id = ?`, first.ID); err != nil {
			t.Fatal(err)
		}

		if err := s.a.Store.Automations.Requeue(ctx, time.Now().Add(-automationStale).Unix()); err != nil {
			t.Fatal(err)
		}

		if second, err = s.a.Store.Automations.ClaimRun(ctx, 1<<62); err != nil || second == nil {
			t.Fatalf("claim the run again: %v %v", second, err)
		}
	}}

	first.StartedAt -= 600
	s.a.executeAutomationRun(ctx, first)
	if n := s.posts(); n != 0 {
		t.Fatalf("%d posts by the worker that lost the run, want none", n)
	}

	s.a.executeAutomationRun(ctx, second)
	if n := s.posts(); n != 1 {
		t.Errorf("%d posts, want one", n)
	}

	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunDone {
		t.Errorf("run %s (%s), want done by the server that holds it", got.Status, got.Error)
	}
}

func TestARunThatPostedBeforeItStoppedIsNotPostedAgain(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	channel, err := s.a.Store.Channels.Get(s.channel)
	if err != nil {
		t.Fatal(err)
	}

	postID := model.NewID()
	if _, appErr := s.a.CreateAutomationPost(ctx, s.boss, channel, "Line 1.1", postID); appErr != nil {
		t.Fatal(appErr)
	}

	steps, _ := json.Marshal([]model.AutomationStep{{Type: model.AutomationActionChatPost, Status: model.AutomationRunRunning, PostID: postID}})
	if _, err := s.db.Exec(`UPDATE workspace_automation_runs SET steps = ? WHERE automation_id = ?`, steps, auto.ID); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if n := s.posts(); n != 1 {
		t.Errorf("%d posts, want only the one made before the stop", n)
	}

	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunDone || got.Steps[0].PostID != postID {
		t.Errorf("run %s with steps %+v, want done with the post made before", got.Status, got.Steps)
	}
}

// downAuth cannot count, as when redis is down.
type downAuth struct{ countingAuth }

func (downAuth) Incr(string, time.Duration) (int64, error) { return 0, errors.New("redis is down") }

func TestRateLimitsThatCannotBeCountedHoldRunsAndTests(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	s.a.Store.Auth = downAuth{}

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunQueued || s.posts() != 0 {
		t.Errorf("run %s with %d posts, want queued again and nothing posted", got.Status, s.posts())
	}

	_, appErr := s.a.TestAutomation(ctx, s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0]}, s.boss)
	if appErr == nil || appErr.Status != http.StatusTooManyRequests {
		t.Errorf("a test: %v, want 429", appErr)
	}
}

func TestATesterIsLimitedToSomeTestsAMinute(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	s.a.Store.Auth = &sharedAuth{}

	test := model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0]}
	for range automationTestsPerMinute {
		if _, appErr := s.a.TestAutomation(ctx, s.ws, test, s.boss); appErr != nil {
			t.Fatal(appErr)
		}
	}

	if _, appErr := s.a.TestAutomation(ctx, s.ws, test, s.boss); appErr == nil || appErr.Status != http.StatusTooManyRequests {
		t.Errorf("one test more: %v, want 429", appErr)
	}
}

// originSeen keeps the run and depth of the saves a run's actions make.
type originSeen struct {
	store.AutomationStore
	seen []model.AutomationOrigin
}

func (o *originSeen) SaveRun(ctx context.Context, run *model.AutomationRun, lease int64) (bool, error) {
	o.seen = append(o.seen, model.AutomationOriginFrom(ctx))
	return o.AutomationStore.SaveRun(ctx, run, lease)
}

func TestARunsActionsSaveAsTheRunOneLevelDeeper(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 1, "")); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		t.Fatalf("claim the run: %v %v", run, err)
	}

	seen := &originSeen{AutomationStore: s.a.Store.Automations}
	s.a.Store.Automations = seen
	s.a.executeAutomationRun(ctx, run)

	if len(seen.seen) == 0 || seen.seen[0] != (model.AutomationOrigin{RunID: run.ID, Depth: 2}) {
		t.Errorf("the actions saved as %+v, want run %s at depth 2", seen.seen, run.ID)
	}
}

func (s *automationScene) deactivate(user model.User) {
	s.t.Helper()

	if _, err := s.db.Exec(`UPDATE users SET deactivated_at = ? WHERE id = ?`, time.Now().UnixMilli(), user.ID); err != nil {
		s.t.Fatal(err)
	}
}

// runOnce dispatches an event of the first line and does its run.
func (s *automationScene) runOnce(auto *model.Automation) model.AutomationRun {
	s.t.Helper()
	ctx := context.Background()

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		s.t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		s.t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)

	return s.runs(auto.ID)[0]
}

func TestAnAutomationOfADeactivatedOwnerCannotBeTurnedOn(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)

	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
	saved, appErr := s.a.SaveAutomation(ctx, s.ws, model.Automation{
		Name: "x", ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated,
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
	}, s.clerk)
	if appErr != nil {
		t.Fatal(appErr)
	}

	s.deactivate(s.clerk)
	if _, appErr := s.a.SetAutomationState(ctx, s.ws, saved.ID, model.AutomationStateOn, s.boss); appErr == nil || appErr.ID != "automation.owner_cannot_run" {
		t.Errorf("turning on: %v, want automation.owner_cannot_run", appErr)
	}
}

func TestARunStopsWhenItsOwnerWasDeactivatedOrLeftTheChannel(t *testing.T) {
	cases := map[string]struct {
		change func(s *automationScene)
		reason string
	}{
		"deactivated": {func(s *automationScene) { s.deactivate(s.boss) }, "owner_lost_access"},
		"left the channel": {func(s *automationScene) {
			if _, err := s.db.Exec(`DELETE FROM channel_members WHERE channel_id = ? AND user_id = ?`, s.channel, s.boss.ID); err != nil {
				t.Fatal(err)
			}
		}, "not_channel_member"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newAutomationScene(t)
			auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")
			c.change(s)

			got := s.runOnce(auto)
			if got.Status != model.AutomationRunFailed || got.Error != c.reason {
				t.Errorf("run %s (%s), want failed with %s", got.Status, got.Error, c.reason)
			}

			if n := s.posts(); n != 0 {
				t.Errorf("%d posts, want none", n)
			}
		})
	}
}

func TestDeletingATableTurnsItsAutomationsOffAtOnce(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	scratch := s.table("Scratch")

	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
	saved, appErr := s.a.SaveAutomation(ctx, s.ws, model.Automation{
		Name: "Scratch", ScopeID: scratch, TriggerType: model.AutomationTriggerRowCreated,
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
	}, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if _, appErr := s.a.SetAutomationState(ctx, s.ws, saved.ID, model.AutomationStateOn, s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	if _, appErr := s.a.DeleteTable(ctx, s.ws, scratch, s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	if got := s.reload(saved); got.State != model.AutomationStatePaused || got.PausedReason != model.AutomationReasonTableGone {
		t.Errorf("state %s (%s), want paused at once as its table is gone", got.State, got.PausedReason)
	}
}

func TestTheHealthCheckTurnsOffAnAutomationOfADeletedTableTheFirstTime(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.a.Store.Auth = &sharedAuth{}
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "{{f:name}}")

	if _, err := s.db.Exec(`UPDATE workspace_tables SET deleted_at = ? WHERE id = ?`, time.Now().Unix(), s.lines); err != nil {
		t.Fatal(err)
	}

	s.a.checkAutomations(ctx)
	if got := s.reload(auto); got.State != model.AutomationStatePaused || got.PausedReason != model.AutomationReasonTableGone {
		t.Errorf("state %s (%s), want paused after one check", got.State, got.PausedReason)
	}
}
