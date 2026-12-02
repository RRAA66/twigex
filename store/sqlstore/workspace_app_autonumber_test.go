// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/twigex/twigex/db"
	"github.com/twigex/twigex/model"
)

func setupNumberedTable(t *testing.T) *workspaceRepository {
	t.Helper()
	requireDB(t)
	cleanTables(t, append(slices.Clone(appSubmitTables), "workspace_field_sequences")...)

	createDynamicTable(t, "zz_numbered", createTaskTable)
	mustExec(t, "ALTER TABLE zz_numbered ADD COLUMN number VARCHAR(50) NULL, ADD COLUMN code VARCHAR(50) NULL")

	return &workspaceRepository{Db: testDB}
}

// numberedWrite is one app's submission of one row numbered in field.
func numberedWrite(appID, field string) model.AppSessionWrite {
	session := model.WorkspaceAppSession{ID: model.NewID(), AppID: appID, SubmittedBy: "u1", SubmittedAt: 100}
	row := model.AppRowWrite{
		ID: model.NewID(), WorkspaceID: "ws", TableID: "t-n", TableName: "zz_numbered", CreatedAt: 100,
		Values:     map[string]any{"created_by": "u1"},
		AutoNumber: &model.AppAutoNumber{Field: field, Prefix: "INV-", Padding: 4, Name: true},
	}

	return model.AppSessionWrite{
		Session:     session,
		Rows:        []model.AppRowWrite{row},
		Submissions: []model.WorkspaceAppSubmission{{ID: model.NewID(), SessionID: session.ID, AppID: appID, SectionID: "sec-" + appID, TaskID: row.ID}},
	}
}

func submitNumbered(t *testing.T, w *workspaceRepository, appID, field string) string {
	t.Helper()
	write := numberedWrite(appID, field)
	if err := w.CreateAppSession(context.Background(), write); err != nil {
		t.Fatalf("CreateAppSession: %v", err)
	}

	return storedValue(t, write.Rows[0].ID, field)
}

func storedValue(t *testing.T, rowID, field string) string {
	t.Helper()
	var v string
	if err := testDB.QueryRow("SELECT COALESCE("+field+", '') FROM zz_numbered WHERE id = ?", rowID).Scan(&v); err != nil {
		t.Fatalf("read %s: %v", field, err)
	}

	return v
}

func TestCreateAppSessionNumbersConcurrentSubmissionsOneAfterAnother(t *testing.T) {
	w := setupNumberedTable(t)

	const submits = 20
	writes := make([]model.AppSessionWrite, submits)
	errs := make([]error, submits)
	var wg sync.WaitGroup
	for i := range writes {
		writes[i] = numberedWrite(fmt.Sprintf("app-%d", i%2), "number")
		wg.Go(func() { errs[i] = w.CreateAppSession(context.Background(), writes[i]) })
	}

	wg.Wait()

	var got []string
	for i, write := range writes {
		if errs[i] != nil {
			t.Fatalf("submission %d: %v", i, errs[i])
		}

		got = append(got, storedValue(t, write.Rows[0].ID, "number"))
	}

	slices.Sort(got)
	for i, v := range got {
		if want := fmt.Sprintf("INV-%04d", i+1); v != want {
			t.Fatalf("numbers %v, want INV-0001 to INV-%04d once each", got, submits)
		}
	}
}

func TestCreateAppSessionSharesACounterPerTableColumn(t *testing.T) {
	w := setupNumberedTable(t)

	got := []string{
		submitNumbered(t, w, "app-1", "number"),
		submitNumbered(t, w, "app-2", "number"),
		submitNumbered(t, w, "app-1", "number"),
		submitNumbered(t, w, "app-2", "code"),
	}

	if want := []string{"INV-0001", "INV-0002", "INV-0003", "INV-0001"}; !slices.Equal(got, want) {
		t.Errorf("numbers %v, want %v: two apps share a column's counter, another column has its own", got, want)
	}
}

func TestCreateAppSessionTakesNoNumberWhenItFails(t *testing.T) {
	w := setupNumberedTable(t)

	failing := numberedWrite("app-1", "number")
	failing.Rows = append(failing.Rows, model.AppRowWrite{ID: "bad", TableID: "t-gone", TableName: "zz_no_such_table", Values: map[string]any{}})
	if err := w.CreateAppSession(context.Background(), failing); err == nil {
		t.Fatal("CreateAppSession wrote to a missing table")
	}

	if n := countRows(t, testDB, "SELECT COUNT(*) FROM zz_numbered"); n != 0 {
		t.Fatalf("the failed submission left %d rows", n)
	}

	if got := submitNumbered(t, w, "app-1", "number"); got != "INV-0001" {
		t.Errorf("next number %s, want INV-0001", got)
	}
}

