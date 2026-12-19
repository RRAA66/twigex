// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

// typedTexts are values a calculated field may hold, each with the number its
// typed column gives, "" for none.
var typedTexts = []struct{ text, number string }{
	{"", ""},
	{"1,5", ""},
	{"1e3", ""},
	{" 7 ", ""},
	{"#VALUE!", ""},
	{"12.", ""},
	{"7\n", ""},
	{"x7", ""},
	{"1.5", "1.5"},
	{"-2", "-2"},
	{"1.234", "1.234"},
	{"3.33333333333333", "3.33333333333333"},
	{"12345678901234", "12345678901234"},
	{"1234567890123.99", "1234567890123.99"},
	{"-0.5", "-0.5"},
	{"0012", "12"},
}

func typedNumber(t *testing.T, raw sql.NullString) string {
	t.Helper()

	if !raw.Valid {
		return ""
	}

	text := strings.TrimRight(strings.TrimRight(raw.String, "0"), ".")
	if strings.HasPrefix(text, "-0") && !strings.HasPrefix(text, "-0.") {
		text = "-" + strings.TrimLeft(text[1:], "0")
	} else if !strings.HasPrefix(text, "0.") && !strings.HasPrefix(text, "-0.") {
		text = strings.TrimLeft(text, "0")
	}

	return text
}

func fillTypedTexts(t *testing.T) {
	t.Helper()

	mustExec(t, "DELETE FROM `"+filterTaskTable+"`")
	for i, c := range typedTexts {
		mustExec(t, "INSERT INTO `"+filterTaskTable+"` (id, name, status, deleted_at) VALUES (?, ?, 'open', 0)", fmt.Sprintf("r%02d", i), c.text)
	}

	mustExec(t, "INSERT INTO `"+filterTaskTable+"` (id, name, status, deleted_at) VALUES ('rnull', NULL, 'open', 0)")
}

func branchTotalsAndOddRows(t *testing.T, w *workspaceRepository) (model.ColumnTotals, []string) {
	t.Helper()

	totals, err := w.TotalBranchColumns(context.Background(), filterTaskTable, model.SQLFilter{}, model.SQLFilter{}, []string{"name"})
	if err != nil {
		t.Fatal(err)
	}

	var odd []string
	pick := model.OddRows{Other: []string{"name"}}
	if totals[0].Typed {
		pick.Typed = pick.Other
	}

	err = w.StreamBranchRows(context.Background(), filterTaskTable, model.SQLFilter{}, model.SQLFilter{}, []string{"name"}, pick, func(row map[string]any) error {
		odd = append(odd, fmt.Sprint(row["name"]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(odd)

	return totals[0], odd
}

func TestATypedColumnReadsTheNumberOfItsTextAndTotalsAsTheTextDid(t *testing.T) {
	w := setupFilterTables(t)
	fillTypedTexts(t)

	before, oddBefore := branchTotalsAndOddRows(t, w)

	for range 2 {
		if err := w.EnsureTypedColumns(context.Background(), filterTaskTable, []string{"name", "missing"}); err != nil {
			t.Fatalf("typed columns: %v", err)
		}
	}

	typed, err := w.TypedColumns(context.Background(), filterTaskTable)
	if err != nil || !typed["name"] || len(typed) != 1 {
		t.Fatalf("typed columns = %v, %v; want only name", typed, err)
	}

	for i, c := range typedTexts {
		var raw sql.NullString
		if err := w.Db.QueryRow("SELECT name__n FROM `"+filterTaskTable+"` WHERE id = ?", fmt.Sprintf("r%02d", i)).Scan(&raw); err != nil {
			t.Fatal(err)
		}

		if got := typedNumber(t, raw); got != c.number {
			t.Errorf("the typed number of %q = %q (%v), want %q", c.text, got, raw, c.number)
		}
	}

	after, oddAfter := branchTotalsAndOddRows(t, w)
	if !after.Typed {
		t.Errorf("the totals were not read from the typed column: %+v", after)
	}

	after.Typed = false
	if after != before || !slices.Equal(oddAfter, oddBefore) {
		t.Errorf("with the typed column the totals are %+v and the odd rows %q, want %+v and %q as without it", after, oddAfter, before, oddBefore)
	}

	var indexed int
	if err := w.Db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'name__n'`, filterTaskTable).Scan(&indexed); err != nil || indexed != 1 {
		t.Errorf("the typed column has %d indexes (%v), want 1", indexed, err)
	}

	names, err := w.GetColumnNames(context.Background(), filterTaskTable)
	if err != nil || slices.Contains(names, "name__n") || !slices.Contains(names, "name") {
		t.Errorf("the table's columns are %v (%v), want name and not its typed column", names, err)
	}

	row, err := w.GetTableRowByID(filterTaskTable, "r08")
	if _, shown := row["name__n"]; err != nil || shown {
		t.Errorf("a row read whole is %v (%v), want it without the typed column", row, err)
	}
}

func TestATypedNumberFilterFindsTheNumbersOfTheText(t *testing.T) {
	w := setupFilterTables(t)
	fillTypedTexts(t)
	if err := w.EnsureTypedColumns(context.Background(), filterTaskTable, []string{"name"}); err != nil {
		t.Fatal(err)
	}

	header := model.WorkspaceHeaders{Name: "name", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Type: "expression", Source: "1"}, Typed: true}
	for _, c := range []struct {
		filter model.Filter
		want   []string
	}{
		{model.Filter{Field: "name", Operator: model.FilterOpGreater, Value: "1.4"}, []string{"r08", "r11", "r12", "r13", "r15"}},
		{model.Filter{Field: "name", Operator: model.FilterOpLessEq, Value: "-0.5"}, []string{"r09", "r14"}},
		{model.Filter{Field: "name", Operator: model.FilterOpBetween, Value: "3", Value2: "1.2"}, []string{"r08", "r10"}},
	} {
		cond, ok := operatorCondition("`name`", &header, c.filter)
		if !ok {
			t.Fatalf("no condition for %+v", c.filter)
		}

		rows, err := w.Db.Query("SELECT id FROM `"+filterTaskTable+"` WHERE "+cond.SQL+" ORDER BY id", cond.Args...)
		if err != nil {
			t.Fatal(err)
		}

		var got []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}

			got = append(got, id)
		}

		rows.Close()
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s: found %v, want %v", c.filter.Operator, c.filter.Value, got, c.want)
		}
	}
}
