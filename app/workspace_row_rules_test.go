// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type rowRuleAccess struct {
	openAccess
	owner      string
	conditions []model.RowCondition
}

func (r rowRuleAccess) RowScopes(string) []model.RowScope {
	if r.owner == "" && len(r.conditions) == 0 {
		return nil
	}
	return []model.RowScope{{OwnerColumn: r.owner, Conditions: r.conditions}}
}

func (r rowRuleAccess) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return r }

type scopesAccess struct {
	openAccess
	scopes []model.RowScope
}

func (s scopesAccess) RowScopes(string) []model.RowScope { return s.scopes }

// fakeRowRuleStore cannot run SQL: a table's column types are unknown, so a
// rule never resolves, and RowsMatching answers from a fixed set of rows.
type fakeRowRuleStore struct {
	*fakeAssignedOnlyStore
	visible map[string]bool
	asked   [][]string
}

func (f *fakeRowRuleStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("no columns in the fake")
}

func (f *fakeRowRuleStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	f.asked = append(f.asked, ids)
	out := map[string]bool{}
	for _, id := range ids {
		if f.visible[id] {
			out[id] = true
		}
	}
	return out, nil
}

func rowRuleApp(access rowRuleAccess, visible map[string]bool) (*App, *fakeRowRuleStore) {
	a, ws := assignedOnlyApp(nil)
	store := &fakeRowRuleStore{fakeAssignedOnlyStore: ws, visible: visible}
	a.Store.Workspace = store
	a.WorkspaceRoles = access
	return a, store
}

var clientAcme = []model.RowCondition{{Field: "client", RecordIDs: []string{"acme"}}}

func TestRowScope_UnresolvableRuleMatchesNothing(t *testing.T) {
	a, _ := rowRuleApp(rowRuleAccess{conditions: clientAcme}, nil)

	if got := a.rowScopeFilter(rowRuleAccess{conditions: clientAcme}, "anna", "t-mine"); got.SQL != "1 = 0" {
		t.Errorf("filter = %q, want 1 = 0 when the rule cannot be resolved", got.SQL)
	}
}

func TestRowScope_CombinesOwnerAndRule(t *testing.T) {
	access := rowRuleAccess{owner: "assignee", conditions: clientAcme}
	a, _ := rowRuleApp(access, nil)

	got := a.rowScopeFilter(access, "anna", "t-mine")
	if got.SQL != "`assignee` = ? AND 1 = 0" && got.SQL != "(`assignee` = ?) AND (1 = 0)" {
		t.Errorf("filter = %q, want her own rows that also meet the rule", got.SQL)
	}
	if got := a.rowScopeFilter(rowRuleAccess{}, "anna", "t-mine"); got.SQL != "" {
		t.Errorf("no owner rule and no row rule: filter = %q, want none", got.SQL)
	}
}

func TestRowScope_EachRoleAddsRows(t *testing.T) {
	a, _ := assignedOnlyApp(nil)
	mine := scopesAccess{scopes: []model.RowScope{{OwnerColumn: "assignee"}, {OwnerColumn: "created_by"}}}

	got := a.rowScopeFilter(mine, "anna", "t-mine")
	if got.SQL != "((`assignee` = ?) OR (`created_by` = ?))" || len(got.Args) != 2 {
		t.Errorf("filter = %q %v, want rows assigned to her or created by her", got.SQL, got.Args)
	}

	open := scopesAccess{scopes: []model.RowScope{{OwnerColumn: "assignee"}, {}}}
	if got := a.rowScopeFilter(open, "anna", "t-mine"); got.SQL != "" {
		t.Errorf("a role that shows every row: filter = %q, want none", got.SQL)
	}
}

func TestRowScope_OpeningATaskChecksTheRow(t *testing.T) {
	anna := model.User{ID: "anna", Role: model.SystemUserRoleId}
	a, _ := rowRuleApp(rowRuleAccess{conditions: clientAcme}, map[string]bool{"acme-order": true})

	if appErr := a.requireTaskAccess(anna, "ws-a", "t-mine", "acme-order"); appErr != nil {
		t.Errorf("a row meeting the rule: %v, want allowed", appErr)
	}
	if appErr := a.requireTaskAccess(anna, "ws-a", "t-mine", "nordic-order"); appErr == nil || appErr.Status != 403 {
		t.Errorf("a row outside the rule: %v, want 403", appErr)
	}
}

