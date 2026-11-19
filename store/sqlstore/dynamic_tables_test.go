// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"testing"
)

func tableIndexes(t *testing.T, table string) string {
	t.Helper()
	rows, err := testDB.Query(`SELECT INDEX_NAME, GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX), MIN(NON_UNIQUE) = 0
		FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
		GROUP BY INDEX_NAME`, table)
	if err != nil {
		t.Fatalf("read indexes of %s: %v", table, err)
	}
	defer rows.Close()

	var got []string
	for rows.Next() {
		var name, cols string
		var unique bool
		if err := rows.Scan(&name, &cols, &unique); err != nil {
			t.Fatalf("scan index: %v", err)
		}

		switch {
		case name == "PRIMARY":
			got = append(got, "PRIMARY("+cols+")")
		case unique:
			got = append(got, "UNIQUE("+cols+")")
		default:
			got = append(got, "("+cols+")")
		}
	}
	sort.Strings(got)
	return strings.Join(got, " ")
}

func createDynamicTable(t *testing.T, name string, create func(*workspaceRepository, string) error) {
	t.Helper()
	mustExec(t, "DROP TABLE IF EXISTS `"+name+"`")
	t.Cleanup(func() { _, _ = testDB.Exec("DROP TABLE IF EXISTS `" + name + "`") })
	if err := create(&workspaceRepository{Db: testDB}, name); err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
}

func TestDynamicTablesGetOnlyTheirIntendedIndexes(t *testing.T) {
	requireDB(t)

	createDynamicTable(t, "zz_test_link", func(w *workspaceRepository, name string) error {
		tx, err := w.Db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := w.createLinkTableDDLTx(tx, name); err != nil {
			return err
		}
		return tx.Commit()
	})
	if got, want := tableIndexes(t, "zz_test_link"), "(parent_table_item_id) PRIMARY(id) UNIQUE(table_item_id,parent_table_item_id)"; got != want {
		t.Errorf("link table indexes = %s, want %s", got, want)
	}
	mustExec(t, "INSERT INTO `zz_test_link` VALUES ('l1', 't', 'a', 'p', 'b')")
	if _, err := testDB.Exec("INSERT INTO `zz_test_link` VALUES ('l2', 't', 'a', 'p', 'b')"); err == nil {
		t.Error("a link table took the same link twice")
	}

	createDynamicTable(t, "zz_test_task", func(w *workspaceRepository, name string) error {
		tx, err := w.Db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := w.createTaskTableDDLTx(tx, name); err != nil {
			return err
		}
		return tx.Commit()
	})
	want := "(assignee) (created_at) (created_by) (due_date) (parent_task_id,deleted_at) (start_date) (status) (updated_at) PRIMARY(id)"
	if got := tableIndexes(t, "zz_test_task"); got != want {
		t.Errorf("task table indexes = %s, want %s", got, want)
	}
}

func registerDynamicTable(t *testing.T, name string, linked, singleSelect bool) {
	t.Helper()
	mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
		VALUES (?, 'w1', ?, '', ?, ?, '', false, '', '', 0)`, "id-"+name, name, linked, singleSelect)
}

func TestGetTableWorkspaceID(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_tables")
	registerDynamicTable(t, "zz_owned", false, false)
	w := &workspaceRepository{Db: testDB}

	if got, err := w.GetTableWorkspaceID(context.Background(), "id-zz_owned"); err != nil || got != "w1" {
		t.Errorf("owned table: %q, %v; want w1", got, err)
	}
	if got, err := w.GetTableWorkspaceID(context.Background(), "no-such-table"); err != nil || got != "" {
		t.Errorf("missing table: %q, %v; want empty", got, err)
	}
}

func TestCreateIndexesReportsFailures(t *testing.T) {
	requireDB(t)
	mustExec(t, "DROP TABLE IF EXISTS `zz_test_bad_index`")
	mustExec(t, "CREATE TABLE `zz_test_bad_index` (id VARCHAR(36) NOT NULL PRIMARY KEY)")
	t.Cleanup(func() { _, _ = testDB.Exec("DROP TABLE IF EXISTS `zz_test_bad_index`") })

	tx, err := testDB.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()

	if err := createIndexesTx(tx, "zz_test_bad_index", dynamicTableLayout{indexes: [][]string{{"no_such_column"}}}); err == nil {
		t.Fatal("an index on a missing column was reported as created")
	}
}

func TestDynamicTablesTakeTheDatabaseCollation(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_tables")

	var charset, collation, utf8mb4Default string
	if err := testDB.QueryRow("SELECT @@character_set_database, @@collation_database").Scan(&charset, &collation); err != nil {
		t.Fatalf("read database collation: %v", err)
	}
	if err := testDB.QueryRow("SELECT DEFAULT_COLLATE_NAME FROM information_schema.CHARACTER_SETS WHERE CHARACTER_SET_NAME = 'utf8mb4'").Scan(&utf8mb4Default); err != nil {
		t.Fatalf("read utf8mb4 default: %v", err)
	}

	want := "utf8mb4_unicode_ci"
	if want == utf8mb4Default {
		want = "utf8mb4_bin"
	}
	mustExec(t, "ALTER DATABASE `"+testDBName+"` CHARACTER SET utf8mb4 COLLATE "+want)
	t.Cleanup(func() {
		_, _ = testDB.Exec("ALTER DATABASE `" + testDBName + "` CHARACTER SET " + charset + " COLLATE " + collation)
	})

	inTx := func(create func(*workspaceRepository, *sql.Tx, string) error) func(*workspaceRepository, string) error {
		return func(w *workspaceRepository, name string) error {
			tx, err := w.Db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if err := create(w, tx, name); err != nil {
				return err
			}
			return tx.Commit()
		}
	}
	creators := map[string]func(*workspaceRepository, string) error{
		"zz_coll_task": createTaskTable,
		"zz_coll_link": inTx(func(w *workspaceRepository, tx *sql.Tx, name string) error {
			return w.createLinkTableDDLTx(tx, name)
		}),
		"zz_coll_select": inTx(func(w *workspaceRepository, tx *sql.Tx, name string) error {
			return w.createSingleSelectTableTx(tx, "w1", "id-"+name, name, false, "", true)
		}),
	}
	for name, create := range creators {
		createDynamicTable(t, name, create)

		var got string
		if err := testDB.QueryRow("SELECT TABLE_COLLATION FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?", name).Scan(&got); err != nil {
			t.Fatalf("read collation of %s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s collation = %s, want the database's %s", name, got, want)
		}
	}
}
