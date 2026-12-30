// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func TestASentTestPostsOnceAsTheTesterMarkedAsATestUnlessAMemberCannotSeeTheRow(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	hidden, appErr := s.a.TestAutomation(ctx, s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[2], Send: true}, s.boss)
	if appErr != nil || hidden.Sent || len(hidden.Blocked) != 1 || s.posts() != 0 {
		t.Fatalf("a row the clerk cannot see: %+v %v, %d posts; want not sent", hidden, appErr, s.posts())
	}

	sent, appErr := s.a.TestAutomation(ctx, s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0], Send: true}, s.boss)
	if appErr != nil || !sent.Sent || !strings.HasPrefix(sent.Message, "[Test] New ") || s.posts() != 1 {
		t.Fatalf("a row all members see: %+v %v, %d posts; want one post marked as a test", sent, appErr, s.posts())
	}

	runs := s.runs(auto.ID)
	if len(runs) != 1 || runs[0].Status != model.AutomationRunTest || runs[0].Steps[0].PostID == "" {
		t.Errorf("runs %+v, want one test run with its post", runs)
	}

	unsaved := *auto
	unsaved.ID = ""
	if _, appErr := s.a.TestAutomation(ctx, s.ws, model.AutomationTest{Automation: unsaved, RowID: s.lineIDs[0], Send: true}, s.boss); appErr == nil || appErr.ID != "automation.test_unsaved" {
		t.Errorf("sending an unsaved automation: %v, want automation.test_unsaved", appErr)
	}
}

// pendingEvents takes the events waiting for the dispatcher, so the next
// step starts from none.
func (s *automationScene) pendingEvents() []*model.AutomationEvent {
	s.t.Helper()

	var events []*model.AutomationEvent
	for {
		e, err := s.a.Store.Automations.ClaimEvent(context.Background(), "test")
		if err != nil {
			s.t.Fatal(err)
		}

		if e == nil {
			return events
		}

		if err := s.a.Store.Automations.FinishEvent(context.Background(), e.ID, nil); err != nil {
			s.t.Fatal(err)
		}

		events = append(events, e)
	}
}

func (s *automationScene) fired(auto *model.Automation) []string {
	s.t.Helper()

	var ids []string
	for _, e := range s.pendingEvents() {
		ids = append(ids, automationMatch(auto, e)...)
	}

	return ids
}