func TestKeepVisibleRows(t *testing.T) {
	a, store := rowRuleApp(rowRuleAccess{}, map[string]bool{"2": true})
	items := []map[string]interface{}{{"id": "1"}, {"id": "2"}, {"id": "3"}}

	got := a.keepVisibleRows(context.Background(), items, "tbl", model.SQLFilter{SQL: "1 = 1"})
	if len(got) != 1 || got[0]["id"] != "2" {
		t.Errorf("got %v, want only row 2", got)
	}

	store.asked = nil
	if got := a.keepVisibleRows(context.Background(), []map[string]interface{}{{"id": "1"}}, "tbl", model.SQLFilter{}); len(got) != 1 || len(store.asked) != 0 {
		t.Errorf("no scope: got %v after %d lookups, want the row kept without a lookup", got, len(store.asked))
	}
}

type recordLimitAccess struct {
	openAccess
	limits map[string][]string
}

func (r recordLimitAccess) RecordLimits() map[string][]string { return r.limits }
func (r recordLimitAccess) RowScopes(string) []model.RowScope {
	return []model.RowScope{{RecordLimits: r.limits}}
}
func (r recordLimitAccess) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return r }

func TestRowScope_RecordLimitKeepsTheTablesOwnRecords(t *testing.T) {
	access := recordLimitAccess{limits: map[string][]string{"t-mine": {"acme", "nordic"}}}
	a, _ := assignedOnlyApp(nil)

	got := a.rowScopeFilter(access, "anna", "t-mine")
	if got.SQL != "main.id IN (?,?)" || len(got.Args) != 2 {
		t.Errorf("filter = %q %v, want the table limited to its two allowed records", got.SQL, got.Args)
	}
	if got := a.rowScopeFilter(access, "anna", "t-open"); got.SQL != "" {
		t.Errorf("a table without links to a limited one: filter = %q, want none", got.SQL)
	}
}

func TestRowScope_RecordLimitMatchesNothingWhenTheLinksCannotBeRead(t *testing.T) {
	access := recordLimitAccess{limits: map[string][]string{"t-clients": {"acme"}}}
	a, _ := rowRuleApp(rowRuleAccess{}, nil)

	if got := a.rowScopeFilter(access, "anna", "t-mine"); got.SQL != "1 = 0" {
		t.Errorf("filter = %q, want 1 = 0 when the table's link fields cannot be read", got.SQL)
	}
}

func TestRowScope_UnreadRolesMatchNothing(t *testing.T) {
	a, _ := assignedOnlyApp(nil)
	access := a.resolveAccess(interfaces.AccessInput{Unread: true})

	if got := a.rowScopeFilter(access, "anna", "t-mine"); got.SQL != "1 = 0" {
		t.Errorf("filter = %q, want 1 = 0 when the roles could not be read", got.SQL)
	}
	if len(access.VisibleTables([]model.WorkspaceTable{{ID: "t-mine"}})) != 0 || access.CanPerformRowAction("t-mine", "update_task", "update_task") {
		t.Error("roles that could not be read grant access, want none")
	}
}

func TestSubmitPublicApp_LinkOutsideTheRecordRuleIsRefused(t *testing.T) {
	app := &model.WorkspaceApp{
		ID: "app1", WorkspaceID: "ws1",
		Sections: []model.WorkspaceAppSection{{
			ID: "sec-form", AppID: "app1", TableID: "t-order", SectionType: "form", AllowCreate: true,
			Fields: []model.WorkspaceAppSectionField{{HeaderName: "client", Visible: true, LinkedID: "l1", ParentTableID: "t-clients"}},
		}},
	}
	submit := func(client string) (*fakeAppSubmitStore, *model.AppError) {
		fake := &fakeAppSubmitStore{app: app, appMembers: map[string]int{}}
		a := newSubmitAppTestApp(fake, &fakeAuthCounter{})
		a.WorkspaceRoles = recordLimitAccess{limits: map[string][]string{"t-clients": {"acme"}}}
		req := model.AppSubmitRequest{Sections: []model.AppSectionSubmit{
			{SectionID: "sec-form", TableID: "t-order", WorkspaceID: "ws1", Fields: map[string]interface{}{"name": "Order", "client": client}},
		}}
		_, appErr := a.SubmitPublicApp(context.Background(), "tok", req, testAppUser, "1.2.3.4")
		return fake, appErr
	}

	fake, appErr := submit("nordic")
	if appErr == nil || appErr.ID != "workspace.record_not_allowed" || len(fake.rows) != 0 {
		t.Errorf("a client outside the rule: %v with %d rows, want record_not_allowed and nothing written", appErr, len(fake.rows))
	}
	if _, appErr := submit("acme"); appErr != nil {
		t.Errorf("an allowed client: %v, want accepted", appErr)
	}
}
