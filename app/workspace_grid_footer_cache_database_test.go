// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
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

// ownOrdersRoles shows the clerk only the orders assigned to them, and so,
// through the lines' parent, only those orders' lines.
type ownOrdersRoles struct{ orders string }

func (r ownOrdersRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if !slices.ContainsFunc(in.Roles, func(role model.ProjectWorkspaceRole) bool { return role.Name == "clerk" }) {
		return openAccess{}
	}

	return ownOrdersAccess{orders: r.orders}
}

type ownOrdersAccess struct {
	openAccess
	orders string
}

func (o ownOrdersAccess) RowScopes(tableID string) []model.RowScope {
	if tableID != o.orders {
		return nil
	}

	return []model.RowScope{{OwnerColumn: "assignee"}}
}

// A lines footer reads which parents the viewer sees, so a change to a parent
// must not leave a footer kept from before it.
func TestAKeptLinesFooterFollowsTheParentsTheViewerSees(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	ctx := context.Background()
	s.a.WorkspaceRoles = ownOrdersRoles{orders: s.orders}

	footer := func() map[string]any {
		t.Helper()

		totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.lines, "", model.FilterPayload{}, s.clerk)
		if appErr != nil {
			t.Fatalf("footer: %v", appErr)
		}

		return totals
	}

	s.set(s.boss, s.orders, s.orderIDs[0], "assignee", s.clerk.ID)
	before := footer()

	s.set(s.boss, s.orders, s.orderIDs[0], "assignee", s.boss.ID)
	got := footer()

	s.a.footers = footerCache{}
	want := footer()
	if reflect.DeepEqual(before, want) {
		t.Fatalf("the clerk's footer %v did not change with the order, so it proves nothing", want)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("after the order was reassigned the clerk's lines footer = %v, working it out again gives %v", got, want)
	}
}

// Converting lines and storing the row formulas at start write rows without
// telling anyone, so they must still forget the footers over what they wrote.
func TestWritesThatAreNotPublishedStillForgetKeptFooters(t *testing.T) {
	s := newRealtimeScene(t, 2, 2, false)
	ctx := context.Background()

	written := func() map[string]uint64 {
		s.a.footers.mu.Lock()
		defer s.a.footers.mu.Unlock()

		return maps.Clone(s.a.footers.writes)
	}

	before := written()
	_, appErr := s.a.ConvertLines(ctx, s.ws, s.lines, model.LinesConvertRequest{LinesOfTableID: s.orders, LinkField: s.order}, s.boss)
	if appErr != nil {
		t.Fatalf("convert lines: %v", appErr)
	}

	after := written()
	for _, tableID := range []string{s.lines, s.orders} {
		if after[tableID] == before[tableID] {
			t.Errorf("converting the lines left the writes to %s at %d", tableID, after[tableID])
		}
	}

	before = written()
	if err := s.a.storeRowFormulas(ctx); err != nil {
		t.Fatalf("store row formulas: %v", err)
	}

	if after := written(); after[s.lines] == before[s.lines] {
		t.Errorf("storing the row formulas left the writes to the lines at %d", after[s.lines])
	}
}

// rollupsCancelledOnce fails the first rollup read as a request does when
// its tab cancels it.
type rollupsCancelledOnce struct {
	store.WorkspaceStore
	failed bool
}

func (s *rollupsCancelledOnce) GetRollupValues(ctx context.Context, q model.RollupQuery) ([]model.RollupValues, error) {
	if !s.failed {
		s.failed = true

		return nil, context.Canceled
	}

	return s.WorkspaceStore.GetRollupValues(ctx, q)
}

// A footer whose rollups could not be read is not a footer: it must not be
// kept and shown to the next request as blank totals.
func TestAFooterWhoseRollupsFailedIsNotKept(t *testing.T) {
	s := newRealtimeScene(t, 3, 2, true)
	ctx := context.Background()

	want, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.orders, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("footer: %v", appErr)
	}

	s.a.footers = footerCache{}
	stored := s.a.Store.Workspace
	s.a.Store.Workspace = &rollupsCancelledOnce{WorkspaceStore: stored}
	defer func() { s.a.Store.Workspace = stored }()

	if totals, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.orders, "", model.FilterPayload{}, s.boss); appErr == nil && !reflect.DeepEqual(totals, want) {
		t.Errorf("the footer whose rollups failed answered %v, want an error", totals)
	}

	got, appErr := s.a.GetFilteredTableFooter(ctx, s.ws, s.orders, "", model.FilterPayload{}, s.boss)
	if appErr != nil {
		t.Fatalf("footer after the failed one: %v", appErr)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("after a footer whose rollups failed the next request got %v, want %v", got, want)
	}
}
