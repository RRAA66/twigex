// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

// dmAutomation saves an automation of the boss on the lines that sends a
// direct message to the people of personField and to userIDs, and turns
// it on.
func (s *automationScene) dmAutomation(personField string, userIDs []string, template string) *model.Automation {
	s.t.Helper()

	cfg, _ := json.Marshal(model.AutomationDirectMessage{PersonField: personField, UserIDs: userIDs, Template: template})
	saved, appErr := s.a.SaveAutomation(context.Background(), s.ws, model.Automation{
		Name: "Lines", ScopeType: model.AutomationScopeTable, ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated,
		TriggerConfig: json.RawMessage("{}"), Actions: []model.AutomationAction{{Type: model.AutomationActionDirectMessage, Config: cfg}},
	}, s.boss)
	if appErr != nil {
		s.t.Fatalf("save automation: %v", appErr)
	}

	if saved, appErr = s.a.SetAutomationState(context.Background(), s.ws, saved.ID, model.AutomationStateOn, s.boss); appErr != nil {
		s.t.Fatalf("turn on: %v", appErr)
	}

	return saved
}

// directMessages gives the messages of the boss in their direct messages
// with the user.
func (s *automationScene) directMessages(user model.User) []string {
	s.t.Helper()

	channel, err := s.a.Store.Channels.GetDirectMessage(s.boss.ID, user.ID)
	if err != nil || channel == nil {
		return nil
	}

	rows, err := s.db.Query(`SELECT message FROM posts WHERE channel_id = ? AND user_id = ? ORDER BY created_at`, channel.ID, s.boss.ID)
	if err != nil {
		s.t.Fatal(err)
	}

	defer rows.Close()
	var messages []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			s.t.Fatal(err)
		}

		messages = append(messages, m)
	}

	return messages
}

func (s *automationScene) runOn(auto *model.Automation, rowIDs []string) model.AutomationRun {
	s.t.Helper()
	ctx := context.Background()

	if err := s.a.dispatchAutomationEvent(ctx, s.event(rowIDs, 0, "")); err != nil {
		s.t.Fatal(err)
	}

	run, err := s.a.Store.Automations.ClaimRun(ctx, 1<<62)
	if err != nil || run == nil {
		s.t.Fatalf("claim the run: %v %v", run, err)
	}

	s.a.executeAutomationRun(ctx, run)

	return s.runs(auto.ID)[0]
}

func receiversOf(run model.AutomationRun) map[string]string {
	got := map[string]string{}
	for _, r := range run.Steps[0].Receivers {
		got[r.UserID] = strings.TrimSuffix(r.Status+" "+r.Error, " ")
	}

	return got
}

func TestADirectMessageGoesToThePersonFieldAndFixedPeopleWhoMaySeeTheRow(t *testing.T) {
	s := newAutomationScene(t)
	hidden := s.lineIDs[2]
	s.set(s.boss, s.lines, hidden, "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "Assigned: {{f:name}}")

	run := s.runOn(auto, []string{hidden})
	if run.Status != model.AutomationRunDone {
		t.Fatalf("run %s (%s), want done as one receiver got it", run.Status, run.Error)
	}

	want := map[string]string{s.clerk.ID: "skipped cannot_see", s.viewer.ID: "done"}
	if got := receiversOf(run); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("receivers %v, want %v", got, want)
	}

	if got := s.directMessages(s.viewer); len(got) != 1 || got[0] != "Assigned: Line 2.1" {
		t.Errorf("the viewer got %q, want the line's message", got)
	}

	if got := s.directMessages(s.clerk); len(got) != 0 {
		t.Errorf("the clerk, who may not see the line, got %q", got)
	}
}

func TestADirectMessageShowingAFieldHiddenFromTheAssigneeSkipsOnlyThem(t *testing.T) {
	s := newAutomationScene(t)
	seen := s.lineIDs[0]
	s.set(s.boss, s.lines, seen, "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "{{f:name}} at {{f:"+s.price+"}}")

	run := s.runOn(auto, []string{seen})
	want := map[string]string{s.clerk.ID: "skipped cannot_see", s.viewer.ID: "done"}
	if got := receiversOf(run); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("receivers %v, want %v", got, want)
	}

	if got := s.directMessages(s.clerk); len(got) != 0 {
		t.Errorf("the clerk got the price hidden from them: %q", got)
	}
}

func TestADirectMessageNoReceiverMaySeeIsSkipped(t *testing.T) {
	s := newAutomationScene(t)
	s.set(s.boss, s.lines, s.lineIDs[2], "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", nil, "{{f:name}}")

	run := s.runOn(auto, []string{s.lineIDs[2]})
	if run.Status != model.AutomationRunSkipped || run.Error != "receivers_blocked:1" {
		t.Errorf("run %s (%s), want skipped with receivers_blocked:1", run.Status, run.Error)
	}
}

