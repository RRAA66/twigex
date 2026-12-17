// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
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

func TestACalculationFooterIsTotalledOnlyWhenItsResultIsANumber(t *testing.T) {
	raw, err := os.ReadFile("testdata/footer_text_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name    string              `json:"name"`
		Source  string              `json:"source"`
		Formula *model.FormulaSpec  `json:"formula"`
		Rows    []map[string]string `json:"rows"`
		Total   any                 `json:"total"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			formula := v.Formula
			if formula == nil {
				formula = &model.FormulaSpec{Type: "expression", Source: v.Source}
			}

			a := &App{}
			a.Store.Workspace = &fakeDocumentStore{meta: &model.TableHeaderMeta{
				Fields: map[string]model.WorkspaceFieldData{
					"label": {FieldType: "text"},
					"qty":   {FieldType: "decimal"},
					"calc":  {FieldType: "calculations", Formula: formula},
				},
			}}

			headers := []model.WorkspaceHeaders{
				{Name: "label", HeaderUsage: "text"},
				{Name: "qty", HeaderUsage: "decimal"},
				{Name: "calc", HeaderUsage: "calculations"},
			}
			q := &gridQuery{headers: headers, isColumn: func(string) bool { return true }}
			engine := a.tableCalculationsOf(context.Background(), "t1")
			stream := func(fn func(map[string]any) error) error {
				for _, r := range v.Rows {
					if err := fn(map[string]any{"label": r["label"], "qty": r["qty"]}); err != nil {
						return err
					}
				}

				return nil
			}

			cols, _, dates := footerColumns(q, engine)
			totals, err := footerTotals(stream, cols, engine, dates)
			if err != nil {
				t.Fatal(err)
			}

			got := totals["calc"]
			if want, isNumber := v.Total.(float64); isNumber {
				if g, ok := got.(float64); !ok || math.Abs(g-want) > 1e-6 {
					t.Errorf("total = %v, want %v", got, want)
				}

				return
			}

			if got != "" {
				t.Errorf("total = %v, want none", got)
			}
		})
	}
}

func TestATextExpressionIsSortedAsTextNotByItsLeadingNumber(t *testing.T) {
	headers := []model.WorkspaceHeaders{
		{Name: "num", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Type: "expression", Source: "[a] * 2"}},
		{Name: "join", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Type: "expression", Source: `JOIN(" / ", [a], [b])`}},
		{Name: "pick", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Type: "expression", Source: `IF([a] > 1, "big", "small")`}},
	}
	calculated := calculatedSet(headers)

	if !calculated("num") || calculated("join") || calculated("pick") {
		t.Errorf("num %v, join %v, pick %v; want true, false, false", calculated("num"), calculated("join"), calculated("pick"))
	}
}

func TestAFooterWorksTheFilledDatesOutOncePerRowNotPerColumn(t *testing.T) {
	q, engine, stream := footerFixture()
	engine.read["pick"] = true
	base := engine.calcs[slices.IndexFunc(engine.calcs, func(f tableCalculation) bool { return f.name == "amount" })]
	for _, name := range []string{"double", "triple", "quad"} {
		engine.calcs = append(engine.calcs, tableCalculation{name: name, spec: base.spec, ast: base.ast})
		q.headers = append(q.headers, model.WorkspaceHeaders{Name: name, HeaderUsage: "calculations"})
	}

	engine.meta.Links = map[string]string{"pick": "L"}
	engine.meta.LinkedTables = map[string]model.LinkedTableMeta{"L": {SingleSelect: true}}

	inputs := 0
	engine.options = func(string, string) (string, bool) {
		inputs++
		return "", false
	}

	rows, emptyDates := 0, 0
	counted := func(fn func(map[string]any) error) error {
		return stream(func(row map[string]any) error {
			row["pick"] = "x"
			rows++
			if row["due"] == nil {
				emptyDates++
			}

			return fn(row)
		})
	}

	cols, _, dates := footerColumns(q, engine)
	if _, err := footerTotals(counted, cols, engine, dates); err != nil {
		t.Fatal(err)
	}

	if want := rows + emptyDates; inputs > want {
		t.Errorf("rows were worked out %d times, want at most %d: one pass per row and one more for an empty date", inputs, want)
	}
}
