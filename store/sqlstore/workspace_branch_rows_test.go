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
	err := w.StreamBranchRows(context.Background(), filterTaskTable, access, filter, []string{"id", "name"}, func(row map[string]any) error {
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
