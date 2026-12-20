// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func TestTaskExportCellsReadLikeTheReport(t *testing.T) {
	riga, err := time.LoadLocation("Europe/Riga")
	if err != nil {
		t.Skip("no time zone data")
	}

	e := &TaskExport{loc: riga, dateLayout: "02.01.2006", tableNames: map[string]string{"t-clients": "Clients"}}
	lookups := exportLookups{
		users: map[string]string{"u1": "Anna Berzina"},
		files: map[string]map[string][]string{"docs": {"task-1": {"b.pdf", "a.png"}}},
	}
	// 1790546400 is 2026-09-28 01:00 in Riga, 2026-09-27 22:00 UTC.
	for _, tc := range []struct {
		header model.WorkspaceHeaders
		value  interface{}
		want   string
	}{
		{model.WorkspaceHeaders{Name: "due_date"}, time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC), "28.09.2026"},
		{model.WorkspaceHeaders{Name: "due_date"}, "2026-09-28", "28.09.2026"},
		{model.WorkspaceHeaders{Name: "updated_at"}, "1790546400000", "28.09.2026"},
		{model.WorkspaceHeaders{Name: "due_date"}, nil, ""},
		{model.WorkspaceHeaders{Name: "due_date"}, time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), "29.02.2028"},
		{model.WorkspaceHeaders{Name: "deadline", HeaderUsage: "date", HeaderType: "DATE"}, "2026-10-05", "05.10.2026"},
		{model.WorkspaceHeaders{Name: "deadline", HeaderUsage: "date", HeaderType: "DATE"}, time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), "05.10.2026"},
		{model.WorkspaceHeaders{Name: "assignee"}, "u1", "Anna Berzina"},
		{model.WorkspaceHeaders{Name: "owner", HeaderUsage: "assignee"}, "u1", "Anna Berzina"},
		{model.WorkspaceHeaders{Name: "status", SingleSelect: true}, &model.TaskOrderField{Name: "Done"}, "Done"},
		{model.WorkspaceHeaders{Name: "status", SingleSelect: true}, (*model.TaskOrderField)(nil), ""},
		{model.WorkspaceHeaders{Name: "project", LinkedID: "l1"}, []model.LinkedItem{{Name: "Alpha"}, {Name: "Beta"}}, "Alpha, Beta"},
		{model.WorkspaceHeaders{Name: "client", HeaderUsage: "master link"}, "t-clients", "Clients"},
		{model.WorkspaceHeaders{Name: "docs", HeaderUsage: "file"}, "", "b.pdf, a.png"},
		{model.WorkspaceHeaders{Name: "done", HeaderType: "TINYINT"}, "1", "true"},
		{model.WorkspaceHeaders{Name: "price", HeaderUsage: "decimal"}, "12.50", "12.50"},
		{model.WorkspaceHeaders{Name: "notes"}, nil, ""},
		{model.WorkspaceHeaders{Name: "notes"}, "a, \"quoted\" note", "a, \"quoted\" note"},
	} {
		row := map[string]interface{}{"id": "task-1", tc.header.Name: tc.value}
		if got := e.cell(tc.header, row, lookups); got != tc.want {
			t.Errorf("%s %v = %q, want %q", tc.header.Name, tc.value, got, tc.want)
		}
	}

	e.dateLayout = "01/02/2006"
	if got := e.cell(model.WorkspaceHeaders{Name: "due_date"}, map[string]interface{}{"due_date": time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)}, lookups); got != "09/28/2026" {
		t.Errorf("12h date = %q, want 09/28/2026", got)
	}
	if got := e.cell(model.WorkspaceHeaders{Name: "due_date"}, map[string]interface{}{"due_date": "2028-02-29"}, lookups); got != "02/29/2028" {
		t.Errorf("12h leap day = %q, want 02/29/2028", got)
	}
}

func TestTaskExportCellsNeverRunAsFormulas(t *testing.T) {
	for in, want := range map[string]string{
		`=HYPERLINK("http://x")`: `'=HYPERLINK("http://x")`,
		"+1+1":                   "'+1+1",
		"@SUM(A1)":               "'@SUM(A1)",
		"-2+3":                   "'-2+3",
		"-12.5":                  "-12.5",
		"Plain task":             "Plain task",
		"":                       "",
	} {
		if got := inertCell(in); got != want {
			t.Errorf("inertCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTaskExportFileNameIsTheWorkspaceWhenThereIsOne(t *testing.T) {
	e := &TaskExport{loc: time.UTC}
	one := model.WorkspaceTable{WorkspaceID: "w1", WorkspaceName: "Marketing"}
	other := model.WorkspaceTable{WorkspaceID: "w2", WorkspaceName: "Sales"}

	e.tables = []taskExportTable{{table: one}, {table: one}}
	if got := e.FileName(); !strings.HasPrefix(got, "Marketing ") || !strings.HasSuffix(got, ".csv") {
		t.Errorf("one workspace = %q", got)
	}
	e.tables = []taskExportTable{{table: one}, {table: other}}
	if got := e.FileName(); !strings.HasPrefix(got, "Task report ") {
		t.Errorf("two workspaces = %q", got)
	}
}

func TestTaskExportShowsCalculationsWithTheGridsDecimals(t *testing.T) {
	field := func(name string) model.FormulaArg { return model.FormulaArg{Type: "field", Value: name} }
	rollup := func(op string) *model.FormulaSpec {
		return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{{Type: "op", Value: op}}}
	}

	list := []model.WorkspaceHeaders{
		{Name: "qty", HeaderUsage: "number"},
		{Name: "price", HeaderUsage: "decimal"},
		{Name: "calc", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Type: "expression", Source: "[qty] * [price]"}},
		{Name: "amount", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Name: "PRODUCT", Args: []model.FormulaArg{field("qty"), field("price")}}},
		{Name: "plain", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Name: "SUM", Args: []model.FormulaArg{field("qty")}}},
		{Name: "rsum", HeaderUsage: "calculations", Formula: rollup("SUM")},
		{Name: "ravg", HeaderUsage: "calculations", Formula: rollup("AVERAGE")},
		{Name: "rcount", HeaderUsage: "calculations", Formula: rollup("COUNT")},
		{Name: "rjoin", HeaderUsage: "calculations", Formula: rollup("JOIN")},
	}

	e := &TaskExport{dateLayout: "02.01.2006"}
	lookups := exportLookups{twoDecimals: shownWithTwoDecimals(list)}
	for _, tc := range []struct {
		name  string
		value interface{}
		want  string
	}{
		{"calc", "102.5", "102.50"},
		{"calc", 27.5, "27.50"},
		{"amount", "7.5", "7.50"},
		{"plain", "7.5", "7.5"},
		{"rsum", "17", "17.00"},
		{"ravg", "3.5", "3.50"},
		{"rcount", "3", "3"},
		{"rjoin", "a, b", "a, b"},
		{"calc", "", ""},
		{"calc", "#DIV/0!", "#DIV/0!"},
	} {
		h := list[slices.IndexFunc(list, func(h model.WorkspaceHeaders) bool { return h.Name == tc.name })]
		if got := e.cell(h, map[string]interface{}{tc.name: tc.value}, lookups); got != tc.want {
			t.Errorf("%s %v = %q, want %q", tc.name, tc.value, got, tc.want)
		}
	}
}
