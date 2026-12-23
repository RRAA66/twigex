// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

func streamedBranchIDs(t *testing.T, w *workspaceRepository, access, filter model.SQLFilter) []string {
	t.Helper()
	var ids []string
	err := w.StreamBranchRows(context.Background(), filterTaskTable, access, filter, []string{"id", "name"}, model.OddRows{}, func(row map[string]any) error {
		ids = append(ids, row["id"].(string))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(ids)

	return ids
}

func TestStreamedBranchRowsAreTheRowsAGridPagesBy(t *testing.T) {
	w := setupFilterTables(t)
	mustExec(t, "INSERT INTO `"+filterTaskTable+"` (id, name, status, start_date, parent_task_id, deleted_at) VALUES ('t5', 'grandchild', 'done', '2026-01-10', 't4', 0), ('t7', 'gone', 'open', '2026-01-10', 't3', 1)")
	mustExec(t, "UPDATE `"+filterTaskTable+"` SET assignee = CASE id WHEN 't4' THEN 'anna' ELSE 'bob' END")
	none := model.SQLFilter{}
	open := model.SQLFilter{SQL: "(main.status IS NULL OR main.status NOT IN (?))", Args: []any{"done"}}
	anna := model.SQLFilter{SQL: "`assignee` = ?", Args: []any{"anna"}}

	for name, c := range map[string]struct{ access, filter model.SQLFilter }{
		"unfiltered":        {none, none},
		"filtered":          {none, open},
		"limited access":    {anna, none},
		"access and filter": {anna, open},
	} {
		rows, _, _, err := w.GetRootTasksPagedWithSubtasks(context.Background(), filterTaskTable, c.access, c.filter, "ORDER BY main.id ASC", 0, 0, false)
		if err != nil {
			t.Fatal(err)
		}

		want := rowIDs(rows)
		slices.Sort(want)
		if got := streamedBranchIDs(t, w, c.access, c.filter); !slices.Equal(got, want) {
			t.Errorf("%s: streamed %v, the grid pages by %v", name, got, want)
		}
	}

	if got := streamedBranchIDs(t, w, none, none); !slices.Equal(got, []string{"t1", "t2", "t3", "t4", "t5"}) {
		t.Errorf("unfiltered streamed %v, want every live row", got)
	}
}

func TestStreamedBranchRowsOfATableWithoutSubtasksAndWithAParentCycle(t *testing.T) {
	w := setupFilterTables(t)
	none := model.SQLFilter{}
	mustExec(t, "UPDATE `"+filterTaskTable+"` SET parent_task_id = NULL")
	if got := streamedBranchIDs(t, w, none, none); !slices.Equal(got, []string{"t1", "t2", "t3", "t4"}) {
		t.Errorf("without subtasks streamed %v, want every row", got)
	}

	mustExec(t, "UPDATE `"+filterTaskTable+"` SET parent_task_id = CASE id WHEN 't3' THEN 't4' WHEN 't4' THEN 't3' ELSE NULL END")
	if got := streamedBranchIDs(t, w, none, none); !slices.Equal(got, []string{"t1", "t2"}) {
		t.Errorf("with a cycle streamed %v, want the walk to end with only the rows that head a branch", got)
	}
}

func TestBranchColumnTotalsAddUpThePlainNumbersOfTheStreamedRows(t *testing.T) {
	w := setupFilterTables(t)
	mustExec(t, "UPDATE `"+filterTaskTable+"` SET status = 'open', name = CASE id WHEN 't1' THEN '1.5' WHEN 't2' THEN '-2' WHEN 't3' THEN 'x7' ELSE '' END")
	mustExec(t, "INSERT INTO `"+filterTaskTable+"` (id, name, status, start_date, parent_task_id, deleted_at) VALUES ('t5', '10.25', 'done', '2026-01-10', 't4', 0), ('t6', '99', 'done', '2026-01-10', NULL, 0)")
	open := model.SQLFilter{SQL: "(main.status IS NULL OR main.status NOT IN (?))", Args: []any{"done"}}

	totals, err := w.TotalBranchColumns(context.Background(), filterTaskTable, model.SQLFilter{}, open, []string{"name"})
	if err != nil {
		t.Fatal(err)
	}

	want := model.ColumnTotals{Sum: "9.75000000000000000000", Min: "-2.00000000000000000000", Max: "10.25000000000000000000", Count: 3, Other: 1, Digits: 4}
	if totals[0] != want {
		t.Errorf("totals %+v, want %+v", totals[0], want)
	}

	var odd []string
	err = w.StreamBranchRows(context.Background(), filterTaskTable, model.SQLFilter{}, open, []string{"name"}, model.OddRows{Other: []string{"name"}}, func(row map[string]any) error {
		odd = append(odd, row["name"].(string))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(odd, []string{"x7"}) {
		t.Errorf("odd rows %q, want [x7]", odd)
	}
}