func TestFieldChangesToFiresFromEveryEditPathOnlyWhenTheValueBecomesOne(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	line, other := s.lineIDs[0], s.lineIDs[1]

	qty := s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": s.qty, "to": []string{"5"}}, "{{f:name}}")
	s.pendingEvents()

	s.set(s.boss, s.lines, line, s.qty, "5")
	if got := s.fired(qty); len(got) != 1 || got[0] != line {
		t.Errorf("a grid edit to 5 fired %v, want %s", got, line)
	}

	s.set(s.boss, s.lines, line, s.qty, "5")
	if got := s.fired(qty); len(got) != 0 {
		t.Errorf("saving 5 again fired %v, want nothing", got)
	}

	assignee := s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": "assignee", "to": []string{s.clerk.ID}}, "{{f:name}}")
	if _, appErr := s.a.AddMemberToTask(ctx, s.ws, s.lines, other, s.clerk.ID, "assignee", s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	if got := s.fired(assignee); len(got) != 1 || got[0] != other {
		t.Errorf("assigning the clerk fired %v, want %s", got, other)
	}

	products := s.addProducts("Apples", "Pears")
	linked := s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": s.productLink, "to": []string{products[1]}}, "{{f:name}}")
	s.pendingEvents()
	if _, appErr := s.a.ChangeTaskLinks(ctx, s.ws, s.lines, line, s.productLink, products[1:], products[:1], s.boss, false); appErr != nil {
		t.Fatal(appErr)
	}

	if got := s.fired(linked); len(got) != 1 || got[0] != line {
		t.Errorf("linking pears fired %v, want %s", got, line)
	}

	if _, appErr := s.a.AddMemberToTask(ctx, s.ws, s.lines, line, s.clerk.ID, "assignee", s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	s.pendingEvents()
	tableName, err := s.a.Store.Workspace.GetTableName(s.lines)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.a.Store.Workspace.ClearAssigneeByUserID(ctx, tableName, "assignee", s.clerk.ID); err != nil {
		t.Fatal(err)
	}

	events := s.pendingEvents()
	if len(events) != 1 || len(events[0].RowIDs) != 2 {
		t.Errorf("clearing the clerk from two lines gave %d events, want one of both rows", len(events))
	}
}

func TestABatchOfSavesGivesOneEventWithoutTheRowsThatEndedAsTheyBegan(t *testing.T) {
	s := newAutomationScene(t)
	qty := s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": s.qty, "to": []string{"5"}}, "{{f:name}}")
	s.pendingEvents()

	batch := model.NewID()
	ctx := model.WithAutomationBatch(context.Background(), batch)
	for _, line := range s.lineIDs[:3] {
		if _, appErr := s.a.UpdateWorkspaceTask(ctx, s.ws, s.lines, line, s.qty, "5", s.boss, "", false); appErr != nil {
			t.Fatal(appErr)
		}
	}

	if _, appErr := s.a.UpdateWorkspaceTask(ctx, s.ws, s.lines, s.lineIDs[2], s.qty, "2", s.boss, "", false); appErr != nil {
		t.Fatal(appErr)
	}

	if events := s.pendingEvents(); len(events) != 0 {
		t.Fatalf("%d events before the batch is released, want none", len(events))
	}

	s.a.releaseAutomationBatch(ctx, batch)
	events := s.pendingEvents()
	if len(events) != 1 {
		t.Fatalf("%d events after the release, want one", len(events))
	}

	if got := automationMatch(qty, events[0]); len(got) != 2 || !slices.Contains(got, s.lineIDs[0]) || !slices.Contains(got, s.lineIDs[1]) {
		t.Errorf("the batch fired %v, want the first two lines; the third went back to 2", got)
	}
}

// Removing a member clears them from every row in one user action, so
// however many rows and fields that clears, automations hear of it once.
func TestRemovingAMemberGivesOneEventForAllTheRowsItClears(t *testing.T) {
	s := newAutomationScene(t)
	s.automation(model.AutomationTriggerFieldChanged, map[string]any{"field": "assignee", "to": []string{s.boss.ID}}, "{{f:name}}")

	rows := model.AutomationEventMaxRows + 5
	values := make([]string, 0, rows)
	args := make([]any, 0, rows*2)
	for i := range rows {
		values = append(values, "(?, ?, ?, 0, 0, 0)")
		args = append(args, model.NewID(), fmt.Sprintf("Assigned %d", i), s.clerk.ID)
	}

	if _, err := s.db.Exec("INSERT INTO `"+s.tableName(s.lines)+"` (id, name, assignee, created_at, updated_at, deleted_at) VALUES "+strings.Join(values, ", "), args...); err != nil {
		t.Fatal(err)
	}

	s.pendingEvents()
	if _, appErr := s.a.removeProjectWorkspaceMember(s.ws, s.clerk.ID); appErr != nil {
		t.Fatal(appErr)
	}

	events := s.pendingEvents()
	if len(events) != 1 || len(events[0].RowIDs) != rows {
		var sizes []int
		for _, e := range events {
			sizes = append(sizes, len(e.RowIDs))
		}

		t.Errorf("removing the clerk from %d rows gave events of %v rows, want one of all", rows, sizes)
	}
}

func (s *automationScene) grantClerk(permission string) {
	s.t.Helper()

	if _, err := s.db.Exec(`UPDATE workspace_roles SET permissions = CONCAT(permissions, ' `+permission+`') WHERE workspace_id = ? AND name = 'clerk'`, s.ws); err != nil {
		s.t.Fatal(err)
	}
}

func (s *automationScene) alerts(user model.User) []string {
	s.t.Helper()

	rows, err := s.db.Query(`SELECT details FROM notifications WHERE receiver = ? AND notification_type = ?`, user.ID, model.NOTIFICATION_AUTOMATION_ALERT)
	if err != nil {
		s.t.Fatal(err)
	}

	defer rows.Close()

	var kinds []string
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			s.t.Fatal(err)
		}

		var details map[string]any
		_ = json.Unmarshal([]byte(raw), &details)
		kinds = append(kinds, fmt.Sprint(details["kind"]))
	}

	return kinds
}