func TestADirectMessageToADeactivatedPersonSkipsThemAndOthersStillGetIt(t *testing.T) {
	s := newAutomationScene(t)
	s.set(s.boss, s.lines, s.lineIDs[0], "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "{{f:name}}")
	s.deactivate(s.clerk)

	run := s.runOn(auto, []string{s.lineIDs[0]})
	want := map[string]string{s.clerk.ID: "skipped receiver_inactive", s.viewer.ID: "done"}
	if got := receiversOf(run); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("receivers %v, want %v", got, want)
	}
}

func TestADirectMessageForManyRowsIsOneSummaryPerPersonOfTheirRows(t *testing.T) {
	s := newAutomationScene(t)
	var rows []string
	for i := range model.AutomationBatchAbove + 1 {
		row := s.task(s.lines, fmt.Sprintf("Bulk %02d", i))
		if i < 3 {
			s.set(s.boss, s.lines, row, "assignee", s.viewer.ID)
		}

		rows = append(rows, row)
	}

	auto := s.dmAutomation("assignee", []string{s.boss.ID}, "{{f:name}}")
	run := s.runOn(auto, rows)
	if run.Status != model.AutomationRunDone {
		t.Fatalf("run %s (%s), want done", run.Status, run.Error)
	}

	viewer := s.directMessages(s.viewer)
	if len(viewer) != 1 || !strings.Contains(viewer[0], "3") || strings.Contains(viewer[0], "Bulk 03") {
		t.Errorf("the viewer got %q, want one summary of their 3 rows", viewer)
	}

	self := s.directMessages(s.boss)
	if len(self) != 1 || !strings.Contains(self[0], fmt.Sprint(len(rows))) {
		t.Errorf("the boss got %q, want one summary of all %d rows", self, len(rows))
	}
}

func TestADirectMessageRunQueuedAgainSendsOnlyToThoseNotDoneYet(t *testing.T) {
	s := newAutomationScene(t)
	ctx := context.Background()
	s.set(s.boss, s.lines, s.lineIDs[0], "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "{{f:name}}")

	run := s.runOn(auto, []string{s.lineIDs[0]})
	run.Status, run.Steps[0].Status = model.AutomationRunRunning, model.AutomationRunRunning
	run.Steps[0].Receivers[1].Status = model.AutomationRunRunning
	if _, err := s.db.Exec(`UPDATE workspace_automation_runs SET status = ?, started_at = ? WHERE id = ?`, run.Status, run.StartedAt, run.ID); err != nil {
		t.Fatal(err)
	}

	if err := s.a.runAutomationActions(ctx, auto, &run); err != nil {
		t.Fatal(err)
	}

	if a, b := len(s.directMessages(s.clerk)), len(s.directMessages(s.viewer)); a != 1 || b != 1 {
		t.Errorf("the clerk got %d and the viewer %d messages, want one each", a, b)
	}
}

func TestADirectMessageIsCheckedOnSave(t *testing.T) {
	s := newAutomationScene(t)
	gone := createRealUser(t, s.a, "gone", model.SystemUserRoleId)
	s.deactivate(gone)

	many := make([]string, model.AutomationMaxReceivers+1)
	for i := range many {
		many[i] = model.NewID()
	}

	cases := map[string]struct {
		cfg  model.AutomationDirectMessage
		want string
	}{
		"no one":            {model.AutomationDirectMessage{Template: "x"}, "automation.no_receivers"},
		"not a person":      {model.AutomationDirectMessage{PersonField: s.price, Template: "x"}, "automation.invalid_person_field"},
		"no such field":     {model.AutomationDirectMessage{PersonField: "nope", Template: "x"}, "automation.invalid_person_field"},
		"unknown person":    {model.AutomationDirectMessage{UserIDs: []string{model.NewID()}, Template: "x"}, "automation.invalid_receiver"},
		"deactivated":       {model.AutomationDirectMessage{UserIDs: []string{gone.ID}, Template: "x"}, "automation.invalid_receiver"},
		"too many":          {model.AutomationDirectMessage{UserIDs: many, Template: "x"}, "automation.too_many_receivers"},
		"unknown kind":      {model.AutomationDirectMessage{UserIDs: []string{s.viewer.ID}, Template: "x"}, "automation.invalid_action"},
		"empty message":     {model.AutomationDirectMessage{UserIDs: []string{s.viewer.ID}}, "automation.invalid_template"},
		"hidden from owner": {model.AutomationDirectMessage{UserIDs: []string{s.viewer.ID}, Template: "{{f:" + s.price + "}}"}, "automation.field_hidden"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			kind, owner := model.AutomationActionDirectMessage, s.boss
			if name == "unknown kind" {
				kind = "email.send"
			}

			if name == "hidden from owner" {
				s.grantClerk(model.PermissionManageAutomations)
				owner = s.clerk
			}

			cfg, _ := json.Marshal(c.cfg)
			_, appErr := s.a.SaveAutomation(context.Background(), s.ws, model.Automation{
				Name: "DM", ScopeType: model.AutomationScopeTable, ScopeID: s.lines, TriggerType: model.AutomationTriggerRowCreated,
				Actions: []model.AutomationAction{{Type: kind, Config: cfg}},
			}, owner)
			if appErr == nil || appErr.ID != c.want {
				t.Errorf("save: %v, want %s", appErr, c.want)
			}
		})
	}
}

