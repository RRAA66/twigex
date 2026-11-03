// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"testing"

	"github.com/twigex/twigex/model"
)

func TestInsertFormTaskRecordsWhoAndWhen(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_tables")
	w := &workspaceRepository{Db: testDB}

	const table = "zz_form_task"
	mustExec(t, "DROP TABLE IF EXISTS `"+table+"`")
	if err := createTaskTable(w, table); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _, _ = testDB.Exec("DROP TABLE IF EXISTS `" + table + "`") })
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES ('t1', 'w1', ?, '', false, false, '', false, '', '', 0)`, table)

	fields := []model.WorkspaceHeaders{{Name: "name", Value: "From a form"}}
	if _, err := w.InsertFormTask(context.Background(), "w1", "t1", "task-1", fields, "u1"); err != nil {
		t.Fatal(err)
	}

	if _, err := w.InsertFormTask(context.Background(), "w1", "t1", "task-2", fields, ""); err != nil {
		t.Fatal(err)
	}

	var createdBy sql.NullString
	var createdAt sql.NullInt64
	err := testDB.QueryRow("SELECT created_by, created_at FROM `"+table+"` WHERE id = 'task-1'").Scan(&createdBy, &createdAt)
	if err != nil {
		t.Fatal(err)
	}

	if createdBy.String != "u1" {
		t.Errorf("created_by = %q, want u1", createdBy.String)
	}

	if !createdAt.Valid || createdAt.Int64 == 0 {
		t.Errorf("created_at = %v, want the time of the insert", createdAt)
	}

	if err := testDB.QueryRow("SELECT created_by FROM `" + table + "` WHERE id = 'task-2'").Scan(&createdBy); err != nil {
		t.Fatal(err)
	}

	if createdBy.Valid {
		t.Errorf("created_by = %q for an anonymous submission, want NULL", createdBy.String)
	}
}