func TestCreateAppSessionSkipsANumberALiveRowHas(t *testing.T) {
	w := setupNumberedTable(t)
	mustExec(t, `INSERT INTO zz_numbered (id, name, number, deleted_at) VALUES
		('typed-2', 'by hand', 'INV-0002', 0), ('typed-3', 'by hand', 'inv-0003', 0), ('deleted-4', 'gone', 'INV-0004', 1700000000)`)

	var got []string
	for range 3 {
		got = append(got, submitNumbered(t, w, "app-1", "number"))
	}

	if want := []string{"INV-0001", "INV-0004", "INV-0005"}; !slices.Equal(got, want) {
		t.Errorf("numbers %v, want %v", got, want)
	}
}

// typeNumbers stands in for the numbers from to to typed into Grid by hand.
func typeNumbers(t *testing.T, from, to int) {
	t.Helper()
	values := make([]string, 0, to-from+1)
	for n := from; n <= to; n++ {
		values = append(values, fmt.Sprintf("('typed-%d', 'by hand', 'INV-%04d', 0)", n, n))
	}

	mustExec(t, "INSERT INTO zz_numbered (id, name, number, deleted_at) VALUES "+strings.Join(values, ", "))
}

func TestCreateAppSessionSkipsARunOfTakenNumbersLongerThanOneLook(t *testing.T) {
	w := setupNumberedTable(t)
	typeNumbers(t, 1, autoNumberBatch+5)

	want := fmt.Sprintf("INV-%04d", autoNumberBatch+6)
	if got := submitNumbered(t, w, "app-1", "number"); got != want {
		t.Errorf("next number %s, want %s", got, want)
	}
}

func TestCreateAppSessionRefusesWhenEveryNumberItMaySkipToIsTaken(t *testing.T) {
	w := setupNumberedTable(t)
	typeNumbers(t, 1, maxAutoNumberSkips)

	err := w.CreateAppSession(context.Background(), numberedWrite("app-1", "number"))
	if !errors.Is(err, errAutoNumbersTaken) {
		t.Fatalf("err = %v, want errAutoNumbersTaken", err)
	}

	typeNumbers(t, maxAutoNumberSkips+1, maxAutoNumberSkips+1)
	mustExec(t, "UPDATE zz_numbered SET deleted_at = 1700000000 WHERE id = 'typed-1000'")

	if got := submitNumbered(t, w, "app-1", "number"); got != "INV-1000" {
		t.Errorf("next number %s, want INV-1000, the last it may skip to", got)
	}
}

func TestCreateAppSessionNamesTheRowOnlyWhenAsked(t *testing.T) {
	w := setupNumberedTable(t)

	named := numberedWrite("app-1", "number")
	kept := numberedWrite("app-1", "number")
	kept.Rows[0].AutoNumber.Name = false
	kept.Rows[0].Values["name"] = "Typed name"
	for _, write := range []model.AppSessionWrite{named, kept} {
		if err := w.CreateAppSession(context.Background(), write); err != nil {
			t.Fatalf("CreateAppSession: %v", err)
		}
	}

	if got := storedValue(t, named.Rows[0].ID, "name"); got != "INV-0001" {
		t.Errorf("name %q, want INV-0001", got)
	}

	if got := storedValue(t, kept.Rows[0].ID, "name"); got != "Typed name" {
		t.Errorf("name %q, want the typed name kept", got)
	}
}

func TestMigration117CarriesTheHighestSectionCounterOver(t *testing.T) {
	requireDB(t)
	resetWorkspaceAppTables(t)
	cleanTables(t, "workspace_field_sequences")

	for _, s := range []struct {
		id, table, field string
		current          int
	}{
		{"s1", "t-x", "number", 5},
		{"s2", "t-x", "number", 9},
		{"s3", "t-x", "code", 2},
		{"s4", "t-y", "number", 7},
		{"s5", "t-y", "", 3},
	} {
		mustExec(t, "INSERT INTO workspace_app_sections (id, app_id, table_id, workspace_id, auto_number_field) VALUES (?, 'app', ?, 'ws', ?)", s.id, s.table, s.field)
		mustExec(t, "INSERT INTO workspace_app_sequences (section_id, current_val) VALUES (?, ?)", s.id, s.current)
	}

	migration, err := fs.ReadFile(db.FS, "mysql/117_create_workspace_field_sequences.up.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}

	for stmt := range strings.SplitSeq(string(migration), ";") {
		if strings.TrimSpace(stmt) != "" {
			mustExec(t, stmt)
		}
	}

	rows, err := testDB.Query("SELECT table_id, field_name, current_val FROM workspace_field_sequences ORDER BY table_id, field_name")
	if err != nil {
		t.Fatalf("read counters: %v", err)
	}

	defer rows.Close()

	var got []string
	for rows.Next() {
		var table, field string
		var current int
		if err := rows.Scan(&table, &field, &current); err != nil {
			t.Fatalf("scan: %v", err)
		}

		got = append(got, fmt.Sprintf("%s.%s=%d", table, field, current))
	}

	if want := []string{"t-x.code=2", "t-x.number=9", "t-y.number=7"}; !slices.Equal(got, want) {
		t.Errorf("counters %v, want %v", got, want)
	}
}
