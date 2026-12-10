// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import "testing"

var operatorHeaders = []WorkspaceHeaders{
	{Name: "note", HeaderType: "TEXT", HeaderUsage: "text"},
	{Name: "amount", HeaderType: "DECIMAL", HeaderUsage: "decimal"},
	{Name: "due_date", HeaderType: "DATE", HeaderUsage: "default_date"},
	{Name: "created_at", HeaderType: "BIGINT", HeaderUsage: "default_date"},
	{Name: "total", HeaderType: "TEXT", HeaderUsage: "calculations"},
	{Name: "owner", HeaderType: "TEXT", HeaderUsage: "link", LinkedID: "t1", ParentTableID: "t2"},
}

func TestCheckFilterConditionRefusesWhatAFieldCannotTake(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter Filter
		bad    bool
		value  bool
	}{
		{"is on text", Filter{Field: "note", Operator: "is", Value: "x"}, false, false},
		{"old is on a number", Filter{Field: "amount", Operator: "is", Value: "5"}, false, false},
		{"contains on text", Filter{Field: "note", Operator: "contains", Value: "x"}, false, false},
		{"contains on a number", Filter{Field: "amount", Operator: "contains", Value: "x"}, true, false},
		{"greater on a number", Filter{Field: "amount", Operator: "greater_than", Value: "5.5"}, false, false},
		{"greater on text", Filter{Field: "note", Operator: "greater_than", Value: "5"}, true, false},
		{"greater with a word", Filter{Field: "amount", Operator: "greater_than", Value: "five"}, true, true},
		{"between without an end", Filter{Field: "amount", Operator: "between", Value: "1"}, true, true},
		{"between", Filter{Field: "amount", Operator: "between", Value: "1", Value2: "9"}, false, false},
		{"before a day", Filter{Field: "due_date", Operator: "before", Value: "2026-01-10"}, false, false},
		{"before a bad day", Filter{Field: "due_date", Operator: "before", Value: "10.01.2026"}, true, true},
		{"before on a number", Filter{Field: "amount", Operator: "before", Value: "2026-01-10"}, true, false},
		{"date operator on a moment", Filter{Field: "created_at", Operator: "before", Value: "2026-01-10"}, true, false},
		{"contains on a calculation", Filter{Field: "total", Operator: "contains", Value: "x"}, false, false},
		{"greater on a calculation", Filter{Field: "total", Operator: "greater_than", Value: "1"}, false, false},
		{"contains on a link", Filter{Field: "owner", Operator: "contains", Value: "x"}, true, false},
		{"is set on a link", Filter{Field: "owner", Operator: "is_set"}, false, false},
		{"an operator nobody knows", Filter{Field: "note", Operator: "resembles", Value: "x"}, true, false},
		{"upper case", Filter{Field: "note", Operator: "CONTAINS", Value: "x"}, false, false},
		{"a field the table lacks", Filter{Field: "nope", Operator: "resembles", Value: "x"}, false, false},
		{"no operator", Filter{Field: "note"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckFilterCondition(tc.filter, operatorHeaders)

			if (got != nil) != tc.bad {
				t.Fatalf("got %v, want bad=%v", got, tc.bad)
			}

			if got != nil && got.Value != tc.value {
				t.Errorf("value problem = %v, want %v", got.Value, tc.value)
			}
		})
	}
}

func TestCheckFiltersLooksInGroupsToo(t *testing.T) {
	payload := FilterPayload{Groups: []FilterGroup{{Filters: []Filter{{Field: "note", Operator: "resembles"}}}}}

	if payload.CheckFilters(operatorHeaders) == nil {
		t.Error("a condition inside a group was not checked")
	}
}

func TestARollupTakesTheOperatorsOfWhatItGives(t *testing.T) {
	rollup := func(result string) []WorkspaceHeaders {
		return []WorkspaceHeaders{{Name: "r", HeaderType: "TEXT", HeaderUsage: "calculations", Formula: &FormulaSpec{Type: FormulaRollup}, RollupResult: result}}
	}

	for _, tc := range []struct {
		name   string
		result string
		filter Filter
		bad    bool
	}{
		{"before on a date rollup", "date", Filter{Field: "r", Operator: "before", Value: "2026-01-10"}, false},
		{"between on a date rollup", "date", Filter{Field: "r", Operator: "between", Value: "2026-01-01", Value2: "2026-02-01"}, false},
		{"a word on a date rollup", "date", Filter{Field: "r", Operator: "before", Value: "soon"}, true},
		{"contains on a text rollup", "text", Filter{Field: "r", Operator: "contains", Value: "x"}, false},
		{"greater on a text rollup", "text", Filter{Field: "r", Operator: "greater_than", Value: "5"}, true},
		{"greater on a number rollup", "number", Filter{Field: "r", Operator: "greater_than", Value: "5"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckFilterCondition(tc.filter, rollup(tc.result)); (got != nil) != tc.bad {
				t.Fatalf("got %v, want bad=%v", got, tc.bad)
			}
		})
	}
}
