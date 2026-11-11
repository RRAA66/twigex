// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"slices"
	"testing"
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
		rows, total, err := w.GetAppListSectionRows(context.Background(), "zz_app_list_tasks", []string{"name"}, 1, 10, tc.search)
		if err != nil {
			t.Fatalf("search %q: %v", tc.search, err)
		}

		if got := orderedIDs(rows); !slices.Equal(got, tc.want) || total != len(tc.want) {
			t.Errorf("search %q = %v (total %d), want %v", tc.search, got, total, tc.want)
		}
	}
}
