// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func (s *automationScene) turnAutomationsOff() {
	s.a.ConfigStore.Config.FeatureFlags.Automations = model.NewBool(false)
	s.a.Store.Workspace.SetAutomationsOn(false)
}

func (s *automationScene) eventCount() int {
	s.t.Helper()

	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM workspace_automation_events WHERE table_id = ?`, s.lines).Scan(&n); err != nil {
		s.t.Fatal(err)
	}

	return n
}

func (s *automationScene) eventStatus(id string) string {
	s.t.Helper()

	e, err := s.a.Store.Automations.GetEvent(context.Background(), id)
	if err != nil {
		s.t.Fatal(err)
	}

	return e.Status
}

func TestASaveRecordsNoEventWithAutomationsOff(t *testing.T) {
	s := newAutomationScene(t)
	s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	s.turnAutomationsOff()

	s.task(s.lines, "Fresh line")

	if n := s.eventCount(); n != 0 {
		t.Fatalf("%d events, want none with automations off", n)
	}
}

func TestASaveRecordsAnEventWithAutomationsOn(t *testing.T) {
	s := newAutomationScene(t)
	s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")

	s.task(s.lines, "Fresh line")

	if n := s.eventCount(); n != 1 {
		t.Fatalf("%d events, want one", n)
	}
}

func TestTheEngineLeavesQueuedEventsAloneWithAutomationsOff(t *testing.T) {
	s := newAutomationScene(t)
	auto := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	event := s.event([]string{s.lineIDs[0]}, 0, "")
	s.turnAutomationsOff()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.a.startAutomations(ctx)

	if err := s.a.sweepAutomations(ctx); err != nil {
		t.Fatal(err)
	}

	time.Sleep(2 * automationTick)

	if status := s.eventStatus(event.ID); status != model.AutomationEventPending {
		t.Fatalf("event %s, want it left pending", status)
	}

	if runs := s.runs(auto.ID); len(runs) != 0 {
		t.Fatalf("runs %+v, want none", runs)
	}

	if n := s.posts(); n != 0 {
		t.Fatalf("%d posts, want none", n)
	}
}

func TestTheEngineTakesQueuedEventsWithAutomationsOn(t *testing.T) {
	s := newAutomationScene(t)
	s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New {{f:name}}")
	event := s.event([]string{s.lineIDs[0]}, 0, "")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.a.startAutomations(ctx)

	deadline := time.Now().Add(5 * time.Second)
	for s.eventStatus(event.ID) == model.AutomationEventPending {
		if time.Now().After(deadline) {
			t.Fatal("the dispatcher never took the event")
		}

		time.Sleep(50 * time.Millisecond)
	}
}
