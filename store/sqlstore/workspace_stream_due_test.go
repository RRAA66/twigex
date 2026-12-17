// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/twigex/twigex/model"
)

// Reading the tasks by due date a part at a time must give the rows, with the
// same values, in the order sorting them all in one query gives: tasks without
// a due date last, and those that share one by when they were made and their
// id, whatever size the parts are and wherever a due date runs across them.
func TestStreamingTasksByDueDateMatchesSortingThemAll(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, "zz_test_due", createTaskTable)

	dues := []any{nil, "2026-01-03", "2026-01-01", "2026-01-02", "2026-01-01", nil, "2026-01-01"}
	made := []any{nil, 300, 100, 200, 200, 100}
	for i := range 60 {
		mustExec(t, "INSERT INTO `zz_test_due` (id, name, status, due_date, created_at, deleted_at) VALUES (?, ?, ?, ?, ?, ?)",
			fmt.Sprintf("%02x-%d", (i*37)%256, i), fmt.Sprintf("Task %d", i), []string{"open", "done"}[i%2], dues[i%len(dues)], made[i%len(made)], i%11/10)
	}

	w := &workspaceRepository{Db: testDB}
	ctx := context.Background()
	read := func(stream func(fn func(map[string]interface{}) error) error) []map[string]interface{} {
		t.Helper()

		var rows []map[string]interface{}
		if err := stream(func(row map[string]interface{}) error {
			rows = append(rows, row)
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		return rows
	}

	order := func(rows []map[string]interface{}) []any {
		ids := make([]any, len(rows))
		for i, row := range rows {
			ids[i] = row["id"]
		}

		return ids
	}

	for name, filter := range map[string]model.SQLFilter{
		"no filter":  {},
		"open tasks": {SQL: "main.status = ?", Args: []any{"open"}},
	} {
		want := read(func(fn func(map[string]interface{}) error) error {
			return w.StreamTableRows(ctx, "zz_test_due", filter, "ORDER BY main.due_date IS NULL, main.due_date, main.created_at, main.id", fn)
		})

		if len(want) < 20 {
			t.Fatalf("%s: only %d rows, too few to cross parts", name, len(want))
		}

		for _, part := range []int{1, 2, 3, 7, 1000} {
			got := read(func(fn func(map[string]interface{}) error) error {
				return w.streamTasksByDueDate(ctx, "zz_test_due", filter, part, fn)
			})

			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s in parts of %d gave %v, want %v", name, part, order(got), order(want))
			}
		}
	}
}