func (s *automationScene) changes(auto *model.Automation) []string {
	s.t.Helper()

	list, err := s.a.Store.Automations.ListActivity(context.Background(), s.ws, auto.ID, 0, 100)
	if err != nil {
		s.t.Fatal(err)
	}

	var actions []string
	for _, e := range list.Items {
		actions = append(actions, e.Action)
	}

	return actions
}

func (s *automationScene) reload(auto *model.Automation) *model.Automation {
	s.t.Helper()

	found, err := s.a.Store.Automations.Get(context.Background(), s.ws, auto.ID)
	if err != nil || found == nil {
		s.t.Fatalf("reload: %v %v", found, err)
	}

	return found
}

// lastTry queues a run of the automation on its last attempt, so a
// failure is final.
func (s *automationScene) lastTry(auto *model.Automation) *model.AutomationRun {
	s.t.Helper()
	ctx := context.Background()

	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		s.t.Fatal(err)
	}

	if _, err := s.db.Exec(`UPDATE workspace_automation_runs SET attempt = ? WHERE automation_id = ?`, len(automationBackoff), auto.ID); err != nil {
		s.t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, time.Now().Unix())
	if err != nil || run == nil {
		s.t.Fatalf("claim: %v %v", run, err)
	}

	return run
}

func TestAFailedRunAlertsOnlyItsOwner(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	run := s.lastTry(auto)
	s.a.Store.Channels = failingChannels{s.a.Store.Channels}
	s.a.executeAutomationRun(context.Background(), run)

	if got := s.alerts(s.boss); !slices.Equal(got, []string{model.AutomationAlertFailed}) {
		t.Errorf("owner alerts %v, want one failed", got)
	}

	if got := s.alerts(s.clerk); len(got) != 0 {
		t.Errorf("another manager got %v, want none for one failed run", got)
	}

	if got := s.reload(auto); got.State != model.AutomationStateOn {
		t.Errorf("state %s after one failed run, want on", got.State)
	}
}

func TestTenFailedRunsInARowTurnTheAutomationOffAndTellItsOwnerAndManagers(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if _, err := s.db.Exec(`UPDATE workspace_automations SET failures_in_row = ? WHERE id = ?`, model.AutomationPauseFailures-1, auto.ID); err != nil {
		t.Fatal(err)
	}

	run := s.lastTry(auto)
	s.a.Store.Channels = failingChannels{s.a.Store.Channels}
	s.a.executeAutomationRun(context.Background(), run)

	got := s.reload(auto)
	if got.State != model.AutomationStatePaused || got.PausedReason != model.AutomationReasonFailures {
		t.Errorf("state %s (%s), want paused for failures", got.State, got.PausedReason)
	}

	for _, u := range []model.User{s.boss, s.clerk} {
		if alerts := s.alerts(u); !slices.Equal(alerts, []string{model.AutomationAlertTurnedOff}) {
			t.Errorf("%s alerts %v, want one turned off", u.Username, alerts)
		}
	}

	if !slices.Contains(s.changes(auto), model.AutomationDidTurnOff) {
		t.Errorf("changes %v, want the turn-off logged", s.changes(auto))
	}
}

// sharedAuth keeps counters as the redis every server shares does.
type sharedAuth struct {
	countingAuth
	mu     sync.Mutex
	counts map[string]int64
}

func (m *sharedAuth) Incr(key string, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.counts == nil {
		m.counts = map[string]int64{}
	}

	m.counts[key]++
	return m.counts[key], nil
}

func (m *sharedAuth) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.counts, key)
	return nil
}

