// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

type rollupStore struct {
	fakeDocumentStore
	asked int
}

func (s *rollupStore) GetRollupValues(_ context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	s.asked++
	out := make([]model.RollupValues, len(q.Rollups))
	for i, r := range q.Rollups {
		switch r.Op {
		case "COUNT":
			out[i] = model.RollupValues{Values: map[string]string{"c1": "2"}, Numeric: true}
		case "MAX":
			out[i] = model.RollupValues{Values: map[string]string{"c1": "2026-05-01"}}
		default:
			out[i] = model.RollupValues{Values: map[string]string{"c1": "14.5", "c2": "3.456"}, Numeric: true}
		}
	}

	return out, nil
}

func rollupFormula(op string) *model.FormulaSpec {
	return &model.FormulaSpec{Type: model.FormulaRollup, Name: "ROLLUP", Args: []model.FormulaArg{
		{Type: "table", Value: "t-i"}, {Type: "link", Value: "customer"}, {Type: "source", Value: "total"}, {Type: "op", Value: op},
	}}
}

func rollupFixture() (*App, *rollupStore, []model.WorkspaceHeaders) {
	s := &rollupStore{fakeDocumentStore: fakeDocumentStore{meta: &model.TableHeaderMeta{
		Fields: map[string]model.WorkspaceFieldData{
			"billed":   {FieldType: "calculations", Formula: rollupFormula("SUM")},
			"invoices": {FieldType: "calculations", Formula: rollupFormula("COUNT")},
			"last":     {FieldType: "calculations", Formula: rollupFormula("MAX")},
			"twice":    {FieldType: "calculations", Formula: expression("[billed] * 2")},
		},
	}}}
	a := &App{}
	a.Store.Workspace = s

	headers := []model.WorkspaceHeaders{
		{Name: "billed", HeaderUsage: "calculations"},
		{Name: "invoices", HeaderUsage: "calculations"},
		{Name: "last", HeaderUsage: "calculations"},
		{Name: "twice", HeaderUsage: "calculations"},
	}

	return a, s, headers
}

func TestRowsCarryTheRollupsOfTheirLinkedRowsAndCalculationsMayReadThem(t *testing.T) {
	a, s, headers := rollupFixture()
	rows := []map[string]any{{"id": "c1", "billed": "stale"}, {"id": "c2"}, {"id": "c3"}}

	a.withCalculatedValues(context.Background(), "t-c", headers, rows)

	want := []map[string]any{
		{"billed": "14.5", "invoices": "2", "last": "2026-05-01", "twice": "29"},
		{"billed": "3.46", "invoices": "0", "last": "", "twice": "6.92"},
		{"billed": "0", "invoices": "0", "last": "", "twice": "0"},
	}

	for i, w := range want {
		for name, v := range w {
			if rows[i][name] != v {
				t.Errorf("row %d %s = %v, want %v", i, name, rows[i][name], v)
			}
		}
	}

	if s.asked != 1 {
		t.Errorf("the store was asked %d times, want once for all the rollups", s.asked)
	}
}

func TestAFooterTotalsARollupOverEveryRowInBatches(t *testing.T) {
	a, s, headers := rollupFixture()
	q := &gridQuery{headers: headers, isColumn: func(string) bool { return true }}
	engine := a.tableCalculationsOf(context.Background(), "t-c")
	cols, columns, dates := footerColumns(q, engine)

	if !slices.Contains(columns, "id") {
		t.Fatalf("columns %v lack id, which the rollups are read by", columns)
	}

	stream := func(fn func(map[string]any) error) error {
		for i := 0; i < 2500; i++ {
			id := "c3"
			if i%2 == 0 {
				id = "c1"
			}

			if err := fn(map[string]any{"id": id}); err != nil {
				return err
			}
		}

		return nil
	}

	totals, err := footerTotals(stream, cols, engine, dates)
	if err != nil {
		t.Fatal(err)
	}

	if totals["billed"] != 1250*14.5 || totals["invoices"] != 2500.0 || totals["last"] != "" {
		t.Errorf("totals = %v, want billed 18125, invoices 2500 (a sum of counts) and no total for dates", totals)
	}

	if s.asked != 3 {
		t.Errorf("the store was asked %d times, want once for each of 3 batches", s.asked)
	}
}

func TestARollupFormulaMustNameWhatItReads(t *testing.T) {
	cases := map[string]struct {
		f  *model.FormulaSpec
		ok bool
	}{
		"sum":            {rollupFormula("SUM"), true},
		"count no field": {&model.FormulaSpec{Type: "rollup", Name: "ROLLUP", Args: []model.FormulaArg{{Type: "table", Value: "t"}, {Type: "link", Value: "l"}, {Type: "op", Value: "COUNT"}}}, true},
		"sum no field":   {&model.FormulaSpec{Type: "rollup", Name: "ROLLUP", Args: []model.FormulaArg{{Type: "table", Value: "t"}, {Type: "link", Value: "l"}, {Type: "op", Value: "SUM"}}}, false},
		"unknown op":     {rollupFormula("MEDIAN"), false},
		"no args":        {&model.FormulaSpec{Type: "rollup", Name: "ROLLUP"}, false},
	}

	for name, c := range cases {
		if c.f.IsValid() != c.ok {
			t.Errorf("%s: IsValid = %v, want %v", name, c.f.IsValid(), c.ok)
		}
	}
}
