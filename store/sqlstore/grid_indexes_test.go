// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/twigex/twigex/model"
)

const pagedTaskTable = "zz_test_paged_task"

// fillPagedTasks makes rows that head a branch, some with the same created_at
// or name so the id breaks the tie, a few subtasks and a deleted row.
func fillPagedTasks(t *testing.T, rows int) {
	t.Helper()

	var values []string
	var args []any
	for i := range rows {
		values = append(values, "(?, ?, ?, ?, ?, NULL, 0)")
		args = append(args, fmt.Sprintf("p%04d", (i*37)%rows), fmt.Sprintf("Name %02d", i%13), 1000+i/3, []string{"open", "done", "late"}[i%3], []string{"anna", "bob"}[i%2])
	}

	mustExec(t, "INSERT INTO `"+pagedTaskTable+"` (id, name, created_at, status, assignee, parent_task_id, deleted_at) VALUES "+strings.Join(values, ", "), args...)
	mustExec(t, "INSERT INTO `"+pagedTaskTable+"` (id, name, created_at, status, assignee, parent_task_id, deleted_at) VALUES ('s1', 'sub', 5, 'open', 'anna', 'p0003', 0), ('s2', 'sub of sub', 6, 'open', 'bob', 's1', 0), ('gone', 'gone', 7, 'open', 'anna', NULL, 1)")
}

// plainPage is the page as one query with LIMIT and OFFSET reads it.
func plainPage(t *testing.T, w *workspaceRepository, access, filter model.SQLFilter, sortSQL string, limit, offset int) []string {
	t.Helper()

	roots, args := effectiveRootsFrom("`"+pagedTaskTable+"`", access, filter, model.TopLevelTaskSQL)
	rows, err := w.Db.Query(fmt.Sprintf("SELECT main.id FROM %s %s LIMIT %d OFFSET %d", roots, sortSQL, limit, offset), args...)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}

		ids = append(ids, id)
	}

	return ids
}

func TestAPageReadByItsIdsOrFromTheEndIsThePageAnOffsetReads(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, pagedTaskTable, createTaskTable)
	w := &workspaceRepository{Db: testDB}
	const rows, limit = 57, 10
	fillPagedTasks(t, rows)

	kept := reverseFrom
	reverseFrom = 3
	t.Cleanup(func() { reverseFrom = kept })

	none := model.SQLFilter{}
	open := model.SQLFilter{SQL: "(main.status IS NULL OR main.status NOT IN (?))", Args: []any{"done"}}
	anna := model.SQLFilter{SQL: "`assignee` = ?", Args: []any{"anna"}}
	for _, sortSQL := range []string{
		"ORDER BY main.`created_at` DESC, main.id DESC",
		"ORDER BY main.`name` ASC, main.id ASC",
		"ORDER BY main.`name` DESC, main.`created_at` ASC, main.id ASC",
		"ORDER BY CAST(NULLIF(main.`created_at`, '') AS DECIMAL(30,6)) ASC, main.id ASC",
	} {
		for name, c := range map[string]struct{ access, filter model.SQLFilter }{
			"unfiltered": {none, none}, "filtered": {none, open}, "limited access": {anna, none}, "access and filter": {anna, open},
		} {
			for _, count := range []bool{false, true} {
				for _, offset := range []int{0, 10, 20, 30, 40, 50, 60} {
					got, total, _, err := w.GetRootTasksPagedWithSubtasks(context.Background(), pagedTaskTable, c.access, c.filter, sortSQL, limit, offset, count)
					if err != nil {
						t.Fatalf("%s, %s, offset %d: %v", sortSQL, name, offset, err)
					}

					want := plainPage(t, w, c.access, c.filter, sortSQL, limit, offset)
					var heads []string
					for _, row := range got {
						if id := row["id"].(string); !strings.HasPrefix(id, "s") {
							heads = append(heads, id)
						}
					}

					if !slices.Equal(heads, want) {
						t.Errorf("%s, %s, offset %d (counted %v, %d): page %v, want %v", sortSQL, name, offset, count, total, heads, want)
					}
				}
			}
		}
	}

	got, _, _, err := w.GetRootTasksPagedWithSubtasks(context.Background(), pagedTaskTable, none, none, "ORDER BY main.id ASC", 100, 0, false)
	if err != nil {
		t.Fatal(err)
	}

	if ids := rowIDs(got); !slices.Contains(ids, "s1") || !slices.Contains(ids, "s2") {
		t.Errorf("a page without its subtasks: %v", ids)
	}
}

