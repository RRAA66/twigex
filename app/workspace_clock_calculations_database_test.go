// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

// A large table stores its calculations that read the clock, shows and
// totals what is stored, stores them again on a save and every hour, and
// works them out on read again once it is small.
func TestAClockCalculationIsStoredOnALargeTableEveryHour(t *testing.T) {
	s := newRealtimeScene(t, 1, 1, false)
	ctx := context.Background()

	visits := s.table("Visits")
	fee := s.field(visits, "decimal", "", "Fee", nil)
	year := s.field(visits, "calculations", "", "Year", &model.FormulaSpec{Type: "expression", Source: "YEAR(TODAY()) + [" + fee + "]"})
	var ids []string
	for i := range 4 {
		id := s.task(visits, fmt.Sprintf("Visit %d", i+1))
		s.set(s.boss, visits, id, fee, strconv.Itoa(i+1))
		ids = append(ids, id)
	}

	table, err := s.a.Store.Workspace.GetTableName(visits)
	if err != nil {
		t.Fatal(err)
	}

	thisYear := time.Now().Year()
	live := func(i int) string { return strconv.Itoa(thisYear + i + 1) }

	shown := func(id string) string {
		t.Helper()
		data, appErr := s.a.GetFilteredTableData(ctx, s.ws, visits, "", model.FilterPayload{}, s.boss, false)
		if appErr != nil {
			t.Fatal(appErr)
		}

		for _, row := range data.DataBase {
			if fmt.Sprint(row["id"]) == id {
				return fmt.Sprint(row[year])
			}
		}

		t.Fatalf("row %s not shown", id)

		return ""
	}

	stored := func(id string) string {
		t.Helper()
		var v *string
		if err := s.db.QueryRow("SELECT `"+year+"` FROM `"+table+"` WHERE id = ?", id).Scan(&v); err != nil {
			t.Fatal(err)
		}

		if v == nil {
			return ""
		}

		return *v
	}

	stale := func(id string) {
		t.Helper()
		if _, err := s.db.Exec("UPDATE `"+table+"` SET `"+year+"` = '1' WHERE id = ?", id); err != nil {
			t.Fatal(err)
		}
	}

	mode := func() string {
		t.Helper()
		got, _, err := s.a.Store.Workspace.TableClock(ctx, visits)
		if err != nil {
			t.Fatal(err)
		}

		return got
	}

	stale(ids[0])
	if got := shown(ids[0]); got != live(0) {
		t.Errorf("a small table shows %s, want %s worked out on read", got, live(0))
	}

	now := time.Now()
	s.a.keepClockCalculations(ctx, map[string]int64{visits: 4}, now, 3, 2)
	if mode() != model.ClockStored {
		t.Fatalf("mode %s after the table grew, want stored", mode())
	}

	for i, id := range ids {
		if got := stored(id); got != live(i) {
			t.Errorf("row %d stores %q, want %s once the table stores them", i, got, live(i))
		}
	}

	stale(ids[1])
	if got := shown(ids[1]); got != "1" {
		t.Errorf("a large table shows %s, want the stored 1 until the hour's refresh", got)
	}

	s.a.keepClockCalculations(ctx, map[string]int64{visits: 4}, now, 3, 2)
	if got := stored(ids[1]); got != "1" {
		t.Errorf("stored %s, want 1 kept within the hour", got)
	}

	s.a.keepClockCalculations(ctx, map[string]int64{visits: 4}, now.Add(time.Hour), 3, 2)
	if got := stored(ids[1]); got != live(1) {
		t.Errorf("stored %s after the next hour began, want %s", got, live(1))
	}

	s.set(s.boss, visits, ids[2], fee, "10")
	if got := stored(ids[2]); got != strconv.Itoa(thisYear+10) {
		t.Errorf("a save stored %s, want %d", got, thisYear+10)
	}

	s.a.footers = footerCache{}
	totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, visits, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatal(appErr)
	}

	if want := float64(4*thisYear + 1 + 2 + 10 + 4); totals[year] != want {
		t.Errorf("footer %v, want %v", totals[year], want)
	}

	s.a.keepClockCalculations(ctx, map[string]int64{visits: 1}, now.Add(time.Hour), 3, 2)
	if mode() != model.ClockRead {
		t.Fatalf("mode %s after the table shrank, want read", mode())
	}

	stale(ids[3])
	if got := shown(ids[3]); got != live(3) {
		t.Errorf("a table back under the line shows %s, want %s worked out on read", got, live(3))
	}
}
