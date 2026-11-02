// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/csv"
	"strings"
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

func (a createdOnlyAccess) AssignedOnly(tableID string) bool { return a.tables[tableID] }

func (a createdOnlyAccess) OwnerColumn(tableID string) string {
	if a.tables[tableID] {
		return "created_by"
	}
	return ""
}

// fakeCreatedOnlyStore has tasks whose creator and assignee differ, so a
// check that reads the wrong column gets the wrong answer.
type fakeCreatedOnlyStore struct {
	*fakeAssignedOnlyStore
}

func (f fakeCreatedOnlyStore) GetTaskOwners(_ context.Context, _, column string, ids []string) (map[string]string, error) {
	rows := map[string]map[string]string{
		"made-by-anna": {"created_by": "anna", "assignee": "bob"},
		"made-by-bob":  {"created_by": "bob", "assignee": "anna"},
	}
	owners := map[string]string{}
	for _, id := range ids {
		if row, ok := rows[id]; ok {
			owners[id] = row[column]
		}
	}
	return owners, nil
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

	if got := a.assignedOnlyFilter(anna, "ws-a", "t-mine"); got.SQL != "`created_by` = ?" {
		t.Errorf("filter = %q, want her own created tasks", got.SQL)
	}
	if got := a.assignedOnlyFilter(anna, "ws-a", "t-open"); got.SQL != "" {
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

func TestFilterByOwnerReadsTheGivenColumn(t *testing.T) {
	items := []map[string]interface{}{
		{"id": "1", "created_by": "anna", "assignee": "bob"},
		{"id": "2", "created_by": "bob", "assignee": "anna"},
	}

	got := filterByOwner(items, "created_by", "anna")
	if len(got) != 1 || got[0]["id"] != "1" {
		t.Errorf("got %v, want only the task anna created", got)
	}
}

type createdOnlySubmissionsAccess struct {
	stubAppAccess
}

func (createdOnlySubmissionsAccess) OwnerColumn(tableID string) string {
	if tableID == "t-items" {
		return "created_by"
	}
	return ""
}

func TestSubmissions_ShowOnlyRowsTheViewerCreatedWhereGridDoes(t *testing.T) {
	a, ws := exportHiddenItemsApp()
	a.WorkspaceRoles = fixedRoles{createdOnlySubmissionsAccess{stubAppAccess{viewSubs: true}}}
	ws.rows["item-1"]["created_by"] = "someone-else"
	ws.rows["item-1"]["assignee"] = "u1"
	ws.rows["item-2"]["created_by"] = "u1"

	data, appErr := a.ExportAppSessionsCSV(context.Background(), "app1", "ws1", model.User{ID: "u1"})
	if appErr != nil {
		t.Fatalf("unexpected error: %+v", appErr)
	}
	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse CSV output: %v", err)
	}
	if len(records) != 2 || records[1][len(records[1])-1] != "5.5" {
		t.Fatalf("got %v, want header + only item-2 (created by the viewer)", records)
	}
}