func TestAnArchivedChannelTurnsTheAutomationOffOnceTheHealthCheckSeesItTwice(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.a.Store.Auth = &sharedAuth{}
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if err := s.a.dispatchAutomationEvent(ctx, s.event([]string{s.lineIDs[0]}, 0, "")); err != nil {
		t.Fatal(err)
	}

	if err := s.a.Store.Channels.UpdateArchived(ctx, s.channel, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, time.Now().Unix())
	if err != nil || run == nil {
		t.Fatalf("claim: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if got := s.reload(auto); got.State != model.AutomationStateOn {
		t.Fatalf("state %s after the run, want on until the health check finds the fault twice", got.State)
	}

	s.a.checkAutomations(ctx)
	s.a.checkAutomations(ctx)
	if got := s.reload(auto); got.State != model.AutomationStatePaused || got.PausedReason != model.AutomationReasonChannelGone {
		t.Errorf("state %s (%s), want paused as the channel is gone", got.State, got.PausedReason)
	}
}

func TestTheHealthCheckTurnsOffAnAutomationWhoseOwnerLostThePermission(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.a.Store.Auth = &sharedAuth{}
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	s.a.checkAutomations(ctx)
	if got := s.reload(auto); got.State != model.AutomationStateOn {
		t.Fatalf("state %s while all is well, want on", got.State)
	}

	if _, err := s.db.Exec(`UPDATE workspace_roles SET permissions = REPLACE(permissions, 'manage_automations', '') WHERE workspace_id = ?`, s.ws); err != nil {
		t.Fatal(err)
	}

	s.a.checkAutomations(ctx)
	if got := s.reload(auto); got.State != model.AutomationStateOn {
		t.Fatalf("state %s after one check found the fault, want on until a second", got.State)
	}

	s.a.checkAutomations(ctx)
	if got := s.reload(auto); got.State != model.AutomationStatePaused || got.PausedReason != model.AutomationReasonOwnerLostAccess {
		t.Errorf("state %s (%s), want paused as the owner lost access", got.State, got.PausedReason)
	}
}

// Each minute's health check may run on another server, so the faults it
// found are counted where every server sees them, and a check that finds
// nothing wrong starts the count over.
func TestTheHealthCheckCountsFaultsWhereEveryServerSeesThem(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auth := &sharedAuth{}
	s.a.Store.Auth = auth
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	key := "automation_fault:" + auto.ID

	if err := s.a.Store.Channels.UpdateArchived(ctx, s.channel, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}

	s.a.checkAutomations(ctx)
	if auth.counts[key] != 1 {
		t.Fatalf("shared count %d after one check found the fault, want 1", auth.counts[key])
	}

	if err := s.a.Store.Channels.UpdateArchived(ctx, s.channel, 0); err != nil {
		t.Fatal(err)
	}

	s.a.checkAutomations(ctx)
	if _, ok := auth.counts[key]; ok {
		t.Fatalf("shared count %d after a check found nothing wrong, want none", auth.counts[key])
	}

	if err := s.a.Store.Channels.UpdateArchived(ctx, s.channel, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}

	auth.counts[key] = 1
	s.a.checkAutomations(ctx)
	if got := s.reload(auto); got.State != model.AutomationStatePaused || got.PausedReason != model.AutomationReasonChannelGone {
		t.Errorf("state %s (%s) after another server's check and this one found it, want paused as the channel is gone", got.State, got.PausedReason)
	}

	if _, ok := auth.counts[key]; ok {
		t.Errorf("shared count %d after turning it off, want none", auth.counts[key])
	}
}

func TestTakingOverNeedsTheChannelOnlyWhileTheAutomationIsOn(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if err := s.a.Store.Channels.RemoveUser(s.channel, s.clerk.ID); err != nil {
		t.Fatal(err)
	}

	if _, appErr := s.a.TakeOverAutomation(ctx, s.ws, auto.ID, s.clerk); appErr == nil || appErr.ID != "automation.not_channel_member" {
		t.Errorf("taking over one that is on, out of its channel: %v, want automation.not_channel_member", appErr)
	}

	if _, appErr := s.a.SetAutomationState(ctx, s.ws, auto.ID, model.AutomationStatePaused, s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	taken, appErr := s.a.TakeOverAutomation(ctx, s.ws, auto.ID, s.clerk)
	if appErr != nil || taken.OwnerID != s.clerk.ID || taken.State != model.AutomationStatePaused {
		t.Fatalf("taking over a paused one: %+v %v, want the clerk to own it, still paused", taken, appErr)
	}

	if _, appErr := s.a.TakeOverAutomation(ctx, s.ws, auto.ID, s.clerk); appErr == nil || appErr.ID != "automation.already_owner" {
		t.Errorf("taking over one's own: %v, want automation.already_owner", appErr)
	}

	if !slices.Contains(s.changes(auto), model.AutomationDidTakeOver) {
		t.Errorf("changes %v, want the take over logged", s.changes(auto))
	}
}

func TestRetryNowQueuesAFailedRunOnceAndOnlyWhileTheAutomationIsOn(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	run := s.lastTry(auto)
	s.a.Store.Channels = failingChannels{s.a.Store.Channels}
	s.a.executeAutomationRun(ctx, run)

	if appErr := s.a.RetryAutomationRun(ctx, s.ws, auto.ID, run.ID, s.boss); appErr != nil {
		t.Fatalf("retry: %v", appErr)
	}

	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunQueued || got.Attempt != len(automationBackoff)+1 {
		t.Errorf("run %s, attempt %d; want queued with its %d attempts kept", got.Status, got.Attempt, len(automationBackoff)+1)
	}

	if appErr := s.a.RetryAutomationRun(ctx, s.ws, auto.ID, run.ID, s.boss); appErr == nil || appErr.ID != "automation.retry_not_failed" {
		t.Errorf("a second retry: %v, want automation.retry_not_failed", appErr)
	}

	if _, appErr := s.a.SetAutomationState(ctx, s.ws, auto.ID, model.AutomationStatePaused, s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	if appErr := s.a.RetryAutomationRun(ctx, s.ws, auto.ID, run.ID, s.boss); appErr == nil || appErr.ID != "automation.retry_not_on" {
		t.Errorf("retry while paused: %v, want automation.retry_not_on", appErr)
	}
}

// A run retried by hand counts the attempt with the others and, failing
// again, fails at once instead of starting its retries over.
func TestARetriedRunCountsItsAttemptAndIsNotRetriedAgainByItself(t *testing.T) {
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
		t.Fatalf("claim: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if err := s.a.Store.Channels.UpdateArchived(ctx, s.channel, 0); err != nil {
		t.Fatal(err)
	}

	if appErr := s.a.RetryAutomationRun(ctx, s.ws, auto.ID, run.ID, s.boss); appErr != nil {
		t.Fatalf("retry: %v", appErr)
	}

	s.a.Store.Channels = failingChannels{s.a.Store.Channels}
	if run, err = s.a.Store.Automations.ClaimRun(ctx, time.Now().Unix()); err != nil || run == nil {
		t.Fatalf("claim the retry: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)
	if got := s.runs(auto.ID)[0]; got.Status != model.AutomationRunFailed || got.Attempt != 2 || got.Error != "failed" {
		t.Errorf("retried run %s on attempt %d (%s), want failed on the second with no retry of its own", got.Status, got.Attempt, got.Error)
	}
}

func TestSavingBlocksUnknownFieldsAndWarnsOfTheSameAutomationTwice(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	first := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	for template, want := range map[string]string{
		"New {{Nope}}":         "automation.unknown_field",
		"New {{f:gone_field}}": "automation.deleted_field",
	} {
		bad := *first
		bad.ID = ""
		post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: template})
		bad.Actions = []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}}
		if _, appErr := s.a.SaveAutomation(ctx, s.ws, bad, s.boss); appErr == nil || appErr.ID != want {
			t.Errorf("%q: %v, want %s", template, appErr, want)
		}
	}

	twin := *first
	twin.ID = ""
	twin.Name = "Twin"
	saved, appErr := s.a.SaveAutomation(ctx, s.ws, twin, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if !slices.ContainsFunc(saved.Warnings, func(w model.AutomationWarning) bool {
		return w.Code == model.AutomationWarnDuplicate && w.Name == first.Name
	}) {
		t.Errorf("warnings %+v, want one naming the automation it repeats", saved.Warnings)
	}
}

// Turning on asks about warnings before anything is saved, so a check
// gives them, and refuses what saving would, without saving.
func TestCheckingAnAutomationGivesItsWarningsWithoutSavingIt(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	first := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	twin := *first
	twin.ID = ""
	twin.Name = "Twin"
	warnings, appErr := s.a.CheckAutomation(ctx, s.ws, twin, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if len(warnings) != 1 || warnings[0].Code != model.AutomationWarnDuplicate || warnings[0].Name != first.Name {
		t.Errorf("warnings %+v, want one naming the automation it repeats", warnings)
	}

	edited := *first
	edited.Name = "Renamed"
	if warnings, appErr = s.a.CheckAutomation(ctx, s.ws, edited, s.boss); appErr != nil || len(warnings) != 0 {
		t.Errorf("checking the automation itself: %+v %v, want no warning of itself", warnings, appErr)
	}

	bad := twin
	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "New {{Nope}}"})
	bad.Actions = []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}}
	if _, appErr := s.a.CheckAutomation(ctx, s.ws, bad, s.boss); appErr == nil || appErr.ID != "automation.unknown_field" {
		t.Errorf("checking an unknown field: %v, want automation.unknown_field", appErr)
	}

	list, err := s.a.Store.Automations.List(ctx, s.ws, s.lines, nil, 0, 10)
	if err != nil || list.Total != 1 || list.Items[0].Name != first.Name {
		t.Errorf("automations after the checks: %+v %v, want only the first, unchanged", list, err)
	}

	if _, appErr := s.a.CheckAutomation(ctx, s.ws, twin, s.clerk); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Errorf("a member who may not manage automations checked one: %v, want forbidden", appErr)
	}
}

