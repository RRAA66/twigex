// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

func createJunctionTable(w *workspaceRepository, name string) error {
	tx, err := w.Db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := w.createLinkTableDDLTx(tx, name); err != nil {
		return err
	}
	return tx.Commit()
}

func TestLockRowFieldsLocksEachFieldOnce(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_row_locks")
	w := &workspaceRepository{Db: testDB}
	ctx := context.Background()

	if err := w.LockRowFields(ctx, "w1", "t1", "row-1", []string{"name", "price"}); err != nil {
		t.Fatalf("LockRowFields: %v", err)
	}
	if err := w.LockRowFields(ctx, "w1", "t1", "row-1", []string{"price", "status"}); err != nil {
		t.Fatalf("locking a locked field again: %v", err)
	}
	if err := w.LockRowFields(ctx, "w1", "t1", "row-2", nil); err != nil {
		t.Fatalf("locking no fields: %v", err)
	}

	if n := countRows(t, testDB, "SELECT COUNT(*) FROM workspace_row_locks"); n != 3 {
		t.Errorf("locks = %d, want 3", n)
	}

	for _, tc := range []struct {
		table, row, field string
		want              bool
	}{
		{"t1", "row-1", "price", true},
		{"t1", "row-1", "assignee", false},
		{"t1", "row-2", "price", false},
		{"t2", "row-1", "price", false},
	} {
		got, err := w.IsFieldLocked(ctx, tc.table, tc.row, tc.field)
		if err != nil {
			t.Fatalf("IsFieldLocked: %v", err)
		}
		if got != tc.want {
			t.Errorf("%s/%s/%s locked = %v, want %v", tc.table, tc.row, tc.field, got, tc.want)
		}
	}
}

func TestGetLockedFieldsForRowsGroupsByRowInOneTable(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_row_locks")
	w := &workspaceRepository{Db: testDB}
	ctx := context.Background()

	for _, l := range []struct {
		table, row string
		fields     []string
	}{
		{"t1", "row-1", []string{"name", "price"}},
		{"t1", "row-2", []string{"status"}},
		{"t1", "row-3", []string{"name"}},
		{"t2", "row-1", []string{"other"}},
	} {
		if err := w.LockRowFields(ctx, "w1", l.table, l.row, l.fields); err != nil {
			t.Fatalf("LockRowFields: %v", err)
		}
	}

	locked, err := w.GetLockedFieldsForRows(ctx, "t1", []string{"row-1", "row-2", "row-9"})
	if err != nil {
		t.Fatalf("GetLockedFieldsForRows: %v", err)
	}

	first := slices.Sorted(slices.Values(locked["row-1"]))
	if len(locked) != 2 || !slices.Equal(first, []string{"name", "price"}) || !slices.Equal(locked["row-2"], []string{"status"}) {
		t.Errorf("locked = %v, want row-1 [name price] and row-2 [status]", locked)
	}

	empty, err := w.GetLockedFieldsForRows(ctx, "t1", nil)
	if err != nil || len(empty) != 0 {
		t.Errorf("no rows = %v, %v; want an empty map", empty, err)
	}
}

func TestAnyRowLockedLooksAtTheGivenRowsOfOneTable(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_row_locks")
	w := &workspaceRepository{Db: testDB}
	ctx := context.Background()

	if err := w.LockRowFields(ctx, "w1", "t1", "row-locked", []string{"price"}); err != nil {
		t.Fatalf("LockRowFields: %v", err)
	}
	if err := w.LockRowFields(ctx, "w1", "t2", "row-free", []string{"price"}); err != nil {
		t.Fatalf("LockRowFields: %v", err)
	}

	many := make([]string, 0, 2000)
	for i := range 1999 {
		many = append(many, fmt.Sprintf("row-%d", i))
	}

	for _, tc := range []struct {
		name string
		rows []string
		want bool
	}{
		{"no rows", nil, false},
		{"a free row", []string{"row-free"}, false},
		{"a row locked in another table only", []string{"row-free", "row-1"}, false},
		{"2,000 rows, the last one locked", append(many, "row-locked"), true},
		{"2,000 free rows", append(many[:1999:1999], "row-free"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := w.AnyRowLocked(ctx, "t1", tc.rows)
			if err != nil {
				t.Fatalf("AnyRowLocked: %v", err)
			}

			if got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCountMultiLinkedRowsCountsRowsWithMoreThanOneLink(t *testing.T) {
	requireDB(t)
	cleanTables(t, "workspace_tables", "workspace_relationships")
	createDynamicTable(t, "zz_multi_old", createJunctionTable)
	createDynamicTable(t, "zz_multi_new", createJunctionTable)

	for _, tb := range []struct{ id, name string }{{"j-old", "zz_multi_old"}, {"j-new", "zz_multi_new"}} {
		mustExec(t, `INSERT INTO workspace_tables (id, workspace_id, name, display_name, linked, single_select, parent_table_id, both_direction_link, second_table_id, folder_id, deleted_at)
			VALUES (?, 'w1', ?, '', 1, 0, 't-parent', 0, '', '', 0)`, tb.id, tb.name)
	}
	mustExec(t, `INSERT INTO workspace_relationships (id, workspace_id, table_id, linked_table_id, table_name, created_at, updated_at, deleted_at)
		VALUES ('r-old', 'w1', 't1', 'j-old', 'client', 1, 0, 0), ('r-new', 'w1', 't1', 'j-new', 'client', 2, 0, 0)`)

	mustExec(t, "INSERT INTO zz_multi_old VALUES ('o1', 't1', 'a', 'j-old', 'p1'), ('o2', 't1', 'a', 'j-old', 'p2'), ('o3', 't1', 'b', 'j-old', 'p1'), ('o4', 't1', 'b', 'j-old', 'p2')")
	mustExec(t, "INSERT INTO zz_multi_new VALUES "+
		"('n1', 't1', 'a', 'j-new', 'p1'), ('n2', 't1', 'a', 'j-new', 'p2'), ('n3', 't1', 'a', 'j-new', 'p3'), "+
		"('n4', 't1', 'b', 'j-new', 'p1'), "+
		"('n5', 't9', 'c', 'j-new', 'p1'), ('n6', 't9', 'c', 'j-new', 'p2')")

	w := &workspaceRepository{Db: testDB}
	got, err := w.CountMultiLinkedRows(context.Background(), "w1", "t1", "client")
	if err != nil {
		t.Fatalf("CountMultiLinkedRows: %v", err)
	}
	if got != 1 {
		t.Errorf("rows linked more than once = %d, want 1 (a in the newer link table)", got)
	}

	if _, err := w.CountMultiLinkedRows(context.Background(), "w2", "t1", "client"); err == nil {
		t.Error("another workspace's field was counted")
	}
}
