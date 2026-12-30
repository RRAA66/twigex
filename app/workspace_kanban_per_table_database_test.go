// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store/sqlstore"
)

// perTableRoles grants, per role name, the actions its per-table rights
// allow on the orders table, as the enterprise roles do. A per-table role
// holds no workspace-wide right.
type perTableRoles struct {
	orders  string
	actions map[string][]string
}

func (r *perTableRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	for _, role := range in.Roles {
		if actions, ok := r.actions[role.Name]; ok {
			return perTableAccess{orders: r.orders, actions: actions}
		}
	}

	return openAccess{}
}

type perTableAccess struct {
	openAccess
	orders  string
	actions []string
}

func (p perTableAccess) CanPerformRowAction(tableID, _, action string) bool {
	if tableID != p.orders {
		return false
	}

	for _, a := range p.actions {
		if a == action {
			return true
		}
	}

	return false
}

func TestGetKanbanData_PerTableRolesWithEditOrViewRightsReadTheBoard(t *testing.T) {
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
	ctx := context.Background()

	boss := createRealUser(t, a, "boss", model.SystemAdminRoleId)
	editor := createRealUser(t, a, "editor", model.SystemUserRoleId)
	looker := createRealUser(t, a, "looker", model.SystemUserRoleId)

	workspace, appErr := a.CreateProjectWorkspace(boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	orders, appErr := a.CreateWorkspaceTable(ctx, workspace.ID, "Orders", false, "", boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatalf("orders: %v", appErr)
	}

	if _, appErr := a.CreateWorkspaceTask(ctx, workspace.ID, orders.ID, "SO-1", "", "", model.NewTaskFields{}, boss, ""); appErr != nil {
		t.Fatalf("order: %v", appErr)
	}

	view, appErr := a.CreateView(ctx, workspace.ID, orders.ID, "", "Board", "kanban", true, boss, "status", "")
	if appErr != nil {
		t.Fatalf("kanban view: %v", appErr)
	}

	a.WorkspaceRoles = &perTableRoles{orders: orders.ID, actions: map[string][]string{
		"editor": {"view", model.PermissionCreateTask, model.PermissionUpdateTask},
		"looker": {"view"},
	}}

	for _, m := range []struct {
		user model.User
		role string
	}{{editor, "editor"}, {looker, "looker"}} {
		_, err := database.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, ?, ?, '', 'views_kanban', 1, 0, 0)",
			model.NewID(), workspace.ID, m.role, m.role)
		if err != nil {
			t.Fatalf("role %s: %v", m.role, err)
		}

		_, err = database.Exec("INSERT INTO workspace_members (id, user_id, workspace_id, role, date_joined) VALUES (?, ?, ?, ?, ?)",
			model.NewID(), m.user.ID, workspace.ID, m.role, time.Now().UnixMilli())
		if err != nil {
			t.Fatalf("member %s: %v", m.role, err)
		}
	}

	board := func(user model.User) (int, *model.AppError) {
		page, appErr := a.GetKanbanData(ctx, workspace.ID, orders.ID, view.ID, "", "", 20, model.FilterPayload{}, user)
		if appErr != nil {
			return 0, appErr
		}

		cards := 0
		for _, column := range page.Columns {
			cards += len(column.Tasks)
		}

		return cards, nil
	}

	for _, user := range []model.User{boss, editor, looker} {
		cards, appErr := board(user)
		if appErr != nil {
			t.Fatalf("%s cannot read the board: %v", user.Username, appErr)
		}

		if cards != 1 {
			t.Fatalf("%s sees %d cards, want 1", user.Username, cards)
		}
	}

}

type kanbanFixture struct {
	a         *App
	database  *sql.DB
	workspace *model.Workspace
	orders    *model.WorkspaceTable
	view      *model.WorkspaceView
	boss      model.User
}

