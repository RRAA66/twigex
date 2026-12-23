// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/twigex/twigex/model"
)

// checkStoredRollups fails the test where a live row of the tables stores a
// rollup other than what its linked rows give now.
func checkStoredRollups(t *testing.T, a *App, db *sql.DB, step string, tableIDs ...string) {
	t.Helper()

	ctx := context.Background()
	for _, tableID := range tableIDs {
		engine := a.tableCalculationsOf(ctx, tableID)
		if tableID == "" || engine == nil || len(engine.rollups) == 0 {
			continue
		}

		stored := storedRowsOf(t, a, db, tableID)
		live := make([]map[string]any, len(stored))
		for i, row := range stored {
			live[i] = maps.Clone(row)
		}

		if err := a.readRollups(withEveryRollupRow(ctx), tableID, engine.rollups, live); err != nil {
			t.Fatalf("%s: rollups of %s: %v", step, tableID, err)
		}

		for i, row := range stored {
			for _, r := range engine.rollups {
				if got, want := fmt.Sprint(row[r.name]), fmt.Sprint(live[i][r.name]); got != want {
					t.Errorf("%s: row %s stores %s = %q, its linked rows give %q", step, row["name"], r.name, got, want)
				}
			}
		}
	}
}

// storedRowsOf reads every live row of a table as the database holds it.
func storedRowsOf(t *testing.T, a *App, db *sql.DB, tableID string) []map[string]any {
	t.Helper()

	table, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		t.Fatalf("table name: %v", err)
	}

	var ids []string
	found, err := db.Query("SELECT id FROM `" + table + "` WHERE deleted_at IS NULL OR deleted_at = 0 ORDER BY id")
	if err != nil {
		t.Fatalf("row ids: %v", err)
	}

	for found.Next() {
		var id string
		if err := found.Scan(&id); err != nil {
			t.Fatalf("row id: %v", err)
		}

		ids = append(ids, id)
	}

	found.Close()

	if len(ids) == 0 {
		return nil
	}

	rows, err := a.Store.Workspace.GetTasksByIDs(context.Background(), table, ids, model.SQLFilter{})
	if err != nil {
		t.Fatalf("rows: %v", err)
	}

	for _, row := range rows {
		for name, v := range row {
			if b, ok := v.([]byte); ok {
				row[name] = string(b)
			}
		}
	}

	return rows
}

func TestEveryWriteToALookupSceneKeepsItsStoredRollups(t *testing.T) {
	s := newLookupScene(t)
	s.a.rollupsStored.Store(true)
	ctx := context.Background()
	count := s.field(s.orders, "calculations", "", "Lines", rollupOver(s.lines, s.linkBack(s.orders, s.lines), "", "COUNT"))
	check := func(step string) {
		t.Helper()
		checkStoredRollups(t, s.a, s.db, step, s.orders, s.lines)
	}

	check("a COUNT rollup added")
	if got := storedValue(t, s.realtimeScene, s.orders, s.orderIDs[0], count); got != "2" {
		t.Errorf("ORD-1 stores %s lines, want 2", got)
	}

	s.set(s.boss, s.lines, s.lineIDs[0], s.qty, "7")
	check("a line's quantity edited")

	s.set(s.boss, s.products, s.widget, s.listPrice, "5.75")
	check("a product's price edited")

	second := s.task(s.orders, "ORD-2")
	s.orderIDs = append(s.orderIDs, second)
	line := s.task(s.lines, "Line 3")
	s.link(s.boss, line, second)
	s.set(s.boss, s.lines, line, s.qty, "2")
	s.pick(line, []string{s.gizmo}, nil)
	check("a line added to a new order")

	s.link(s.boss, s.lineIDs[1], second, s.orderIDs[0])
	check("a line moved to another order")

	s.link(s.boss, line, "", second)
	check("a line taken out of its order")

	if _, appErr := s.a.DeleteWorkspaceTask(ctx, s.ws, s.lines, s.lineIDs[0], s.boss); appErr != nil {
		t.Fatalf("delete a line: %v", appErr)
	}

	check("a line deleted")
	if got := storedValue(t, s.realtimeScene, s.orders, s.orderIDs[0], s.total); got != "0" {
		t.Errorf("ORD-1 stores a total of %s once its lines went, want 0", got)
	}
}

// storedValue is a field of a row as the database holds it.
func storedValue(t *testing.T, s *realtimeScene, tableID, id, field string) string {
	t.Helper()

	for _, row := range storedRowsOf(t, s.a, s.db, tableID) {
		if row["id"] == id {
			return fmt.Sprint(row[field])
		}
	}

	t.Fatalf("no row %s", id)

	return ""
}

