// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"strings"
	"testing"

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