func newKanbanFixture(t *testing.T) *kanbanFixture {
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
	ctx := context.Background()
	boss := createRealUser(t, a, "boss", model.SystemAdminRoleId)

	workspace, appErr := a.CreateProjectWorkspace(boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	orders, appErr := a.CreateWorkspaceTable(ctx, workspace.ID, "Orders", false, "", boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatalf("orders: %v", appErr)
	}

	if _, appErr := a.CreateWorkspaceTask(ctx, workspace.ID, orders.ID, "SO-1", "", "", model.NewTaskFields{}, boss, ""); appErr != nil {
		t.Fatalf("order: %v", appErr)
	}

	view, appErr := a.CreateView(ctx, workspace.ID, orders.ID, "", "Board", "kanban", true, boss, "status", "")
	if appErr != nil {
		t.Fatalf("kanban view: %v", appErr)
	}

	return &kanbanFixture{a: a, database: database, workspace: workspace, orders: orders, view: view, boss: boss}
}

func (b *kanbanFixture) addMember(t *testing.T, username, role, permissions string, perTable bool) model.User {
	user := createRealUser(t, b.a, username, model.SystemUserRoleId)

	_, err := b.database.Exec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, ?, ?, '', ?, ?, 0, 0)",
		model.NewID(), b.workspace.ID, role, role, permissions, perTable)
	if err != nil {
		t.Fatalf("role %s: %v", role, err)
	}

	_, err = b.database.Exec("INSERT INTO workspace_members (id, user_id, workspace_id, role, date_joined) VALUES (?, ?, ?, ?, ?)",
		model.NewID(), user.ID, b.workspace.ID, role, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("member %s: %v", role, err)
	}

	return user
}

func (b *kanbanFixture) cards(user model.User) ([]map[string]interface{}, *model.AppError) {
	page, appErr := b.a.GetKanbanData(context.Background(), b.workspace.ID, b.orders.ID, b.view.ID, "", "", 20, model.FilterPayload{}, user)
	if appErr != nil {
		return nil, appErr
	}

	var cards []map[string]interface{}
	for _, column := range page.Columns {
		cards = append(cards, column.Tasks...)
	}

	return cards, nil
}

func TestGetKanbanData_RefusesARoleThatDoesNotShowKanbanViews(t *testing.T) {
	b := newKanbanFixture(t)
	b.a.WorkspaceRoles = &perTableRoles{orders: b.orders.ID, actions: map[string][]string{
		"editor":     {"view", model.PermissionCreateTask, model.PermissionUpdateTask},
		"grideditor": {"view", model.PermissionCreateTask, model.PermissionUpdateTask},
		"oldeditor":  {"view", model.PermissionCreateTask, model.PermissionUpdateTask},
	}}

	editor := b.addMember(t, "editor", "editor", "views_kanban", true)
	gridEditor := b.addMember(t, "grideditor", "grideditor", "views_grid", true)
	oldEditor := b.addMember(t, "oldeditor", "oldeditor", "", true)
	gridWorker := b.addMember(t, "gridworker", "gridworker", "create_task update_task views_grid", false)

	for _, user := range []model.User{b.boss, editor, oldEditor} {
		cards, appErr := b.cards(user)
		if appErr != nil {
			t.Fatalf("%s cannot read the board: %v", user.Username, appErr)
		}

		if len(cards) != 1 {
			t.Fatalf("%s sees %d cards, want 1", user.Username, len(cards))
		}
	}

	for _, user := range []model.User{gridEditor, gridWorker} {
		if _, appErr := b.cards(user); appErr == nil || appErr.Status != http.StatusForbidden || appErr.ID != "workspace.forbidden" {
			t.Fatalf("%s, whose role shows no Kanban views, read the board: %v", user.Username, appErr)
		}
	}
}

type kanbanRoleAccess struct {
	openAccess
	orders     string
	actions    []string
	ownRows    bool
	hiddenDate bool
}

func (k kanbanRoleAccess) CanPerformRowAction(tableID, _, action string) bool {
	return tableID == k.orders && slices.Contains(k.actions, action)
}

func (k kanbanRoleAccess) TableHasPermission(tableID, action string) bool {
	return k.CanPerformRowAction(tableID, action, action)
}

func (k kanbanRoleAccess) RowScopes(tableID string) []model.RowScope {
	if !k.ownRows || tableID != k.orders {
		return nil
	}

	return []model.RowScope{{OwnerColumn: "created_by"}}
}

func (k kanbanRoleAccess) RestrictedFields(tableID string) map[string]string {
	if !k.hiddenDate || tableID != k.orders {
		return nil
	}

	return map[string]string{"due_date": "hidden"}
}

