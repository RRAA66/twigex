// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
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
