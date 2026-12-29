// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
)

type fakeTaskLinkStore struct {
	fakeReadAccessStore
	singleLink  bool
	linked      []string
	calls       int
	field       string
	add, remove []string
	err         error
	bothWays    bool
	lockedBack  map[string][]string
}

func (f *fakeTaskLinkStore) GetBackLinkField(context.Context, string, string) (string, error) {
	return "back", nil
}

func (f *fakeTaskLinkStore) GetLockedFieldsForRows(context.Context, string, []string) (map[string][]string, error) {
	return f.lockedBack, nil
}

func (f *fakeTaskLinkStore) ClosedDocumentRows(context.Context, string, []string) (map[string]string, error) {
	return nil, nil
}

func (f *fakeTaskLinkStore) ChangeTaskLinks(_ context.Context, _, _, _, field string, add, remove []string, _ string) (*map[string]interface{}, error) {
	f.calls++
	f.field, f.add, f.remove = field, add, remove
	if f.err != nil {
		return nil, f.err
	}

	return &map[string]interface{}{}, nil
}

func (f *fakeTaskLinkStore) GetTableMeta(string) (string, bool, error) {
	return "", false, errors.New("not needed")
}

func (f *fakeTaskLinkStore) GetTableHeaderMeta(context.Context, string) (*model.TableHeaderMeta, error) {
	return &model.TableHeaderMeta{
		Links:            map[string]string{"related": "j-related"},
		LinkedTables:     map[string]model.LinkedTableMeta{"j-related": {ParentTableID: "t-b", BothDirections: f.bothWays}},
		SingleLinkFields: map[string]bool{"related": f.singleLink},
	}, nil
}

func (f *fakeTaskLinkStore) GetLinkedIDsBatch(_ context.Context, _ string, taskIDs []string) (map[string][]model.LinkedItem, error) {
	out := map[string][]model.LinkedItem{}
	for _, id := range f.linked {
		out[taskIDs[0]] = append(out[taskIDs[0]], model.LinkedItem{ID: id})
	}
	return out, nil
}

func TestChangeTaskLinksChecksTheRequestBeforeTheStore(t *testing.T) {
	admin := workspaceAdmin
	tooMany := make([]string, maxLinkChanges+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("t%d", i)
	}

	for _, tc := range []struct {
		name        string
		task, field string
		add, remove []string
	}{
		{"an id added and removed", "a1", "related", []string{"b1"}, []string{"b1"}},
		{"an id that is not an id", "a1", "related", []string{"b1'; DROP TABLE x"}, nil},
		{"an empty id", "a1", "related", nil, []string{""}},
		{"no field", "a1", "", []string{"b1"}, nil},
		{"an undefined task", "undefined task", "related", []string{"b1"}, nil},
		{"too many changes", "a1", "related", tooMany, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := &fakeTaskLinkStore{}
			ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
			a := readAccessApp(&ws.fakeReadAccessStore)
			a.Store.Workspace = ws

			_, appErr := a.ChangeTaskLinks(context.Background(), "ws", "t-a", tc.task, tc.field, tc.add, tc.remove, admin, false)
			if appErr == nil || appErr.Status != http.StatusBadRequest || ws.calls != 0 {
				t.Errorf("error = %v after %d store calls, want a bad request before the store", appErr, ws.calls)
			}
		})
	}

	ws := &fakeTaskLinkStore{}
	ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
	a := readAccessApp(&ws.fakeReadAccessStore)
	a.Store.Workspace = ws
	if _, appErr := a.ChangeTaskLinks(context.Background(), "ws", "t-a", "a1", "related", []string{"b1", "b-2"}, []string{"b3"}, admin, false); appErr != nil {
		t.Fatal(appErr)
	}
	if ws.field != "related" || !slices.Equal(ws.add, []string{"b1", "b-2"}) || !slices.Equal(ws.remove, []string{"b3"}) {
		t.Errorf("store got field %q add %v remove %v", ws.field, ws.add, ws.remove)
	}
}

func TestChangeTaskLinksAnswersForWhatTheStoreRefused(t *testing.T) {
	admin := workspaceAdmin
	for _, tc := range []struct {
		err  error
		want int
	}{
		{sql.ErrNoRows, http.StatusNotFound},
		{model.ErrLinkTargetMissing, http.StatusBadRequest},
		{errors.New("connection lost"), http.StatusInternalServerError},
	} {
		ws := &fakeTaskLinkStore{err: tc.err}
		ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
		a := readAccessApp(&ws.fakeReadAccessStore)
		a.Store.Workspace = ws

		_, appErr := a.ChangeTaskLinks(context.Background(), "ws", "t-a", "a1", "related", []string{"b1"}, nil, admin, false)
		if appErr == nil || appErr.Status != tc.want {
			t.Errorf("store error %v gave %v, want status %d", tc.err, appErr, tc.want)
		}
	}
}