type kanbanRoles map[string]kanbanRoleAccess

func (r kanbanRoles) Resolve(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	for _, role := range in.Roles {
		if access, ok := r[role.Name]; ok {
			return access
		}
	}

	return openAccess{}
}

func TestGetKanbanData_AViewOnlyRoleReadsTheBoardButCannotChangeIt(t *testing.T) {
	b := newKanbanFixture(t)
	ctx := context.Background()
	edit := []string{"view", model.PermissionCreateTask, model.PermissionUpdateTask}
	b.a.WorkspaceRoles = kanbanRoles{
		"looker":     {orders: b.orders.ID, actions: []string{"view"}, hiddenDate: true},
		"ownlooker":  {orders: b.orders.ID, actions: []string{"view"}, ownRows: true},
		"owneditor":  {orders: b.orders.ID, actions: edit, ownRows: true},
		"gridlooker": {orders: b.orders.ID, actions: []string{"view"}},
	}

	looker := b.addMember(t, "looker", "looker", "views_kanban", true)
	ownLooker := b.addMember(t, "ownlooker", "ownlooker", "views_grid views_kanban", true)
	ownEditor := b.addMember(t, "owneditor", "owneditor", "views_kanban", true)
	gridLooker := b.addMember(t, "gridlooker", "gridlooker", "views_grid", true)

	mine, appErr := b.a.CreateWorkspaceTask(ctx, b.workspace.ID, b.orders.ID, "SO-2", "", "", model.NewTaskFields{}, ownEditor, "")
	if appErr != nil {
		t.Fatalf("owneditor's order: %v", appErr)
	}

	if cards, appErr := b.cards(b.boss); appErr != nil || len(cards) != 2 {
		t.Fatalf("admin sees %d cards (%v), want 2", len(cards), appErr)
	} else if _, ok := cards[0]["due_date"]; !ok {
		t.Fatalf("admin's cards have no due date: %v", cards[0])
	}

	cards, appErr := b.cards(looker)
	if appErr != nil || len(cards) != 2 {
		t.Fatalf("a view-only role sees %d cards (%v), want 2", len(cards), appErr)
	}

	for _, card := range cards {
		if _, ok := card["due_date"]; ok {
			t.Fatalf("a view-only role sees the hidden due date: %v", card)
		}
	}

	if cards, appErr := b.cards(ownEditor); appErr != nil || len(cards) != 1 || fmt.Sprint(cards[0]["id"]) != fmt.Sprint((*mine)["id"]) {
		t.Fatalf("owneditor sees %v (%v), want only their own order %v", cards, appErr, (*mine)["id"])
	}

	if cards, appErr := b.cards(ownLooker); appErr != nil || len(cards) != 0 {
		t.Fatalf("a view-only role that sees only its own rows sees %v (%v), want none", cards, appErr)
	}

	if _, appErr := b.cards(gridLooker); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("a view-only role without Kanban views read the board: %v", appErr)
	}

	forbidden := func(what string, appErr *model.AppError) {
		t.Helper()
		if appErr == nil || appErr.Status != http.StatusForbidden {
			t.Errorf("a view-only role could %s: %v", what, appErr)
		}
	}

	cardID := fmt.Sprint(cards[0]["id"])
	forbidden("move a card", b.a.MoveKanbanCard(ctx, b.workspace.ID, b.orders.ID, b.view.ID, cardID, "Unassigned", "", looker))

	_, appErr = b.a.UpdateWorkspaceTask(ctx, b.workspace.ID, b.orders.ID, cardID, "name", "SO-9", looker, "", false)
	forbidden("edit a card", appErr)

	_, appErr = b.a.CreateWorkspaceTask(ctx, b.workspace.ID, b.orders.ID, "SO-3", "", "", model.NewTaskFields{}, looker, "")
	forbidden("add a card", appErr)

	_, appErr = b.a.AddFieldValue(ctx, b.workspace.ID, b.orders.ID, "Waiting", "status", looker)
	forbidden("add a column", appErr)

	_, appErr = b.a.UpdateView(ctx, b.view.ID, b.workspace.ID, b.orders.ID, b.view.TaskOrder, b.view.Name, looker)
	forbidden("save the board's columns", appErr)
}
