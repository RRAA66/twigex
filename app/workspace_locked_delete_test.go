// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/twigex/twigex/model"
)

type lockedDeleteStore struct {
	*fakeTaskWriteStore
	subtasks []string
	locked   map[string]bool
	checks   int
	deleted  []string
	lines    []model.RowsDelete
	also     []model.RowsDelete
	seen     map[string]bool
	linesOf  map[string][]model.RowsDelete
	subsOf   map[string][]string
}

func (f *lockedDeleteStore) GetSubtasksOf(_ context.Context, tableName string, _ []string) ([]string, error) {
	return f.subsOf[tableName], nil
}

func (f *lockedDeleteStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	matching := map[string]bool{}
	for _, id := range ids {
		if f.seen[id] {
			matching[id] = true
		}
	}

	return matching, nil
}

func (f *lockedDeleteStore) GetLinesOf(_ context.Context, parentTableID string, _ []string) ([]model.RowsDelete, error) {
	if f.linesOf != nil {
		return f.linesOf[parentTableID], nil
	}

	return f.lines, nil
}

func (f *lockedDeleteStore) GetTableMeta(string) (string, bool, error) {
	return "pre_tasks", false, nil
}

func (f *lockedDeleteStore) GetSubtaskIDs(context.Context, string, string, []string, model.SQLFilter) ([]string, error) {
	return f.subtasks, nil
}

func (f *lockedDeleteStore) GetJunctionTablesForLinkedTable(string) ([]string, error) {
	return nil, nil
}

func (f *lockedDeleteStore) GetJunctionTablesForMainTable(string) ([]string, error) { return nil, nil }

func (f *lockedDeleteStore) AnyRowLocked(_ context.Context, _ string, ids []string) (bool, error) {
	f.checks++

	return slices.ContainsFunc(ids, func(id string) bool { return f.locked[id] }), nil
}

func (f *lockedDeleteStore) DeleteTaskTx(_ context.Context, _, _, _ string, _ bool, ids []string, _ []model.DeleteCascade, also ...model.RowsDelete) (bool, error) {
	f.deleted = ids
	f.also = also

	return true, nil
}

func (f *lockedDeleteStore) GetTaskNameByID(string, string, string) (*string, error) {
	return nil, errors.New("not needed")
}

func lockedDeleteApp(permissions ...string) (*App, *lockedDeleteStore) {
	a, ws := taskWriteApp()
	if permissions != nil {
		ws.fakeAccessWorkspaceStore = fakeAccessWorkspaceStore{
			memberRoleName: "member",
			roles:          []model.ProjectWorkspaceRole{{Name: "member", Permissions: permissions}},
		}
	}

	store := &lockedDeleteStore{fakeTaskWriteStore: ws, locked: map[string]bool{}}
	a.Store.Workspace = store

	return a, store
}

func TestDeletingALockedRow(t *testing.T) {
	member := model.User{ID: "member", Role: model.SystemUserRoleId}

	for _, tc := range []struct {
		name        string
		permissions []string
		user        model.User
		subtasks    []string
		locked      []string
		wantErr     string
	}{
		{"a free row", []string{model.PermissionDeleteTask}, member, nil, nil, ""},
		{"a locked row", []string{model.PermissionDeleteTask}, member, nil, []string{"task-1"}, "workspace.row_locked"},
		{"a free row with a locked subtask", []string{model.PermissionDeleteTask}, member, []string{"sub-1", "sub-2"}, []string{"sub-2"}, "workspace.row_locked"},
		{"a locked row, by a role that may edit anyway", []string{model.PermissionDeleteTask, model.PermissionEditLockedFields}, member, nil, []string{"task-1"}, ""},
		{"a locked row, by the workspace admin", nil, workspaceAdmin, []string{"sub-1"}, []string{"task-1", "sub-1"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, ws := lockedDeleteApp(tc.permissions...)
			ws.subtasks = tc.subtasks
			for _, id := range tc.locked {
				ws.locked[id] = true
			}

			_, appErr := a.DeleteWorkspaceTask(context.Background(), "ws", "t-a", "task-1", tc.user)

			if tc.wantErr != "" {
				if appErr == nil || appErr.ID != tc.wantErr {
					t.Fatalf("error = %v, want %s", appErr, tc.wantErr)
				}

				if ws.deleted != nil {
					t.Errorf("deleted %v, want nothing", ws.deleted)
				}

				return
			}

			if appErr != nil {
				t.Fatalf("error = %v, want the row deleted", appErr)
			}

			want := append([]string{"task-1"}, tc.subtasks...)
			if !slices.Equal(ws.deleted, want) {
				t.Errorf("deleted %v, want %v", ws.deleted, want)
			}
		})
	}
}

func TestDeletingARowWithManySubtasksChecksTheirLocksOnce(t *testing.T) {
	a, ws := lockedDeleteApp(model.PermissionDeleteTask)
	for i := range 1500 {
		ws.subtasks = append(ws.subtasks, fmt.Sprintf("sub-%d", i))
	}

	if _, appErr := a.DeleteWorkspaceTask(context.Background(), "ws", "t-a", "task-1", model.User{ID: "member", Role: model.SystemUserRoleId}); appErr != nil {
		t.Fatalf("DeleteWorkspaceTask: %v", appErr)
	}

	if ws.checks != 1 || len(ws.deleted) != 1501 {
		t.Errorf("%d lock checks and %d rows deleted, want 1 and 1501", ws.checks, len(ws.deleted))
	}
}
