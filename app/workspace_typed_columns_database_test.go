// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestANumericCalculationGetsATypedColumnThatNoOneIsSent(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	ctx := context.Background()

	table, err := s.a.Store.Workspace.GetTableName(s.lines)
	if err != nil {
		t.Fatal(err)
	}

	typed, err := s.a.Store.Workspace.TypedColumns(ctx, table)
	if err != nil || !typed[s.amount] || !typed[s.doubled] {
		t.Fatalf("the lines' typed columns are %v (%v), want Amount and Doubled", typed, err)
	}

	s.heard(s.boss)
	s.heard(s.clerk)
	s.set(s.boss, s.lines, s.lineIDs[0], s.qty, "5")
	s.set(s.clerk, s.lines, s.lineIDs[1], s.qty, "7")
	line := s.task(s.lines, "Line new")
	s.link(s.boss, line, s.orderIDs[0])

	for _, user := range []model.User{s.boss, s.clerk, s.viewer} {
		for _, frame := range s.heard(user) {
			text, _ := json.Marshal(frame)
			if strings.Contains(string(text), "__n") || strings.Contains(string(text), "__p") {
				t.Errorf("%s was sent a typed column: %s", user.Username, text)
			}
		}

		for _, tableID := range []string{s.lines, s.orders} {
			data, appErr := s.a.GetFilteredTableData(ctx, s.ws, tableID, "", model.FilterPayload{Limit: 100, Sort: []model.SortParam{{Field: s.amount, Direction: "desc"}}}, user, false)
			if appErr != nil {
				continue
			}

			for _, row := range data.DataBase {
				for name := range row {
					if strings.HasSuffix(name, "__n") || strings.HasSuffix(name, "__p") {
						t.Errorf("%s's grid of %s holds the typed column %s", user.Username, tableID, name)
					}
				}
			}
		}
	}
}

func TestASortByANumericCalculationPutsItsTextWithItsBlanks(t *testing.T) {
	s := newRealtimeScene(t, 1, 0, false)

	table, err := s.a.Store.Workspace.GetTableName(s.lines)
	if err != nil {
		t.Fatal(err)
	}

	stored := map[string]string{"Ten": "10", "Text": "abc", "Blank": "", "Half": "2.5", "Minus": "-1", "Thirds": "3.33333333333333"}
	ids := map[string]string{}
	for name, value := range stored {
		ids[name] = s.task(s.lines, name)
		if _, err := s.db.Exec("UPDATE `"+table+"` SET `"+s.amount+"` = ? WHERE id = ?", value, ids[name]); err != nil {
			t.Fatal(err)
		}
	}

	byID := func(names ...string) []string {
		return slices.SortedFunc(slices.Values(names), func(x, y string) int { return strings.Compare(ids[x], ids[y]) })
	}

	numbers := []string{"Minus", "Half", "Thirds", "Ten"}
	for _, c := range []struct {
		direction string
		want      []string
	}{
		{"asc", append(byID("Text", "Blank"), numbers...)},
		{"desc", append(reversed(numbers), reversed(byID("Text", "Blank"))...)},
	} {
		names, _ := s.gridColumn(s.boss, s.lines, s.amount, sortedBy(s.amount, c.direction))
		if !slices.Equal(names, c.want) {
			t.Errorf("sorted %s by the amount: %v, want %v", c.direction, names, c.want)
		}
	}
}

func reversed(names []string) []string {
	out := slices.Clone(names)
	slices.Reverse(out)

	return out
}
