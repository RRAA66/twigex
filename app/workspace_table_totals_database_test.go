// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/twigex/twigex/model"
)

// A footer read from a table's kept totals must be what totalling its rows
// gives, after each kind of write, for all rows and for a status filter, and
// a member under a row rule still gets the totals of only their rows.
func TestAFooterFromKeptTotalsMatchesTotallingTheRows(t *testing.T) {
	s := newRealtimeScene(t, 3, 2, false)
	ctx := context.Background()

	statusFilter := func(status string) model.FilterPayload {
		values, _ := json.Marshal([]string{status})

		return model.FilterPayload{FlatFilters: []model.Filter{{Field: "status", Operator: "is", Value: string(values)}}}
	}

	footer := func(user model.User, filters model.FilterPayload) map[string]any {
		t.Helper()
		s.a.footers = footerCache{}

		totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.lines, "", filters, user)
		if appErr != nil {
			t.Fatalf("footer: %v", appErr)
		}

		return totals
	}

	fromRows := func(user model.User, filters model.FilterPayload) map[string]any {
		t.Helper()
		if _, err := s.db.Exec("INSERT INTO workspace_table_total_deltas (table_id, epoch, field) VALUES (?, 0, '*')", s.lines); err != nil {
			t.Fatal(err)
		}

		defer func() {
			if _, err := s.db.Exec("DELETE FROM workspace_table_total_deltas WHERE table_id = ? AND epoch = 0", s.lines); err != nil {
				t.Fatal(err)
			}
		}()

		return footer(user, filters)
	}

	if built, err := s.a.Store.Workspace.BuildTableTotals(ctx, s.lines); err != nil || !built {
		t.Fatalf("built %v: %v", built, err)
	}

	var done string
	if err := s.db.QueryRow("SELECT id FROM `" + linkedStatusTable(t, s.db, s.lines) + "` ORDER BY name LIMIT 1").Scan(&done); err != nil {
		t.Fatal(err)
	}

	check := func(step string) {
		t.Helper()
		tableName, err := s.a.Store.Workspace.GetTableName(s.lines)
		if err != nil {
			t.Fatal(err)
		}

		if _, ok, err := s.a.Store.Workspace.KeptColumnTotals(ctx, tableName, nil, []string{s.amount, s.doubled}, nil); err != nil || !ok {
			t.Fatalf("%s: the kept totals are not read (%v)", step, err)
		}

		for _, c := range []struct {
			user    model.User
			filters model.FilterPayload
		}{
			{s.boss, model.FilterPayload{}},
			{s.boss, statusFilter(done)},
			{s.clerk, model.FilterPayload{}},
		} {
			got, want := footer(c.user, c.filters), fromRows(c.user, c.filters)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s's footer %v, totalling the rows gives %v", step, c.user.Username, got, want)
			}
		}
	}

	check("built")

	s.set(s.boss, s.lines, s.lineIDs[0], s.price, "99.5")
	check("a price changed")

	s.set(s.boss, s.lines, s.lineIDs[1], "status", done)
	s.set(s.boss, s.lines, s.lineIDs[2], "status", done)
	check("statuses set")

	line := s.task(s.lines, "Line new")
	s.set(s.boss, s.lines, line, s.qty, "3")
	s.set(s.boss, s.lines, line, s.price, "1.25")
	check("a line added")

	if _, appErr := s.a.DeleteWorkspaceTask(ctx, s.ws, s.lines, s.lineIDs[1], s.boss); appErr != nil {
		t.Fatal(appErr)
	}

	check("a line deleted")

	if got := footer(s.boss, model.FilterPayload{})[s.amount]; got != 286.75 {
		t.Errorf("amount total %v, want the lines' amounts added up", got)
	}
}