func TestRowCreatedWithNoConditionsOnABusyTableIsWarnedOf(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if w := s.a.automationWarnings(ctx, auto); len(w) != 0 {
		t.Fatalf("warnings %+v on a quiet table, want none", w)
	}

	tableName, err := s.a.Store.Workspace.GetTableName(s.lines)
	if err != nil {
		t.Fatal(err)
	}

	for i := range model.AutomationBusyRows {
		if _, err := s.db.Exec("INSERT INTO `"+tableName+"` (id, name, created_at) VALUES (?, ?, ?)", model.NewID(), fmt.Sprint("Busy ", i), time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}

	w := s.a.automationWarnings(ctx, auto)
	if len(w) != 1 || w[0].Code != model.AutomationWarnBusyTable || w[0].Count < model.AutomationBusyRows {
		t.Errorf("warnings %+v, want the busy table", w)
	}
}

func TestATesterSeesNoMessageForARowOrFieldHiddenFromThem(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}} at {{f:"+s.price+"}}")

	got, appErr := s.a.TestAutomation(context.Background(), s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0]}, s.clerk)
	if appErr == nil || appErr.ID != "automation.field_hidden" || got != nil {
		t.Errorf("the clerk testing with the price hidden from them: %+v %v, want automation.field_hidden", got, appErr)
	}
}