func TestConcurrentLineEditsLeaveTheRightStoredSum(t *testing.T) {
	s := newLookupScene(t)
	s.a.rollupsStored.Store(true)

	var lines []string
	for i := range 8 {
		line := s.task(s.lines, fmt.Sprintf("More %d", i))
		s.link(s.boss, line, s.orderIDs[0])
		s.pick(line, []string{s.widget}, nil)
		lines = append(lines, line)
	}

	var wg sync.WaitGroup
	for i, line := range lines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for round := range 5 {
				value := fmt.Sprint(1 + (i+round)%4)
				if _, appErr := s.a.UpdateWorkspaceTask(context.Background(), s.ws, s.lines, line, s.qty, value, s.boss, "", false); appErr != nil {
					t.Errorf("edit %s: %v", line, appErr)
				}
			}
		}()
	}

	wg.Wait()
	checkStoredRollups(t, s.a, s.db, "after concurrent edits", s.orders)
}

func TestTheFirstStoringFillsTheRollupsOfRowsSavedBefore(t *testing.T) {
	s := newLookupScene(t)

	table, err := s.a.Store.Workspace.GetTableName(s.orders)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.db.Exec("UPDATE `" + table + "` SET `" + s.total + "` = NULL, `" + s.prices + "` = NULL"); err != nil {
		t.Fatal(err)
	}

	if err := s.a.storeRollups(context.Background()); err != nil {
		t.Fatalf("store the rollups: %v", err)
	}

	checkStoredRollups(t, s.a, s.db, "after the first storing", s.orders)
	if got := storedValue(t, s.realtimeScene, s.orders, s.orderIDs[0], s.total); got != "138.75" {
		t.Errorf("ORD-1 stores a total of %s, want 3 x 4.25 + 12 x 10.50", got)
	}
}

func TestAStoredRollupIsReadAndSortedAsTheLinkedRowsGiveIt(t *testing.T) {
	s := newLookupScene(t)
	s.a.rollupsStored.Store(true)
	ctx := context.Background()

	for i, qty := range []string{"1", "30", "5"} {
		order := s.task(s.orders, fmt.Sprintf("ORD-%d", i+2))
		line := s.task(s.lines, fmt.Sprintf("Extra %d", i))
		s.link(s.boss, line, order)
		s.set(s.boss, s.lines, line, s.qty, qty)
		s.pick(line, []string{s.gizmo}, nil)
	}

	sortedBy := func(direction string) []string {
		t.Helper()

		filters := model.FilterPayload{Limit: 50, Sort: []model.SortParam{{Field: s.total, Direction: direction}}}
		data, appErr := s.a.GetFilteredTableData(ctx, s.ws, s.orders, "", filters, s.boss, false)
		if appErr != nil {
			t.Fatalf("orders: %v", appErr)
		}

		var got []string
		for _, row := range data.DataBase {
			got = append(got, fmt.Sprint(row["name"], "=", row[s.total]))
		}

		return got
	}

	stored := sortedBy("desc")
	s.a.rollupsStored.Store(false)
	live := sortedBy("desc")
	if !slices.Equal(stored, live) || !slices.Equal(stored, []string{"ORD-3=315", "ORD-1=138.75", "ORD-4=52.5", "ORD-2=10.5"}) {
		t.Errorf("sorted by the stored total %v, worked out %v", stored, live)
	}

	s.a.rollupsStored.Store(true)
	footer, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.orders, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("footer: %v", appErr)
	}

	if got := footer[s.total]; got != 516.75 {
		t.Errorf("footer of the stored totals %v, want 516.75", got)
	}
}

func TestAMemberUnderARowRuleGetsRollupsAndTotalsOverOnlyTheirRows(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, true)
	ctx := context.Background()

	footer := func(user model.User) any {
		t.Helper()

		totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.orders, "", model.FilterPayload{}, user)
		if appErr != nil {
			t.Fatalf("footer for %s: %v", user.Username, appErr)
		}

		return totals[s.count]
	}

	counts := func(user model.User) []string {
		t.Helper()

		filters := model.FilterPayload{Limit: 50, Sort: []model.SortParam{{Field: s.count, Direction: "asc"}}}
		data, appErr := s.a.GetFilteredTableData(ctx, s.ws, s.orders, "", filters, user, false)
		if appErr != nil {
			t.Fatalf("orders for %s: %v", user.Username, appErr)
		}

		var got []string
		for _, row := range data.DataBase {
			got = append(got, fmt.Sprint(row["name"], "=", row[s.count]))
		}

		return got
	}

	if got := footer(s.boss); got != 4.0 {
		t.Errorf("the boss's footer counts %v lines, want 4", got)
	}

	if got := footer(s.clerk); got != 2.0 {
		t.Errorf("the clerk's footer counts %v lines, want only the 2 of the first order", got)
	}

	if got := counts(s.clerk); !slices.Equal(got, []string{"Order 2=0", "Order 1=2"}) {
		t.Errorf("the clerk's orders by their line count %v, want Order 2 with none they see first", got)
	}

	if got := slices.Sorted(slices.Values(counts(s.boss))); !slices.Equal(got, []string{"Order 1=2", "Order 2=2"}) {
		t.Errorf("the boss's orders by their line count %v, want both at 2", got)
	}
}
