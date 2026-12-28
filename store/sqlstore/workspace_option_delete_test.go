// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"testing"
)

func TestDeleteTableSingleFieldClearsTheOptionFromTheTasksThatHeldIt(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_tables", "workspace_relationships")

	createDynamicTable(t, "zz_opt_tasks", createTaskTable)
	mustExec(t, "ALTER TABLE zz_opt_tasks ADD COLUMN zz_status VARCHAR(36) NULL")
	createDynamicTable(t, "zz_opt_status", func(w *workspaceRepository, name string) error {
		_, err := w.Db.Exec("CREATE TABLE `" + name + "` (id VARCHAR(36) NOT NULL PRIMARY KEY)")

		return err
	})

	mustExec(t, `INSERT INTO workspace_tables
		(id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t-tasks', 'ws', 'zz_opt_tasks', '', 0, 0, '', 0, '', '', 0),
		       ('t-status', 'ws', 'zz_opt_status', '', 0, 1, '', 0, '', '', 0)`)
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, deleted_at)
		VALUES ('r1', 'ws', 't-tasks', 't-status', 'zz_status', 1, 0)`)
	mustExec(t, "INSERT INTO zz_opt_status (id) VALUES ('o1'), ('o2')")
	mustExec(t, `INSERT INTO zz_opt_tasks (id, name, deleted_at, zz_status)
		VALUES ('a1', 'one', 0, 'o1'), ('a2', 'two', 0, 'o1'), ('a3', 'three', 0, 'o2'), ('a4', 'four', 0, NULL)`)

	w := &workspaceRepository{Db: testDB}

	ok, err := w.DeleteTableSingleField(context.Background(), "ws", "t-tasks", "o1", "t-status", "zz_opt_status")
	if err != nil || !ok {
		t.Fatalf("DeleteTableSingleField = %v, %v", ok, err)
	}

	var options int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM zz_opt_status WHERE id = 'o1'").Scan(&options); err != nil {
		t.Fatal(err)
	}

	if options != 0 {
		t.Errorf("the option row is still there")
	}

	var left int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM zz_opt_tasks WHERE zz_status = 'o1'").Scan(&left); err != nil {
		t.Fatal(err)
	}

	if left != 0 {
		t.Errorf("%d tasks still hold the deleted option", left)
	}

	var kept int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM zz_opt_tasks WHERE zz_status = 'o2'").Scan(&kept); err != nil {
		t.Fatal(err)
	}

	if kept != 1 {
		t.Errorf("the other option is held by %d tasks, want 1", kept)
	}
}
