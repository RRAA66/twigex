// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/twigex/twigex/config"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/store"
)

// noGridRole is a role without view_grid.
const noGridRole = "no-grid"

type fakeAppExportStore struct {
	store.WorkspaceStore
	app  *model.WorkspaceApp
	rows map[string]map[string]interface{} // taskID -> row
	// memberRole defaults to "admin", which holds PermissionUpdateApp.
	memberRole            string
	appMembers            map[string]int
	appMembersCanViewSubs map[string]bool
	perTableRole          bool
	notMember             bool
	// seen are the rows RowsMatching answers the viewer sees.
	seen []string
}

func (f *fakeAppExportStore) GetUserByUserID(string, string) (*model.WorkspaceMember, error) {
	if f.notMember {
		return nil, nil
	}
	role := f.memberRole
	if role == "" {
		role = "admin"
	}
	return &model.WorkspaceMember{Role: role}, nil
}

func (f *fakeAppExportStore) IsMember(string, string) (bool, error) {
	return !f.notMember, nil
}

func (f *fakeAppExportStore) UserHasAnyGroupAccess(string, string) (bool, error) {
	return false, nil
}

func (f *fakeAppExportStore) GetGroupRolesForUser(string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeAppExportStore) GetRolesByName(names []string, _ string) ([]model.ProjectWorkspaceRole, error) {
	var roles []model.ProjectWorkspaceRole
	for _, name := range names {
		if name == "admin" {
			roles = append(roles, model.ProjectWorkspaceRole{ID: "r-admin", Name: "admin", Permissions: []string{model.PermissionUpdateApp, model.PermissionViewGrid}})
			continue
		}
		if name == noGridRole {
			roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name})
			continue
		}
		roles = append(roles, model.ProjectWorkspaceRole{ID: "r-" + name, Name: name, PerTableMode: f.perTableRole, Permissions: []string{model.PermissionViewGrid}})
	}
	return roles, nil
}

func (*fakeAppExportStore) GetRowRulesForRoleIDs(context.Context, []string) ([]model.RowRule, error) {
	return nil, nil
}

func (*fakeAppExportStore) GetFieldPermissionsForRoleIDs(context.Context, []string) ([]model.FieldPermission, error) {
	return nil, nil
}

func (*fakeAppExportStore) GetStatusMovesForRoleIDs(context.Context, []string) ([]model.StatusMove, error) {
	return nil, nil
}

func (f *fakeAppExportStore) GetTablePermissionsForRoles([]string, string) ([]model.TablePermission, error) {
	return nil, nil
}

func (f *fakeAppExportStore) IsAppMember(_ context.Context, _ string, userID string) (bool, bool, int, error) {
	level, ok := f.appMembers[userID]
	return ok, f.appMembersCanViewSubs[userID], level, nil
}

func (f *fakeAppExportStore) RowsMatching(_ context.Context, _ string, ids []string, _ model.SQLFilter) (map[string]bool, error) {
	return matchingIDs(ids, f.seen...), nil
}

func (f *fakeAppExportStore) IsTableSingleSelect(string) (bool, error) {
	return false, nil
}

func (f *fakeAppExportStore) GetAllTablesBasic(string) ([]model.WorkspaceTable, error) {
	var tables []model.WorkspaceTable
	for _, sec := range f.app.Sections {
		tables = append(tables, model.WorkspaceTable{ID: sec.TableID})
	}
	return tables, nil
}

func (f *fakeAppExportStore) GetApp(context.Context, string, string) (*model.WorkspaceApp, error) {
	return f.app, nil
}

func (f *fakeAppExportStore) GetTableName(tableID string) (string, error) {
	return tableID, nil
}

func (f *fakeAppExportStore) GetAppSectionRow(_ context.Context, _, id string) (map[string]interface{}, error) {
	return f.rows[id], nil
}

func (f *fakeAppExportStore) GetTableColumnTypes(string) ([]*sql.ColumnType, error) {
	return nil, errors.New("not implemented in test fake")
}

func exportAppTestApp(ws *fakeAppExportStore) *App {
	return &App{
		Store: store.Store{Workspace: ws},
		ConfigStore: config.ConfigStore{
			Config: &model.ServerConfig{
				SqlSettings: model.SqlSettings{QueryTimeout: model.NewInt(25)},
			},
		},
	}
}