func TestSavingAnothersAutomationMakesTheEditorItsOwner(t *testing.T) {
	s := newAutomationScene(t)
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	edited := *auto
	edited.Name = "Edited by the clerk"
	saved, appErr := s.a.SaveAutomation(context.Background(), s.ws, edited, s.clerk)
	if appErr != nil || saved.OwnerID != s.clerk.ID {
		t.Fatalf("saved %+v %v, want the clerk as owner, so the message posts as its author", saved, appErr)
	}

	if !slices.Contains(s.changes(auto), model.AutomationDidTakeOver) {
		t.Errorf("changes %v, want the change of owner logged", s.changes(auto))
	}
}

func TestASaveFromAPageOpenedBeforeAnotherSaveIsRefused(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	opened := *s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	renamed := opened
	renamed.Name = "Renamed in the first tab"
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, renamed, s.boss); appErr != nil {
		t.Fatalf("first save: %v", appErr)
	}

	if _, err := s.db.Exec(`UPDATE workspace_automations SET updated_at = updated_at + 1 WHERE id = ?`, opened.ID); err != nil {
		t.Fatal(err)
	}

	stale := opened
	stale.Actions = []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: json.RawMessage(`{"channel_id":"` + s.channel + `","template":"Other"}`)}}
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, stale, s.boss); appErr == nil || appErr.ID != "automation.changed" || appErr.Status != http.StatusConflict {
		t.Fatalf("a save from the page opened before got %v, want automation.changed 409", appErr)
	}

	current, appErr := s.a.GetAutomation(ctx, s.ws, opened.ID, s.boss)
	if appErr != nil || current.Name != renamed.Name {
		t.Fatalf("kept %+v %v, want the first tab's name", current, appErr)
	}

	current.Name = "Saved again after a reload"
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, *current, s.boss); appErr != nil {
		t.Errorf("a save from the reloaded page: %v", appErr)
	}

	unseen := *current
	unseen.UpdatedAt = 0
	if _, appErr := s.a.SaveAutomation(ctx, s.ws, unseen, s.boss); appErr != nil {
		t.Errorf("a save that names no time it was read at: %v", appErr)
	}
}

