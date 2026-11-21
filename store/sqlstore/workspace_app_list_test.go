// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestAppListSectionSearchesByName(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, "zz_app_list_tasks", createTaskTable)
	for i, r := range []struct{ id, name string }{
		{"t1", "Design review"},
		{"t2", "Write docs"},
		{"t3", "Review 100% done"},
	} {
		mustExec(t, "INSERT INTO zz_app_list_tasks (id, name, created_at, deleted_at) VALUES (?, ?, ?, 0)", r.id, r.name, i+1)
	}

	w := &workspaceRepository{Db: testDB}
	for _, tc := range []struct {
		search string
		want   []string
	}{
		{"review", []string{"t3", "t1"}},
		{"100%", []string{"t3"}},
		{"%", []string{"t3"}},
	} {
		rows, total, err := w.GetAppListSectionRows(context.Background(), "zz_app_list_tasks", []string{"name"}, 1, 10, tc.search, model.SQLFilter{})
		if err != nil {
			t.Fatalf("search %q: %v", tc.search, err)
		}

		if got := orderedIDs(rows); !slices.Equal(got, tc.want) || total != len(tc.want) {
			t.Errorf("search %q = %v (total %d), want %v", tc.search, got, total, tc.want)
		}
	}
}

func TestAppListSectionKeepsToTheAccessFilter(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, "zz_app_list_tasks", createTaskTable)
	mustExec(t, `INSERT INTO zz_app_list_tasks (id, name, created_by, created_at, deleted_at) VALUES
		('t1', 'Mine', 'u1', 1, 0), ('t2', 'Theirs', 'u2', 2, 0), ('t3', 'Mine too', 'u1', 3, 0)`)

	w := &workspaceRepository{Db: testDB}
	access := model.SQLFilter{SQL: "`created_by` = ? AND main.id <> ?", Args: []any{"u1", "t3"}}
	rows, total, err := w.GetAppListSectionRows(context.Background(), "zz_app_list_tasks", []string{"name"}, 1, 10, "", access)
	if err != nil {
		t.Fatalf("GetAppListSectionRows: %v", err)
	}

	if got := orderedIDs(rows); !slices.Equal(got, []string{"t1"}) || total != 1 {
		t.Errorf("rows = %v (total %d), want only t1", got, total)
	}
}

// Rows made in the same second come in the grid's order: newest first, then
// by id, the same on every page.
func TestAppListSectionKeepsTheGridsOrderForRowsMadeTogether(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, "zz_app_list_tasks", createTaskTable)
	mustExec(t, `INSERT INTO zz_app_list_tasks (id, name, created_at, deleted_at) VALUES
		('t2', 'B', 5, 0), ('t9', 'C', 5, 0), ('t1', 'A', 5, 0), ('t0', 'Old', 1, 0)`)

	w := &workspaceRepository{Db: testDB}
	rows, _, err := w.GetAppListSectionRows(context.Background(), "zz_app_list_tasks", []string{"name"}, 1, 10, "", model.SQLFilter{})
	if err != nil {
		t.Fatalf("GetAppListSectionRows: %v", err)
	}

	if got := orderedIDs(rows); !slices.Equal(got, []string{"t9", "t2", "t1", "t0"}) {
		t.Errorf("rows = %v, want t9 t2 t1 t0", got)
	}
}