func TestAGridInItsOwnOrderWalksTheCreatedAtIndex(t *testing.T) {
	requireDB(t)
	createDynamicTable(t, pagedTaskTable, createTaskTable)
	fillPagedTasks(t, 3000)
	mustExec(t, "ANALYZE TABLE `"+pagedTaskTable+"`")

	roots, args := effectiveRootsFrom("`"+pagedTaskTable+"`", model.SQLFilter{}, model.SQLFilter{}, model.TopLevelTaskSQL)
	rows, err := testDB.Query("EXPLAIN SELECT main.id FROM "+roots+" ORDER BY main.`created_at` DESC, main.id DESC LIMIT 100 OFFSET 2000", args...)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	columns, _ := rows.Columns()
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}

		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}

		plan := map[string]string{}
		for i, c := range columns {
			plan[c] = fmt.Sprintf("%s", values[i])
		}

		if !strings.HasPrefix(plan["key"], "idx_created_at_id_status") || strings.Contains(plan["Extra"], "filesort") {
			t.Errorf("the page's ids are read with %+v, want the created_at index and no filesort", plan)
		}
	}
}

func TestAnOldTableGetsTheGridIndexesOfANewOne(t *testing.T) {
	requireDB(t)
	w := &workspaceRepository{Db: testDB}

	mustExec(t, "DROP TABLE IF EXISTS `zz_test_old_task`")
	mustExec(t, "CREATE TABLE `zz_test_old_task` (id VARCHAR(36) NOT NULL PRIMARY KEY, name VARCHAR(255), status VARCHAR(50), created_at BIGINT, deleted_at BIGINT, parent_task_id VARCHAR(36), assignee VARCHAR(255), start_date DATE, due_date DATE, updated_at BIGINT, created_by VARCHAR(255), KEY old_created (created_at))")
	mustExec(t, "DROP TABLE IF EXISTS `zz_test_old_link`")
	mustExec(t, "CREATE TABLE `zz_test_old_link` (id VARCHAR(36) NOT NULL PRIMARY KEY, table_id VARCHAR(36) NOT NULL, table_item_id VARCHAR(36) NOT NULL, parent_table_id VARCHAR(36) NOT NULL, parent_table_item_id VARCHAR(36) NOT NULL, UNIQUE KEY pair (table_item_id, parent_table_item_id), KEY parent (parent_table_item_id))")
	t.Cleanup(func() {
		_, _ = testDB.Exec("DROP TABLE IF EXISTS `zz_test_old_task`")
		_, _ = testDB.Exec("DROP TABLE IF EXISTS `zz_test_old_link`")
	})

	for range 2 {
		if err := w.EnsureGridIndexes(context.Background(), "zz_test_old_task", false); err != nil {
			t.Fatalf("task table: %v", err)
		}

		if err := w.EnsureGridIndexes(context.Background(), "zz_test_old_link", true); err != nil {
			t.Fatalf("link table: %v", err)
		}
	}

	want := "(assignee) (created_at) (created_at,id,status,parent_task_id,deleted_at) (created_by) (due_date) (name,id,status,parent_task_id,deleted_at) (parent_task_id,deleted_at) (start_date) (status) (updated_at) PRIMARY(id)"
	if got := tableIndexes(t, "zz_test_old_task"); got != want {
		t.Errorf("old task table indexes = %s, want %s", got, want)
	}

	if got, want := tableIndexes(t, "zz_test_old_link"), "(parent_table_item_id) (parent_table_item_id,table_item_id) PRIMARY(id) UNIQUE(table_item_id,parent_table_item_id)"; got != want {
		t.Errorf("old link table indexes = %s, want %s", got, want)
	}
}
