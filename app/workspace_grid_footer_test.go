// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/twigex/twigex/model"
)

func footerFixture() (*gridQuery, *tableCalculations, func(func(map[string]any) error) error) {
	fields := func(names ...string) []model.FormulaArg {
		args := make([]model.FormulaArg, len(names))
		for i, n := range names {
			args[i] = model.FormulaArg{Type: "field", Value: n}
		}

		return args
	}

	ws := &fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"qty":    {FieldType: "decimal"},
			"rate":   {FieldType: "decimal"},
			"margin": {FieldType: "decimal"},
			"due":    {FieldType: "date"},
			"amount": {FieldType: "calculations", Formula: expression("[qty] * [rate]")},
			"line":   {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "SUM", Args: fields("qty", "rate")}},
			"avg":    {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "AVERAGE", Args: fields("qty", "rate")}},
			"typed":  {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "SUM"}},
			"later":  {FieldType: "calculations", Formula: expression("[due] + 1")},
			"age":    {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "DATEDIF", Args: []model.FormulaArg{{Type: "const", Value: "2024-01-01"}, {Type: "field", Value: "due"}, {Type: "const", Value: `"D"`}}}},
			"today":  {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "TODAY"}},
			"ratio":  {FieldType: "calculations", Formula: &model.FormulaSpec{Name: "DIVIDE", Args: fields("qty", "rate")}},
		},
	}}
	a := &App{}
	a.Store.Workspace = ws

	headers := []model.WorkspaceHeaders{
		{Name: "qty", HeaderUsage: "decimal", DisplayName: "Qty"},
		{Name: "rate", HeaderUsage: "decimal", DisplayName: "Rate"},
		{Name: "margin", HeaderUsage: "decimal", DisplayName: "Margin %"},
		{Name: "due", HeaderType: "DATE", HeaderUsage: "date"},
		{Name: "amount", HeaderUsage: "calculations"},
		{Name: "line", HeaderUsage: "calculations"},
		{Name: "avg", HeaderUsage: "calculations"},
		{Name: "typed", HeaderUsage: "calculations"},
		{Name: "later", HeaderUsage: "calculations"},
		{Name: "age", HeaderUsage: "calculations"},
		{Name: "today", HeaderUsage: "calculations"},
		{Name: "ratio", HeaderUsage: "calculations"},
	}

	q := &gridQuery{headers: headers, isColumn: func(string) bool { return true }}
	stream := func(fn func(map[string]any) error) error {
		for i := 0; i < 250; i++ {
			row := map[string]any{"qty": "2.00", "rate": "1.50", "margin": "10", "typed": fmt.Sprint(i % 2), "due": "2024-01-05"}
			if i >= 200 {
				row["qty"], row["rate"] = "1.00", "0.25"
				row["due"] = nil
			}

			if err := fn(row); err != nil {
				return err
			}
		}

		return nil
	}

	return q, a.tableCalculationsOf(context.Background(), "t1"), stream
}

func TestAFooterTotalsEveryRowTheStreamGivesNotAPage(t *testing.T) {
	q, engine, stream := footerFixture()
	cols, _, dates := footerColumns(q, engine)

	totals, err := footerTotals(stream, cols, engine, dates)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]any{
		"amount": 612.5,
		"line":   762.5,
		"avg":    1.526,
		"typed":  125.0,
		"later":  "",
		"age":    800.0,
		"today":  "",
		"ratio":  "",
	}

	for _, name := range []string{"qty", "rate", "margin"} {
		if _, has := totals[name]; has {
			t.Errorf("%s is a plain decimal column and has a server total, want none", name)
		}
	}

	for name, w := range want {
		got := totals[name]
		if f, ok := w.(float64); ok {
			if g, isNum := got.(float64); !isNum || math.Abs(g-f) > 1e-6 {
				t.Errorf("%s total = %v, want %v", name, got, w)
			}

			continue
		}

		if got != w {
			t.Errorf("%s total = %v, want %v", name, got, w)
		}
	}
}

func TestAFooterLeavesOutAColumnTheServerCannotWorkOut(t *testing.T) {
	q, engine, stream := footerFixture()
	q.headers = append(q.headers, model.WorkspaceHeaders{Name: "gone", HeaderUsage: "calculations"}, model.WorkspaceHeaders{Name: "hidden", HeaderUsage: "decimal"})
	q.hidden = map[string]bool{"hidden": true}

	cols, _, dates := footerColumns(q, engine)
	totals, err := footerTotals(stream, cols, engine, dates)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"gone", "hidden"} {
		if _, has := totals[name]; has {
			t.Errorf("%s has a server total, want it left to the grid", name)
		}
	}

	if _, has := totals["amount"]; !has {
		t.Error("amount has no total")
	}
}
