// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type rowHistoryStore struct {
	*fakeReadAccessStore
}

func (f rowHistoryStore) GetTaskActivities(string) ([]model.Activity, error) {
	return []model.Activity{{
		ID:             "h1",
		Type:           model.ActivityTaskChanged,
		ParametersJSON: `{"fields":[{"field":"cost","old":1,"new":2},{"field":"net","old":3,"new":4}],"lines_added":["Item A"]}`,
	}}, nil
}

func (f rowHistoryStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{}, nil
}

func (f rowHistoryStore) GetTableRules(context.Context, []string) ([]model.WorkspaceTableRules, error) {
	return []model.WorkspaceTableRules{{TableID: "t-lines", LinesOfTableID: "t-a", LinesLinkField: "doc"}}, nil
}

func (f rowHistoryStore) IsTableSingleSelect(string) (bool, error) { return false, nil }

func (f rowHistoryStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	return matchingIDs(ids, ids...), nil
}

type rowHistoryAccess struct {
	openAccess
	hidden map[string]map[string]string
	own    map[string]bool
}

func (r rowHistoryAccess) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return r }

func (r rowHistoryAccess) RestrictedFields(tableID string) map[string]string {
	return r.hidden[tableID]
}

func (r rowHistoryAccess) RowScopes(tableID string) []model.RowScope {
	if r.own[tableID] {
		return []model.RowScope{{OwnerColumn: "assignee"}}
	}

	return nil
}

func TestARowsHistoryShowsOnlyWhatTheViewerMaySee(t *testing.T) {
	member := model.User{ID: "u1", Role: model.SystemUserRoleId}

	for _, tc := range []struct {
		name       string
		access     rowHistoryAccess
		wantFields []string
		wantLines  []string
	}{
		{"nothing hidden", rowHistoryAccess{}, []string{"cost", "net"}, []string{"Item A"}},
		{"a hidden field", rowHistoryAccess{hidden: map[string]map[string]string{"t-a": {"cost": model.FieldAccessHidden}}}, []string{"net"}, []string{"Item A"}},
		{"lines of others' rows", rowHistoryAccess{own: map[string]bool{"t-lines": true}}, []string{"cost", "net"}, nil},
		{"lines with their names hidden", rowHistoryAccess{hidden: map[string]map[string]string{"t-lines": {"name": model.FieldAccessHidden}}}, []string{"cost", "net"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := &fakeReadAccessStore{
				fakeAccessWorkspaceStore: fakeAccessWorkspaceStore{memberRoleName: "member"},
				tableOwner:               map[string]string{"t-a": "ws-a", "t-lines": "ws-a"},
				tableRows:                map[string]bool{"doc-1": true},
			}
			a := readAccessApp(ws)
			a.Store.Workspace = rowHistoryStore{ws}
			a.WorkspaceRoles = tc.access

			comments, appErr := a.GetTaskComments(context.Background(), "ws-a", "t-a", "doc-1", member)
			if appErr != nil {
				t.Fatalf("GetTaskComments: %v", appErr)
			}

			var changes *model.RowChanges
			for _, c := range comments {
				if c.Changes != nil {
					changes = c.Changes
				}
			}

			if changes == nil {
				t.Fatalf("comments %+v, want the row's change", comments)
			}

			var fields []string
			for _, f := range changes.Fields {
				fields = append(fields, f.Field)
			}

			if !slices.Equal(fields, tc.wantFields) || !slices.Equal(changes.LinesAdded, tc.wantLines) {
				t.Errorf("fields %v and lines %v, want %v and %v", fields, changes.LinesAdded, tc.wantFields, tc.wantLines)
			}
		})
	}
}

func TestARowsHistoryLeavesOutAChangeOfHiddenFieldsOnly(t *testing.T) {
	member := model.User{ID: "u1", Role: model.SystemUserRoleId}
	ws := &fakeReadAccessStore{
		fakeAccessWorkspaceStore: fakeAccessWorkspaceStore{memberRoleName: "member"},
		tableOwner:               map[string]string{"t-a": "ws-a", "t-lines": "ws-a"},
		tableRows:                map[string]bool{"doc-1": true},
	}
	a := readAccessApp(ws)
	a.Store.Workspace = rowHistoryStore{ws}
	a.WorkspaceRoles = rowHistoryAccess{
		hidden: map[string]map[string]string{"t-a": {"cost": model.FieldAccessHidden, "net": model.FieldAccessHidden}},
		own:    map[string]bool{"t-lines": true},
	}

	comments, appErr := a.GetTaskComments(context.Background(), "ws-a", "t-a", "doc-1", member)
	if appErr != nil {
		t.Fatalf("GetTaskComments: %v", appErr)
	}

	for _, c := range comments {
		if c.Changes != nil {
			t.Errorf("history shows %+v, a change of fields the member may not see", c.Changes)
		}
	}
}
