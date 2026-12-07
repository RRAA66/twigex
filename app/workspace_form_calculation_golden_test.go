// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// The export's calculation text for every function over a spread of answers
// is kept in testdata/form_calculation_golden.txt, written by the engine the
// export used before it shared the app's. Run with UPDATE_GOLDEN=1 to write it
// again, only for a change that is meant to show in the files.
func TestFormCalculationExportGolden(t *testing.T) {
	riga, err := time.LoadLocation("Europe/Riga")
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	now := time.Date(2026, 12, 7, 10, 30, 0, 0, time.UTC)
	rows := []map[string]any{
		{"a": "1234.56", "b": "3.50", "c": float64(3), "d": "", "e": nil, "t": "  Hello   there ", "day": "2026-03-27", "day2": "2026-04-03",
			"stamp": "2026-10-25T01:30", "stamp2": "2026-10-26T01:30", "n": "2.675", "neg": "-2.5", "flag": true, "pick": []model.LinkedItem{{ID: "1", Name: "Nord"}, {ID: "2", Name: "Baltic"}}},
		{"a": "1,5", "b": "abc", "c": float64(0), "d": "0", "e": "x", "t": "Ēvalds šķūnis", "day": float64(1700000000), "day2": "2027-01-01T00:00:00Z",
			"stamp": "2026-02-30", "stamp2": "", "n": float64(1e21), "neg": float64(-0.0000001), "flag": false, "pick": []model.LinkedItem{}},
		{"a": float64(1e-7), "b": float64(2), "c": "7", "d": "5", "e": "10", "t": "a😀b😀c", "day": "2026-12-31", "day2": "2026-01-01",
			"stamp": "2026-03-29T03:30", "stamp2": "2026-03-28T03:30", "n": "1.005", "neg": "-1.11", "flag": true, "pick": []model.LinkedItem{{ID: "1", Name: "Solo"}}},
	}

	field := func(name string) model.FormulaArg { return model.FormulaArg{Type: "field", Value: name} }
	constant := func(value string) model.FormulaArg { return model.FormulaArg{Type: "const", Value: value} }

	var specs []model.FormulaSpec
	add := func(name string, args ...model.FormulaArg) {
		specs = append(specs, model.FormulaSpec{Name: name, Args: args})
	}
	for _, fn := range []string{"SUM", "AVERAGE", "MIN", "MAX", "PRODUCT", "SUBTRACT", "DIVIDE"} {
		add(fn, field("a"), field("b"))
		add(fn, field("a"), field("b"), field("c"))
		add(fn, field("c"), field("d"))
		add(fn, field("d"), field("e"))
		add(fn, field("n"), field("neg"))
		add(fn, field("e"))
		add(fn, constant("5"))
		add(fn, field("a"), field(""))
	}

	for _, fn := range []string{"ROUND", "ROUNDUP", "ROUNDDOWN"} {
		add(fn, field("n"), constant("2"))
		add(fn, field("neg"), constant("1"))
		add(fn, field("a"), constant("0"))
		add(fn, field("n"))
		add(fn, field("b"), constant("2"))
		add(fn, field("a"), field("c"))
		add(fn, field("a"), constant("abc"))
		add(fn, constant("1.005"), constant("-3"))
	}

	add("ABS", field("neg"))
	add("ABS", field("b"))
	add("POWER", field("c"), constant("2"))
	add("POWER", field("n"), field("neg"))
	add("POWER", field("b"), constant("2"))
	for _, fn := range []string{"TAX_TOTAL", "TAX_AMOUNT"} {
		add(fn, field("c"), field("a"), constant("21"))
		add(fn, field("c"), field("b"), constant("21"))
		add(fn, field("c"), field("b"))
		add(fn, constant("1"), field("b"), constant("21"))
		add(fn, field("n"), field("n"), field("n"))
	}

	add("IF", field("d"), constant("yes"), constant("no"))
	add("IF", field("c"), field("a"), field("b"))
	add("IF", field("flag"), field("a"))
	add("IF", field("e"), field("a"), field("n"))
	add("AND", field("c"), field("a"))
	add("AND", field("c"), field("d"))
	add("OR", field("d"), field("e"))
	add("OR", field("d"), field("c"))
	add("NOT", field("d"))
	add("NOT", field("a"))
	add("CONCATENATE", field("pick"), constant(": "), field("c"))
	add("CONCATENATE", field("a"), field("e"), field("flag"), field("n"))
	add("CONCATENATE", field("neg"), constant("|"), field("b"))
	for _, fn := range []string{"LEFT", "RIGHT"} {
		add(fn, field("t"))
		add(fn, field("t"), constant("3"))
		add(fn, field("t"), constant("0"))
		add(fn, field("t"), constant("-2"))
		add(fn, field("t"), constant("99"))
		add(fn, field("t"), constant("x"))
		add(fn, field("a"), constant("2"))
	}

	add("MID", field("t"), constant("2"), constant("3"))
	add("MID", field("t"), constant("0"), constant("2"))
	add("MID", field("t"))
	add("MID", field("t"), constant("4"), constant("9"))
	add("LEN", field("t"))
	add("LEN", field("e"))
	add("LEN", field("c"))
	add("TRIM", field("t"))
	add("UPPER", field("t"))
	add("LOWER", field("t"))
	add("UPPER", field("e"))
	add("TODAY")
	add("NOW")
	add("DATE", constant("2026"), constant("3"), constant("29"))
	add("DATE", field("c"), constant("13"), constant("40"))
	add("DATE", constant("99"), constant("1"), constant("1"))
	add("DATE", constant("abc"))
	add("YEAR", field("day"))
	add("MONTH", field("day2"))
	add("DAY", field("stamp"))
	add("YEAR", field("e"))
	add("WEEKDAY", field("day"))
	add("WEEKDAY", field("day"), constant("2"))
	add("WEEKDAY", field("day2"), constant("3"))
	for _, unit := range []string{`"D"`, `"M"`, `"Y"`, `"X"`, ""} {
		add("DATEDIF", field("day"), field("day2"), constant(unit))
		add("DATEDIF", field("stamp"), field("stamp2"), constant(unit))
		add("DATEDIF", field("day2"), field("day"), constant(unit))
	}

	add("DATEDIF", field("day"), field("day2"))
	add("DATEDIF", field("c"), field("a"))
	add("FOO", field("c"))
	add("", field("c"))

	var out strings.Builder
	for ri, row := range rows {
		for si := range specs {
			spec := &specs[si]
			args := make([]string, len(spec.Args))
			for i, a := range spec.Args {
				args[i] = a.Type[:1] + ":" + a.Value
			}

			got := formCalculation(spec, calculationRow(row), riga, now)
			fmt.Fprintf(&out, "row%d %s(%s) = %q\n", ri, spec.Name, strings.Join(args, ","), got)
		}
	}

	const file = "testdata/form_calculation_golden.txt"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(file, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	gotLines, wantLines := strings.Split(out.String(), "\n"), strings.Split(string(want), "\n")
	if len(gotLines) != len(wantLines) {
		t.Fatalf("%d lines, golden has %d", len(gotLines), len(wantLines))
	}

	for i := range gotLines {
		if gotLines[i] != wantLines[i] {
			t.Errorf("got  %s\nwant %s", gotLines[i], wantLines[i])
		}
	}
}

// The grid, the API and the task export keep writing texts and numbers as
// they did when the export had its own engine: every digit of a small
// number, a negative zero as it is, and a text counted in characters.
func TestAppCalculationKeepsItsOwnTextRules(t *testing.T) {
	answers := map[string]interface{}{"small": float64(1e-7), "zero": math.Copysign(0, -1), "emoji": "a😀b"}
	field := func(name string) model.FormulaArg { return model.FormulaArg{Type: "field", Value: name} }

	cases := []struct {
		name string
		spec appFormula
		want string
	}{
		{"a small number in a text", appFormula{Name: "CONCATENATE", Args: []model.FormulaArg{field("small")}}, "0.0000001"},
		{"a negative zero summed", appFormula{Name: "SUM", Args: []model.FormulaArg{field("zero")}}, "-0"},
		{"characters counted", appFormula{Name: "LEN", Args: []model.FormulaArg{field("emoji")}}, "3"},
	}

	for _, tc := range cases {
		if got, _ := appCalculationOf(tc.spec, nil, answers); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
