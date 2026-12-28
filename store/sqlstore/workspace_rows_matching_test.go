// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

// The filters below are built as the app's rowScopeFilter builds them.

func ownerFilter(userID string) model.SQLFilter {
	return model.SQLFilter{SQL: "`assignee` = ?", Args: []any{userID}}
}

func recordLimit(allowed string, bothDirections bool) model.SQLFilter {
	outside := "link.table_item_id = main.id AND link.parent_table_item_id NOT IN (?)"
	args := []any{allowed}
	if bothDirections {
		outside = "(" + outside + ") OR (link.parent_table_item_id = main.id AND link.table_item_id NOT IN (?))"
		args = append(args, allowed)
	}

	return model.SQLFilter{SQL: "NOT EXISTS (SELECT 1 FROM `" + filterLinkTable + "` AS link WHERE " + outside + ")", Args: args}
}

func rowRule(w *workspaceRepository, field string, recordIDs ...string) model.SQLFilter {
	filters := make([]model.Filter, 0, len(recordIDs))
	for _, id := range recordIDs {
		filters = append(filters, model.Filter{Field: field, Operator: "is", Value: id, OperatorBetween: "OR"})
	}

	return w.BuildFilterSQLInline(flat(filters...), filterHeaders, nil, filterTableNames)
}

func setupRowsMatching(t *testing.T) *workspaceRepository {
	t.Helper()
	w := setupFilterTables(t)
	mustExec(t, "INSERT INTO `"+filterParentTable+"` (id, name, deleted_at) VALUES ('p2', 'Other', 0)")
	mustExec(t, "UPDATE `"+filterTaskTable+"` SET assignee = 'u1' WHERE id IN ('t1', 't2')")
	mustExec(t, "INSERT INTO `"+filterLinkTable+"` (id, table_id, table_item_id, parent_table_id, parent_table_item_id) VALUES "+
		"('l2', 'task-table', 't2', 'parent-table', 'p2'), "+
		"('l3', 'task-table', 't3', 'parent-table', 'p1'), "+
		"('l4', 'task-table', 't3', 'parent-table', 'p2'), "+
		"('l5', 'parent-table', 'p2', 'task-table', 't4')")
	return w
}

func matchingIDs(t *testing.T, w *workspaceRepository, filter model.SQLFilter) []string {
	t.Helper()
	got, err := w.RowsMatching(context.Background(), filterTaskTable, []string{"t1", "t2", "t3", "t4"}, filter)
	if err != nil {
		t.Fatalf("RowsMatching %q: %v", filter.SQL, err)
	}

	ids := make([]string, 0, len(got))
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func TestRowsMatchingRecordLimitKeepsRowsLinkedOnlyInside(t *testing.T) {
	w := setupRowsMatching(t)

	if got := matchingIDs(t, w, recordLimit("p1", false)); !slices.Equal(got, []string{"t1", "t4"}) {
		t.Errorf("one direction = %v, want t1 (only p1) and t4 (no link of its own)", got)
	}
	if got := matchingIDs(t, w, recordLimit("p1", true)); !slices.Equal(got, []string{"t1"}) {
		t.Errorf("both directions = %v, want t1; t4 is linked from p2 the other way", got)
	}
}

func TestRowsMatchingRowRuleMatchesAnyListedRecord(t *testing.T) {
	w := setupRowsMatching(t)

	if got := matchingIDs(t, w, rowRule(w, "project", "p2")); !slices.Equal(got, []string{"t2", "t3"}) {
		t.Errorf("rule on p2 = %v, want t2 and t3", got)
	}
	if got := matchingIDs(t, w, rowRule(w, "project", "p1", "p2")); !slices.Equal(got, []string{"t1", "t2", "t3"}) {
		t.Errorf("rule on p1 or p2 = %v, want t1, t2 and t3", got)
	}
}

func TestRowsMatchingAppliesEveryScopeTogether(t *testing.T) {
	w := setupRowsMatching(t)

	scope := ownerFilter("u1").And(rowRule(w, "project", "p1", "p2")).And(recordLimit("p1", true))
	if got := matchingIDs(t, w, scope); !slices.Equal(got, []string{"t1"}) {
		t.Errorf("owner, rule and limit = %v, want t1", got)
	}

	if got := matchingIDs(t, w, ownerFilter("u2").And(recordLimit("p1", false))); len(got) != 0 {
		t.Errorf("another owner = %v, want none", got)
	}

	limitIDs := model.SQLFilter{SQL: "main.id IN (?,?)", Args: []any{"t2", "t3"}}
	if got := matchingIDs(t, w, limitIDs.And(rowRule(w, "project", "p2"))); !slices.Equal(got, []string{"t2", "t3"}) {
		t.Errorf("listed rows with a rule = %v, want t2 and t3", got)
	}
}

func TestRowsMatchingOnlyAnswersForTheAskedRows(t *testing.T) {
	w := setupRowsMatching(t)

	got, err := w.RowsMatching(context.Background(), filterTaskTable, []string{"t2"}, model.SQLFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got["t2"] {
		t.Errorf("rows = %v, want only t2", got)
	}

	if _, err := w.RowsMatching(context.Background(), "bad`name", []string{"t1"}, model.SQLFilter{}); err == nil {
		t.Error("a table name that is not a name was queried")
	}
}

func TestRowsMatchingEachGivesEveryFilterItsOwnRowsAsRowsMatchingDoes(t *testing.T) {
	w := setupRowsMatching(t)
	ids := []string{"t1", "t2", "t3", "t4"}

	filters := []model.SQLFilter{ownerFilter("u1"), recordLimit("p1", true), rowRule(w, "project", "p2"), {SQL: "1 = 0"}, ownerFilter("nobody")}
	for range 600 {
		filters = append(filters, ownerFilter("u1"))
	}

	got, err := w.RowsMatchingEach(context.Background(), filterTaskTable, ids, filters)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != len(filters) {
		t.Fatalf("%d results for %d filters", len(got), len(filters))
	}

	for i, filter := range filters {
		want := matchingIDs(t, w, filter)
		have := slices.Sorted(maps.Keys(got[i]))
		if !slices.Equal(have, want) {
			t.Errorf("filter %d %q = %v, want %v", i, filter.SQL, have, want)
		}
	}
}

func TestRowsMatchingEachTakesAFilterWithMoreArgsThanAStatementHolds(t *testing.T) {
	w := setupRowsMatching(t)
	ids := []string{"t1", "t2", "t3", "t4"}

	values := make([]string, 20001)
	args := make([]any, len(values))
	for i := range values {
		values[i], args[i] = "?", "u1"
	}

	big := model.SQLFilter{SQL: "`assignee` IN (" + strings.Join(values, ", ") + ")", Args: args}
	got, err := w.RowsMatchingEach(context.Background(), filterTaskTable, ids, []model.SQLFilter{big})
	if err != nil {
		t.Fatalf("one filter of %d args: %v", len(args), err)
	}

	if have, want := slices.Sorted(maps.Keys(got[0])), matchingIDs(t, w, ownerFilter("u1")); !slices.Equal(have, want) {
		t.Errorf("rows %v, want %v", have, want)
	}
}