func TestRunHistoryHidesWhatTheViewerMayNotSee(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.grantClerk(model.PermissionManageAutomations)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	if err := s.a.Store.Automations.AddRun(ctx, model.AutomationRun{
		ID: model.NewID(), AutomationID: auto.ID, WorkspaceID: s.ws, AutomationVersion: 1, EventID: "e", RowID: s.lineIDs[2],
		RowIDs: []string{s.lineIDs[2]}, RowsCount: 1, Status: model.AutomationRunDone, CreatedAt: time.Now().Unix(),
		Steps: []model.AutomationStep{{Type: model.AutomationActionChatPost, Status: model.AutomationRunDone, Output: "New Line 2.1", ChannelID: s.channel}},
	}); err != nil {
		t.Fatal(err)
	}

	boss, appErr := s.a.ListAutomationRuns(ctx, s.ws, auto.ID, "", 0, 10, s.boss)
	if appErr != nil || boss.Items[0].Steps[0].Output == "" || boss.Items[0].RowName == "" {
		t.Errorf("the boss's history %+v %v, want the message and row", boss, appErr)
	}

	clerk, appErr := s.a.ListAutomationRuns(ctx, s.ws, auto.ID, "", 0, 10, s.clerk)
	if appErr != nil || clerk.Items[0].Steps[0].Output != "" || clerk.Items[0].RowName != "" {
		t.Errorf("the clerk's history %+v %v, want the message and row name of a row hidden from them left out", clerk, appErr)
	}
}

func TestACalculatedFieldCannotStartAnAutomation(t *testing.T) {
	s := newAutomationScene(t)
	raw, _ := json.Marshal(map[string]any{"field": s.amount, "to": []string{"10"}})
	post, _ := json.Marshal(model.AutomationChatPost{ChannelID: s.channel, Template: "{{f:name}}"})
	_, appErr := s.a.SaveAutomation(context.Background(), s.ws, model.Automation{
		Name: "Amount", ScopeType: model.AutomationScopeTable, ScopeID: s.lines, TriggerType: model.AutomationTriggerFieldChanged, TriggerConfig: raw,
		Actions: []model.AutomationAction{{Type: model.AutomationActionChatPost, Config: post}},
	}, s.boss)
	if appErr == nil || appErr.ID != "automation.computed_trigger" {
		t.Errorf("a calculated trigger field: %v, want automation.computed_trigger", appErr)
	}
}
