// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

// customerRule shows the members holding the clerk or reader role only the
// orders of the allowed customers. A clerk may add and change orders; a
// reader may only look at them.
type customerRule struct {
	orders   string
	customer string
	allowed  []string
}

func (r *customerRule) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	for _, role := range in.Roles {
		if role.Name == "clerk" || role.Name == "reader" {
			return customerRuleAccess{rule: r, writes: role.Name == "clerk"}
		}
	}

	return openAccess{}
}

type customerRuleAccess struct {
	openAccess
	rule   *customerRule
	writes bool
}

func (c customerRuleAccess) RowScopes(tableID string) []model.RowScope {
	if tableID != c.rule.orders {
		return nil
	}

	return []model.RowScope{{Conditions: []model.RowCondition{{Field: c.rule.customer, RecordIDs: c.rule.allowed}}}}
}

func (c customerRuleAccess) CanPerformRowAction(_, _, _ string) bool { return c.writes }

type ownRowsScene struct {
	t         *testing.T
	a         *App
	ws        string
	boss      model.User
	clerk     model.User
	reader    model.User
	orders    string
	customers string
	customer  string
	alpha     string
	beta      string
	gamma     string
}

func newOwnRowsScene(t *testing.T) *ownRowsScene {
	t.Helper()

	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Server.License = &model.License{
		StartsAt:  time.Now().Add(-time.Hour).Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
		Features:  &model.Features{WorkspaceRoles: boolPtr(true)},
	}

	preferences, err := sqlstore.NewPreferencesRepository(database)
	if err != nil {
		t.Fatalf("preference store: %v", err)
	}

	a.Store.Preferences = preferences

	s := &ownRowsScene{t: t, a: a}
	s.boss = createRealUser(t, a, "boss", model.SystemAdminRoleId)
	s.clerk = createRealUser(t, a, "clerk", model.SystemUserRoleId)
	s.reader = createRealUser(t, a, "reader", model.SystemUserRoleId)

	workspace, appErr := a.CreateProjectWorkspace(s.boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	s.ws = workspace.ID
	ctx := context.Background()

	customers, appErr := a.CreateWorkspaceTable(ctx, s.ws, "Customers", false, "", s.boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatalf("customers: %v", appErr)
	}

	orders, appErr := a.CreateWorkspaceTable(ctx, s.ws, "Orders", false, "", s.boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatalf("orders: %v", appErr)
	}

	s.customers = customers.ID
	s.orders = orders.ID

	header, appErr := a.CreateWorkspaceTableField(ctx, s.ws, s.orders, "link", s.customers, s.boss, "", true, "Customer", "Orders", "", nil)
	if appErr != nil {
		t.Fatalf("customer field: %v", appErr)
	}

	s.customer = header.Name
	s.alpha = s.task(s.boss, s.customers, "Alpha")
	s.beta = s.task(s.boss, s.customers, "Beta")
	s.gamma = s.task(s.boss, s.customers, "Gamma")

	a.WorkspaceRoles = &customerRule{orders: s.orders, customer: s.customer, allowed: []string{s.alpha, s.beta}}

	for _, m := range []struct {
		user model.User
		role string
	}{{s.clerk, "clerk"}, {s.reader, "reader"}} {
		_, err := database.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, ?, ?, '', 'create_task update_task', 1, 0, 0)",
			model.NewID(), s.ws, m.role, m.role)
		if err != nil {
			t.Fatalf("role %s: %v", m.role, err)
		}

		_, err = database.Exec("INSERT INTO workspace_members (id, user_id, workspace_id, role, date_joined) VALUES (?, ?, ?, ?, ?)",
			model.NewID(), m.user.ID, s.ws, m.role, time.Now().UnixMilli())
		if err != nil {
			t.Fatalf("member %s: %v", m.role, err)
		}
	}

	return s
}

