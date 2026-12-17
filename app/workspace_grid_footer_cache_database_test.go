// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/twigex/twigex/model"
)

// A footer kept from an earlier request must be what working it out again
// gives: for each user as their row rules and hidden fields leave the table,
// after a change to the table or to the rows its rollups read, and for
// requests that come in together.
func TestAKeptFooterMatchesWorkingItOutAgain(t *testing.T) {
	s := newRealtimeScene(t, 3, 2, true)
	ctx := context.Background()

	footer := func(user model.User, tableID string) map[string]any {
		t.Helper()

		totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, tableID, "", model.FilterPayload{}, user)
		if appErr != nil {
			t.Fatalf("footer: %v", appErr)
		}

		return totals
	}

	fresh := func(user model.User, tableID string) map[string]any {
		t.Helper()

		s.a.footers = footerCache{}

		return footer(user, tableID)
	}

	check := func(step string, user model.User, tableID string) map[string]any {
		t.Helper()

		got := footer(user, tableID)
		if want := fresh(user, tableID); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %s's footer of %s = %v, working it out again gives %v", step, user.Username, tableID, got, want)
		}

		return got
	}

	footer(s.boss, s.lines)
	footer(s.boss, s.orders)
	footer(s.clerk, s.orders)
	before := check("first", s.boss, s.lines)
	ordersBefore := check("first", s.boss, s.orders)
	clerkBefore := check("first", s.clerk, s.orders)

	if reflect.DeepEqual(ordersBefore, clerkBefore) {
		t.Fatalf("the clerk's footer %v is the boss's, so it proves nothing about keeping them apart", clerkBefore)
	}

	footer(s.boss, s.lines)
	footer(s.boss, s.orders)
	s.set(s.boss, s.lines, s.lineIDs[0], s.price, "99")
	if after := check("after a line changed", s.boss, s.lines); reflect.DeepEqual(after, before) {
		t.Errorf("the lines' footer %v did not change with a line", after)
	}

	if after := check("after a line changed", s.boss, s.orders); reflect.DeepEqual(after, ordersBefore) {
		t.Errorf("the orders' footer %v did not change with a line their rollups read", after)
	}

	footer(s.clerk, s.orders)
	s.a.WorkspaceRoles = &limitedRoles{linesTable: s.lines, orderField: s.order, orders: s.orderIDs[:2]}
	if after := check("after the clerk's rows grew", s.clerk, s.orders); reflect.DeepEqual(after, clerkBefore) {
		t.Errorf("the clerk's footer %v did not change with their row rule", after)
	}

	s.a.footers = footerCache{}
	want := footer(s.boss, s.lines)
	s.a.footers = footerCache{}
	var wg sync.WaitGroup
	got := make([]map[string]any, 8)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()

			totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.lines, "", model.FilterPayload{}, s.boss)
			if appErr == nil {
				got[i] = totals
			}
		}()
	}

	wg.Wait()
	for i, totals := range got {
		if !reflect.DeepEqual(totals, want) {
			t.Errorf("request %d asking together got %v, want %v", i, totals, want)
		}
	}
}
