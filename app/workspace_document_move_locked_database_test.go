// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func TestAMemberMovesALockedDocumentButItsLockedFieldsStayLocked(t *testing.T) {
	database := openMigratedDatabase(t)
	a := realTaskApp(t, database)
	a.Store.Workspace.SetDocumentRules(documentRules{a})
	ctx := context.Background()

	boss := createRealUser(t, a, "boss", model.SystemAdminRoleId)
	clerk := createRealUser(t, a, "clerk", model.SystemUserRoleId)
	viewer := createRealUser(t, a, "viewer", model.SystemUserRoleId)

	workspace, appErr := a.CreateProjectWorkspace(boss.ID, "Shop", "")
	if appErr != nil {
		t.Fatalf("workspace: %v", appErr)
	}

	orders, appErr := a.CreateWorkspaceTable(ctx, workspace.ID, "Orders", false, "", boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatalf("orders: %v", appErr)
	}

	items, appErr := a.CreateWorkspaceTable(ctx, workspace.ID, "Items", false, "", boss, false, false, "", "", false)
	if appErr != nil {
		t.Fatalf("items: %v", appErr)
	}

	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	ordersTable, err := a.Store.Workspace.GetTableName(orders.ID)
	if err != nil {
		t.Fatalf("orders table name: %v", err)
	}

	mustExec("INSERT INTO workspace_table_rules (table_id, workspace_id, lines_of_table_id) VALUES (?, ?, ?)", items.ID, workspace.ID, orders.ID)

	created, appErr := a.CreateWorkspaceTask(ctx, workspace.ID, orders.ID, "SO-1", "", "", model.NewTaskFields{}, boss, "")
	if appErr != nil {
		t.Fatalf("order: %v", appErr)
	}

	order := fmt.Sprint((*created)["id"])
	if _, appErr := a.UpdateWorkspaceTask(ctx, workspace.ID, orders.ID, order, "description", "as sent", boss, "", false); appErr != nil {
		t.Fatalf("description: %v", appErr)
	}

	mustExec("INSERT INTO workspace_row_locks (id, workspace_id, table_id, row_id, field_name, created_at) VALUES (?, ?, ?, ?, 'description', 1)",
		model.NewID(), workspace.ID, orders.ID, order)

	for _, m := range []struct {
		user              model.User
		role, permissions string
	}{
		{clerk, "clerk", "create_task update_task views_grid"},
		{viewer, "viewer", "views_grid"},
	} {
		mustExec("INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, per_table_mode, created_at, updated_at) VALUES (?, ?, ?, ?, '', ?, 0, 0, 0)",
			model.NewID(), workspace.ID, m.role, m.role, m.permissions)
		mustExec("INSERT INTO workspace_members (id, user_id, workspace_id, role, date_joined) VALUES (?, ?, ?, ?, ?)",
			model.NewID(), m.user.ID, workspace.ID, m.role, time.Now().UnixMilli())
	}

	editRefused := func(when string) {
		t.Helper()
		_, appErr := a.UpdateWorkspaceTask(ctx, workspace.ID, orders.ID, order, "description", "changed", clerk, "", false)
		if appErr == nil || appErr.Status != http.StatusForbidden && appErr.Status != http.StatusConflict {
			t.Fatalf("%s: the clerk changed a locked field: %v", when, appErr)
		}

		var description string
		if err := database.QueryRow("SELECT description FROM "+ordersTable+" WHERE id = ?", order).Scan(&description); err != nil || description != "as sent" {
			t.Fatalf("%s: description %q (%v), want it kept as sent", when, description, err)
		}

		if locked, err := a.Store.Workspace.AnyRowLocked(ctx, orders.ID, []string{order}); err != nil || !locked {
			t.Fatalf("%s: the order's locks are gone (%v)", when, err)
		}
	}

	editRefused("before the moves")

	if _, appErr := a.MoveDocument(ctx, workspace.ID, orders.ID, order, model.DocumentSubmitted, viewer); appErr == nil || appErr.ID != "workspace.forbidden" {
		t.Fatalf("a role that may not edit the order submitted it: %v", appErr)
	}

	for _, to := range []string{model.DocumentSubmitted, model.DocumentCancelled} {
		state, appErr := a.MoveDocument(ctx, workspace.ID, orders.ID, order, to, clerk)
		if appErr != nil || state.State != to {
			t.Fatalf("the clerk cannot move the locked order to %s: %v", to, appErr)
		}

		editRefused("after " + to)
	}

	if _, appErr := a.MoveDocument(ctx, workspace.ID, orders.ID, order, model.DocumentCancelled, viewer); appErr == nil || appErr.ID != "workspace.forbidden" {
		t.Fatalf("a role that may not edit the order moved it: %v", appErr)
	}
}