func (s *ownRowsScene) task(user model.User, tableID, name string) string {
	s.t.Helper()

	task, appErr := s.a.CreateWorkspaceTask(context.Background(), s.ws, tableID, name, "", "", model.NewTaskFields{}, user, "")
	if appErr != nil {
		s.t.Fatalf("task %s: %v", name, appErr)
	}

	return fmt.Sprint((*task)["id"])
}

func (s *ownRowsScene) link(user model.User, order, customer string) *model.AppError {
	_, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.orders, order, s.customer, []string{customer}, nil, user, false)

	return appErr
}

func (s *ownRowsScene) relink(user model.User, order string, add, remove []string) *model.AppError {
	_, appErr := s.a.ChangeTaskLinks(context.Background(), s.ws, s.orders, order, s.customer, add, remove, user, false)

	return appErr
}

func (s *ownRowsScene) customersOf(order string) []string {
	s.t.Helper()

	header, err := s.a.linkFieldHeader(s.orders, s.customer)
	if err != nil || header == nil {
		s.t.Fatalf("customer field: %v", err)
	}

	linked, err := s.a.Store.Workspace.GetLinkedIDsBatch(context.Background(), header.LinkedID, []string{order})
	if err != nil {
		s.t.Fatalf("links: %v", err)
	}

	var ids []string
	for _, item := range linked[order] {
		ids = append(ids, item.ID)
	}

	return ids
}

func wantRuleRefusal(t *testing.T, what string, appErr *model.AppError) {
	t.Helper()

	if appErr == nil || appErr.Status != http.StatusForbidden || appErr.ID != "workspace.row_rule_value_not_allowed" {
		t.Fatalf("%s gave %v, want workspace.row_rule_value_not_allowed", what, appErr)
	}
}

// sees reports whether the orders grid shows user the order, and whether
// they can open it.
func (s *ownRowsScene) sees(user model.User, order string) bool {
	s.t.Helper()

	opened := s.a.requireTaskAccess(user, s.ws, s.orders, order) == nil

	tableName, err := s.a.Store.Workspace.GetTableName(s.orders)
	if err != nil {
		s.t.Fatalf("table name: %v", err)
	}

	listed, err := s.a.Store.Workspace.RowsMatching(context.Background(), tableName, []string{order}, s.a.rowScope(user, s.ws, s.orders))
	if err != nil {
		s.t.Fatalf("rows matching: %v", err)
	}

	if opened != listed[order] {
		s.t.Fatalf("order %s: opened %v but listed %v", order, opened, listed[order])
	}

	return opened
}

func TestRowRule_MemberKeepsTheRowTheyAddedUntilItHasACustomer(t *testing.T) {
	s := newOwnRowsScene(t)

	added := s.task(s.clerk, s.orders, "SO-M1")
	if !s.sees(s.clerk, added) {
		t.Fatal("the clerk lost the order they just added")
	}

	if _, appErr := s.a.GetSubtasks(context.Background(), s.ws, s.orders, added, s.clerk); appErr != nil {
		t.Fatalf("the clerk cannot open the order they added: %v", appErr)
	}

	if appErr := s.link(s.clerk, added, s.alpha); appErr != nil {
		t.Fatalf("the clerk cannot give their order an allowed customer: %v", appErr)
	}

	if !s.sees(s.clerk, added) {
		t.Fatal("the clerk lost their order after giving it an allowed customer")
	}

	if !s.sees(s.boss, added) {
		t.Fatal("the admin does not see the clerk's order")
	}

	if !s.sees(s.reader, added) {
		t.Fatal("the reader does not see an order of an allowed customer")
	}
}

