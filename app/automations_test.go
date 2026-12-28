// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestFieldChangeFiresOnlyWhenTheValueBecomesOneOfTheValues(t *testing.T) {
	cfg, _ := json.Marshal(model.AutomationFieldChange{Field: "status", To: []string{"done", "closed"}})
	auto := &model.Automation{TriggerType: model.AutomationTriggerFieldChanged, TriggerConfig: cfg}
	event := &model.AutomationEvent{
		Kind:   model.AutomationEventRowUpdated,
		RowIDs: []string{"open-to-done", "done-to-closed", "done-to-open", "nil-to-done", "other-field"},
		Changes: map[string]map[string]model.AutomationChange{
			"open-to-done":   {"status": {Old: "open", New: "done"}},
			"done-to-closed": {"status": {Old: "done", New: "closed"}},
			"done-to-open":   {"status": {Old: "done", New: "open"}},
			"nil-to-done":    {"status": {Old: nil, New: "done"}},
			"other-field":    {"priority": {Old: "low", New: "done"}},
		},
	}

	got := automationMatch(auto, event)
	if want := []string{"open-to-done", "nil-to-done"}; !slices.Equal(got, want) {
		t.Errorf("matched %v, want %v", got, want)
	}

	event.Kind = model.AutomationEventRowCreated
	if got := automationMatch(auto, event); len(got) != 0 {
		t.Errorf("a created event matched %v for a field change", got)
	}
}

func TestARowCreatedTriggerMatchesOnlyCreatedRows(t *testing.T) {
	auto := &model.Automation{TriggerType: model.AutomationTriggerRowCreated}

	if got := automationMatch(auto, &model.AutomationEvent{Kind: model.AutomationEventRowCreated, RowIDs: []string{"a", "b"}}); len(got) != 2 {
		t.Errorf("created rows matched %v, want both", got)
	}

	if got := automationMatch(auto, &model.AutomationEvent{Kind: model.AutomationEventRowUpdated, RowIDs: []string{"a"}}); len(got) != 0 {
		t.Errorf("an update matched %v", got)
	}
}

func TestARowsTextCannotMentionOrLinkInAnAutomationMessage(t *testing.T) {
	r := &automationRender{
		auto:  &model.Automation{Name: "Watch"},
		rows:  []map[string]any{{"id": "r1"}},
		texts: []map[string]string{{"name": "@all [x](javascript:alert(1)) <b>", "empty": " "}},
		link:  "https://example.com/projects/ws/grid/t/view/v",
	}

	got := r.message("@here New {{f:name}} / {{ f:empty }} / {{f:gone}} {{link}}", 0)
	if mentions := extractMentions(got); len(mentions) != 1 || mentions[0].Handle != "here" {
		t.Errorf("mentions in %q: %+v, want only the template's @here", got, mentions)
	}

	for _, bad := range []string{"[x](", "<b>"} {
		if strings.Contains(got, bad) {
			t.Errorf("message %q keeps %q unescaped", got, bad)
		}
	}

	if !strings.Contains(got, "/ — / —") || !strings.HasSuffix(got, "view/v?task=r1") {
		t.Errorf("message %q, want dashes for blank values and the row link", got)
	}

	if fields := templateFields("{{f:name}} {{ f:price }} {{link}} {{f:name}}"); !slices.Equal(fields, []string{"name", "price"}) {
		t.Errorf("template fields %v", fields)
	}
}