func TestChangeTaskLinksKeepsASingleLinkFieldToOneRecord(t *testing.T) {
	for _, tc := range []struct {
		name        string
		add, remove []string
		ok          bool
	}{
		{"a second record", []string{"b1"}, nil, false},
		{"two records at once", []string{"b1", "b2"}, []string{"b0"}, false},
		{"replacing the record", []string{"b1"}, []string{"b0"}, true},
		{"removing the record", nil, []string{"b0"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := &fakeTaskLinkStore{singleLink: true, linked: []string{"b0"}}
			ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
			a := readAccessApp(&ws.fakeReadAccessStore)
			a.Store.Workspace = ws

			_, appErr := a.ChangeTaskLinks(context.Background(), "ws", "t-a", "a1", "related", tc.add, tc.remove, workspaceAdmin, false)
			if tc.ok && appErr != nil {
				t.Fatalf("got %v, want the change made", appErr)
			}
			if !tc.ok && (appErr == nil || appErr.Status != http.StatusBadRequest || ws.calls != 0) {
				t.Fatalf("got %v after %d store calls, want a bad request and no write", appErr, ws.calls)
			}
		})
	}
}

type fakeSingleLinkStore struct {
	fakeReadAccessStore
	updated bool
}

func (f *fakeSingleLinkStore) GetLinkedTableID(string, string) (string, error) {
	return "t-b", nil
}

func (f *fakeSingleLinkStore) UpdateRelationshipSingleLink(context.Context, string, string, string, bool) error {
	f.updated = true
	return nil
}

func TestSetFieldSingleLinkRefusesATableOfAnotherWorkspace(t *testing.T) {
	ws := &fakeSingleLinkStore{fakeReadAccessStore: fakeReadAccessStore{tableOwner: map[string]string{"t-other": "ws-other"}}}
	ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
	a := readAccessApp(&ws.fakeReadAccessStore)
	a.Store.Workspace = ws

	_, appErr := a.SetFieldSingleLink(context.Background(), "ws", "t-other", "related", false, false, workspaceAdmin)
	if appErr == nil || appErr.Status != http.StatusForbidden || ws.updated {
		t.Fatalf("got %v, updated %v; want 403 and no change", appErr, ws.updated)
	}
}

// backLinkAccess may update every table but noUpdate, and sees the back-link
// field as restricted.
type backLinkAccess struct {
	openAccess
	noUpdate   string
	restricted map[string]string
}

func (b backLinkAccess) Resolve(interfaces.AccessInput) interfaces.WorkspaceAccess { return b }

func (b backLinkAccess) CanPerformRowAction(tableID, _, _ string) bool { return tableID != b.noUpdate }

func (b backLinkAccess) RestrictedFields(tableID string) map[string]string {
	if tableID == "t-b" {
		return b.restricted
	}

	return nil
}

func TestALinkBothWaysNeedsTheRightToEditTheOtherRowsBackLink(t *testing.T) {
	for _, tc := range []struct {
		name   string
		access backLinkAccess
		locked map[string][]string
		ok     bool
	}{
		{"every right", backLinkAccess{}, nil, true},
		{"a locked back-link", backLinkAccess{}, map[string][]string{"b1": {"back"}}, false},
		{"a read-only back-link", backLinkAccess{restricted: map[string]string{"back": "read_only"}}, nil, false},
		{"no update on the other table", backLinkAccess{noUpdate: "t-b"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := &fakeTaskLinkStore{bothWays: true, lockedBack: tc.locked}
			ws.fakeAccessWorkspaceStore = workspaceAdminAccess()
			ws.tableOwner = map[string]string{"t-a": "ws", "t-b": "ws"}
			a := readAccessApp(&ws.fakeReadAccessStore)
			a.Store.Workspace = ws
			a.WorkspaceRoles = tc.access

			_, appErr := a.ChangeTaskLinks(context.Background(), "ws", "t-a", "a1", "related", []string{"b1"}, []string{"b2"}, workspaceAdmin, false)
			if tc.ok && appErr != nil {
				t.Fatalf("got %v, want the change made", appErr)
			}

			if !tc.ok && (appErr == nil || appErr.Status != http.StatusForbidden || ws.calls != 0) {
				t.Fatalf("got %v after %d store calls, want 403 and no write", appErr, ws.calls)
			}
		})
	}
}
