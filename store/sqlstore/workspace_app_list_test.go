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
		{"review", []string{"t1", "t3"}},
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

// A list section reads A to Z by name, as its pickers do, whatever order the
// rows were added in, and the same on every page.
func TestAppListSectionListsByNameAToZ(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, "zz_app_list_tasks", createTaskTable)
	mustExec(t, `INSERT INTO zz_app_list_tasks (id, name, created_at, deleted_at) VALUES
		('t1', 'cove', 3, 0), ('t2', 'Acme', 1, 0), ('t4', 'Bolt', 2, 0), ('t3', 'bolt', 2, 0)`)

	w := &workspaceRepository{Db: testDB}
	var got []string
	for page := 1; page <= 2; page++ {
		rows, total, err := w.GetAppListSectionRows(context.Background(), "zz_app_list_tasks", []string{"name"}, page, 2, "", model.SQLFilter{})
		if err != nil {
			t.Fatalf("GetAppListSectionRows: %v", err)
		}

		if total != 4 {
			t.Errorf("page %d: total = %d, want 4", page, total)
		}

		got = append(got, orderedIDs(rows)...)
	}

	if want := []string{"t2", "t3", "t4", "t1"}; !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v: Acme, bolt and Bolt by id, cove", got, want)
	}
}
