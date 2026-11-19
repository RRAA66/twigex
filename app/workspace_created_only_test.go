// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

// createdOnlyRoles stands in for the enterprise roles: the listed tables show
// everyone it resolves only the tasks they created.
type createdOnlyRoles struct{ tables map[string]bool }

func (r createdOnlyRoles) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess {
	return createdOnlyAccess{tables: r.tables}
}

type createdOnlyAccess struct {
	openAccess
	tables map[string]bool
}

func (a createdOnlyAccess) RowScopes(tableID string) []model.RowScope {
	if a.tables[tableID] {
		return []model.RowScope{{OwnerColumn: "created_by"}}
	}
	return nil
}

// fakeCreatedOnlyStore cannot run the filter, so RowsMatching answers that
// anna sees the task she made; TestCreatedOnlyFiltersByCreator checks the
// filter names the creator.
type fakeCreatedOnlyStore struct {
	*fakeAssignedOnlyStore
}

func (f fakeCreatedOnlyStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	return matchingIDs(ids, "made-by-anna"), nil
}

func createdOnlyApp() *App {
	a, ws := assignedOnlyApp(nil)
	a.Store.Workspace = fakeCreatedOnlyStore{ws}
	a.WorkspaceRoles = createdOnlyRoles{tables: map[string]bool{"t-mine": true}}
	return a
}

func TestCreatedOnlyFiltersByCreator(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}
	a := createdOnlyApp()

	if got := a.rowScope(anna, "ws-a", "t-mine"); got.SQL != "`created_by` = ?" {
		t.Errorf("filter = %q, want her own created tasks", got.SQL)
	}
	if got := a.rowScope(anna, "ws-a", "t-open"); got.SQL != "" {
		t.Errorf("open table filtered by %q, want every task", got.SQL)
	}
}

func TestCreatedOnlyOpensOnlyTasksTheUserCreated(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}
	a := createdOnlyApp()

	if appErr := a.requireTaskAccess(anna, "ws-a", "t-mine", "made-by-anna"); appErr != nil {
		t.Errorf("a task she created but bob is assigned: %v, want allowed", appErr)
	}
	if appErr := a.requireTaskAccess(anna, "ws-a", "t-mine", "made-by-bob"); appErr == nil || appErr.Status != 403 {
		t.Errorf("a task bob created but she is assigned: %v, want 403", appErr)
	}
}