func TestADirectMessageTestNamesTheReceiversWhoCannotSeeIt(t *testing.T) {
	s := newAutomationScene(t)
	s.set(s.boss, s.lines, s.lineIDs[2], "assignee", s.clerk.ID)
	auto := s.dmAutomation("assignee", []string{s.viewer.ID}, "{{f:name}}")

	got, appErr := s.a.TestAutomation(context.Background(), s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[2], Send: true}, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if got.Sent || len(got.Blocked) != 1 || got.MembersChecked != 3 {
		t.Errorf("test %+v, want the clerk blocked of 3 readers and nothing sent", got)
	}

	if n := len(s.directMessages(s.viewer)); n != 0 {
		t.Errorf("the viewer got %d test messages while another receiver is blocked", n)
	}

	got, appErr = s.a.TestAutomation(context.Background(), s.ws, model.AutomationTest{Automation: *auto, RowID: s.lineIDs[0], Send: false}, s.boss)
	if appErr != nil || len(got.Blocked) != 0 || got.Message != "Line 1.1" {
		t.Errorf("test of a line everyone sees: %+v %v", got, appErr)
	}
}

// projectTrace gives what a run could have changed about a row for its
// people: the row as stored, the automation events of saves runs made and
// the project notifications of the users.
func (s *automationScene) projectTrace(rowID string, users ...model.User) string {
	s.t.Helper()

	row, err := s.a.Store.Workspace.GetTableRowByID(s.tableName(s.lines), rowID)
	if err != nil {
		s.t.Fatal(err)
	}

	var events int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM workspace_automation_events WHERE table_id = ? AND origin_run_id <> ''`, s.lines).Scan(&events); err != nil {
		s.t.Fatal(err)
	}

	notified := map[string]int{}
	for _, u := range users {
		var n int
		err := s.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE receiver = ? AND app = ?`, u.ID, model.AppProjects).Scan(&n)
		if err != nil {
			s.t.Fatal(err)
		}

		notified[u.ID] = n
	}

	return fmt.Sprint(row, events, notified)
}

func TestAMessageAddsNoOneToTheRowNorSubscribesThemToIt(t *testing.T) {
	s := newAutomationScene(t)
	row := s.lineIDs[0]
	s.set(s.boss, s.lines, row, "assignee", s.viewer.ID)

	dm := s.dmAutomation("assignee", []string{s.clerk.ID}, "Assigned: {{f:name}} {{link}}")
	before := s.projectTrace(row, s.viewer, s.clerk)
	if run := s.runOn(dm, []string{row}); run.Status != model.AutomationRunDone || len(s.directMessages(s.clerk)) != 1 {
		t.Fatalf("direct message run %s (%s), want done and sent", run.Status, run.Error)
	}

	if after := s.projectTrace(row, s.viewer, s.clerk); after != before {
		t.Errorf("after the direct message: %s, want the row, its events and notifications as before: %s", after, before)
	}

	if _, err := s.db.Exec(`UPDATE workspace_automations SET state = ? WHERE id = ?`, model.AutomationStatePaused, dm.ID); err != nil {
		t.Fatal(err)
	}

	post := s.automation(model.AutomationTriggerRowCreated, map[string]any{}, "New: {{f:name}} {{link}}")
	if run := s.runOn(post, []string{row}); run.Status != model.AutomationRunDone {
		t.Fatalf("channel post run %s (%s), want done", run.Status, run.Error)
	}

	if after := s.projectTrace(row, s.viewer, s.clerk); after != before {
		t.Errorf("after the channel post: %s, want the row, its events and notifications as before: %s", after, before)
	}
}
