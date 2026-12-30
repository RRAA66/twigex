// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"net/http"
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

func TestGetKanbanData_PerTableRoleWithEditRightsReadsTheBoard(t *testing.T) {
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

	for _, user := range []model.User{boss, editor} {
		cards, appErr := board(user)
		if appErr != nil {
			t.Fatalf("%s cannot read the board: %v", user.Username, appErr)
		}

		if cards != 1 {
			t.Fatalf("%s sees %d cards, want 1", user.Username, cards)
		}
	}

	if _, appErr := board(looker); appErr == nil || appErr.Status != http.StatusForbidden {
		t.Fatalf("a role without edit rights read the board: %v", appErr)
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