func TestRowRule_MemberDoesNotSeeRowsOutsideTheRule(t *testing.T) {
	s := newOwnRowsScene(t)

	moved := s.task(s.clerk, s.orders, "SO-M2")
	if appErr := s.link(s.boss, moved, s.gamma); appErr != nil {
		t.Fatalf("admin link: %v", appErr)
	}

	if s.sees(s.clerk, moved) {
		t.Fatal("the clerk sees their order after it went to a customer outside the rule")
	}

	if appErr := s.link(s.clerk, moved, s.alpha); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("the clerk changed an order outside the rule: %v", appErr)
	}

	empty := s.task(s.boss, s.orders, "SO-ADM")
	if s.sees(s.clerk, empty) {
		t.Fatal("the clerk sees an order without a customer that the admin added")
	}

	if appErr := s.link(s.clerk, empty, s.alpha); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("the clerk took over an order the admin added: %v", appErr)
	}

	for _, order := range []string{moved, empty} {
		if !s.sees(s.boss, order) {
			t.Fatalf("the admin does not see order %s", order)
		}
	}
}

func TestRowRule_MemberWithoutCreateRightCannotAddOrSeeOthersNewRows(t *testing.T) {
	s := newOwnRowsScene(t)

	_, appErr := s.a.CreateWorkspaceTask(context.Background(), s.ws, s.orders, "SO-R1", "", "", model.NewTaskFields{}, s.reader, "")
	if appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("the reader added an order: %v", appErr)
	}

	added := s.task(s.clerk, s.orders, "SO-M3")
	if s.sees(s.reader, added) {
		t.Fatal("the reader sees the clerk's order without a customer")
	}

	if appErr := s.link(s.reader, added, s.alpha); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("the reader changed the clerk's order: %v", appErr)
	}

	if !s.sees(s.clerk, added) {
		t.Fatal("the clerk lost the order they added")
	}
}

func TestRowRule_MemberCannotTakeARowOutOfTheirRows(t *testing.T) {
	s := newOwnRowsScene(t)

	order := s.task(s.boss, s.orders, "SO-A1")
	if appErr := s.link(s.boss, order, s.alpha); appErr != nil {
		t.Fatalf("admin link: %v", appErr)
	}

	wantRuleRefusal(t, "clearing the customer", s.relink(s.clerk, order, nil, []string{s.alpha}))
	// Branches that also check the picked record itself refuse Gamma first,
	// with workspace.record_not_allowed; either refusal keeps the order.
	if appErr := s.relink(s.clerk, order, []string{s.gamma}, []string{s.alpha}); appErr == nil || appErr.Status != http.StatusForbidden ||
		(appErr.ID != "workspace.row_rule_value_not_allowed" && appErr.ID != "workspace.record_not_allowed") {
		t.Fatalf("moving to a customer outside the rule gave %v, want a refusal", appErr)
	}

	if got := s.customersOf(order); !slices.Equal(got, []string{s.alpha}) {
		t.Fatalf("after the refusals the order links to %v, want Alpha", got)
	}

	if appErr := s.relink(s.clerk, order, []string{s.beta}, []string{s.alpha}); appErr != nil {
		t.Fatalf("the clerk cannot move the order to another allowed customer: %v", appErr)
	}

	if !s.sees(s.clerk, order) {
		t.Fatal("the clerk lost the order moved to an allowed customer")
	}

	if appErr := s.relink(s.boss, order, nil, []string{s.beta}); appErr != nil {
		t.Fatalf("the admin cannot clear the customer: %v", appErr)
	}
}

func TestRowRule_MemberCannotClearTheRuleFieldOfARowTheyAdded(t *testing.T) {
	s := newOwnRowsScene(t)

	added := s.task(s.clerk, s.orders, "SO-M4")
	if appErr := s.link(s.clerk, added, s.alpha); appErr != nil {
		t.Fatalf("clerk link: %v", appErr)
	}

	wantRuleRefusal(t, "clearing the customer of an own order", s.relink(s.clerk, added, nil, []string{s.alpha}))

	if !s.sees(s.clerk, added) || !slices.Equal(s.customersOf(added), []string{s.alpha}) {
		t.Fatal("the clerk's own order changed or went out of sight after a refused clear")
	}
}
