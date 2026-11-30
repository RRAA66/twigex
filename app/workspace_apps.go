// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

func (a *App) CreateWorkspaceApp(ctx context.Context, workspaceID string, req model.WorkspaceApp, user model.User) (*model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionCreateApp) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	if appErr := a.checkAppSectionTables(ctx, user, req.Sections); appErr != nil {
		return nil, appErr
	}

	token, err := generateAppToken()
	if err != nil {
		tlog.Errorw("Failed to generate app public token", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_create_failed", http.StatusInternalServerError)
	}

	req.ID = model.NewID()
	req.WorkspaceID = workspaceID
	req.PublicToken = token
	req.CreatedBy = user.ID
	req.Active = true
	if req.AccentColor == "" {
		req.AccentColor = "#4F46E5"
	}

	if err := a.Store.Workspace.CreateApp(ctx, &req); err != nil {
		tlog.Errorw("Failed to create workspace app", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_create_failed", http.StatusInternalServerError)
	}
	// Not best effort: without this row nobody can open the new app.
	owner := &model.WorkspaceAppMember{
		ID:           model.NewID(),
		AppID:        req.ID,
		UserID:       user.ID,
		MaxPermLevel: 127,
		CreatedAt:    time.Now().Unix(),
	}

	if err := a.Store.Workspace.AddAppMember(ctx, owner); err != nil {
		tlog.Errorw("Failed to add creator as app owner", "app_id", req.ID, "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.app_create_failed", http.StatusInternalServerError)
	}

	return &req, nil
}

// A foreign table id would otherwise write across workspaces.
func (a *App) checkAppSectionTables(ctx context.Context, user model.User, sections []model.WorkspaceAppSection) *model.AppError {
	for _, sec := range sections {
		if sec.TableID == "" {
			continue
		}

		ok, err := a.Store.Workspace.DataTableBelongsToWorkspace(ctx, sec.TableID, sec.WorkspaceID)
		if err != nil {
			tlog.Errorw("Failed to verify table ownership", "table_id", sec.TableID, "workspace_id", sec.WorkspaceID, "error", err)
			return model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
		}

		if !ok || !a.ProjectWorkspaceHasPermission(user, sec.WorkspaceID, model.PermissionViewGrid) {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}

		for _, f := range sec.Fields {
			if model.IsServerKeptColumn(f.HeaderName) {
				return model.NewAppError("request.invalid", http.StatusBadRequest)
			}
		}
	}

	return a.checkAppServerWrites(ctx, user, sections)
}

// A total is written into its target, and an auto-number into its field, on
// every submit, so each must be a field of its table the editor may change,
// never a column the server keeps.
func (a *App) checkAppServerWrites(ctx context.Context, user model.User, sections []model.WorkspaceAppSection) *model.AppError {
	byID := make(map[string]model.WorkspaceAppSection, len(sections))
	for _, sec := range sections {
		byID[sec.ID] = sec
	}

	fieldsOf := map[string]map[string]bool{}
	editable := func(sec model.WorkspaceAppSection, name string) (bool, *model.AppError) {
		fields, ok := fieldsOf[sec.TableID]
		if !ok {
			infos, err := a.Store.Workspace.GetTableFieldsForApp(ctx, sec.WorkspaceID, sec.TableID)
			if err != nil {
				tlog.Errorw("Failed to retrieve table fields for an app's totals", "table_id", sec.TableID, "error", err)
				return false, model.NewAppError("workspace.table_fields_failed", http.StatusInternalServerError)
			}

			fields = make(map[string]bool, len(infos))
			for _, f := range infos {
				fields[f.Name] = true
			}

			fieldsOf[sec.TableID] = fields
		}

		_, limited := a.restrictedFieldsFor(user, sec.WorkspaceID, sec.TableID)[name]

		return fields[name] && !limited && !model.IsServerKeptColumn(name), nil
	}

	for _, sec := range sections {
		if sec.AutoNumberField != "" {
			ok, appErr := editable(sec, sec.AutoNumberField)
			if appErr != nil {
				return appErr
			}

			if !ok {
				return model.NewAppError("request.invalid", http.StatusBadRequest)
			}
		}

		for _, rule := range sec.AggregationRules {
			source, found := byID[rule.SourceSectionID]
			if !found || rule.SourceSectionID == "" {
				return model.NewAppError("request.invalid", http.StatusBadRequest)
			}

			for _, end := range []struct {
				section model.WorkspaceAppSection
				field   string
			}{{sec, rule.TargetField}, {source, rule.SourceField}} {
				ok, appErr := editable(end.section, end.field)
				if appErr != nil {
					return appErr
				}

				if !ok {
					return model.NewAppError("request.invalid", http.StatusBadRequest)
				}
			}
		}
	}

	return nil
}

func (a *App) GetWorkspaceApp(ctx context.Context, appID, workspaceID string, user model.User) (*model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, err := a.Store.Workspace.GetApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace app", "app_id", appID, "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	if appErr := a.enforceAppAccess(ctx, app, &user); appErr != nil {
		return nil, appErr
	}

	app.Sections = a.filterAppSectionsByTableVisibility(user, app.Sections)
	return app, nil
}

func (a *App) GetWorkspaceApps(ctx context.Context, workspaceID string, user model.User) ([]model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	apps, err := a.Store.Workspace.GetAppsByWorkspace(ctx, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace apps", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	if !a.IsWorkspaceMemberOrGroupMember(workspaceID, user.ID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	// Membership and grid access of the apps' own workspace were checked
	// above.
	filter := a.newAppSectionFilter(user)
	filter.usable[workspaceID] = true

	visible := make([]model.WorkspaceApp, 0, len(apps))
	for _, app := range apps {
		app.Sections = filter.sections(app.Sections)
		visible = append(visible, app)
	}

	return visible, nil
}

// A section may sit in another workspace than its app's; it opens only to who
// may use that workspace's grid.
func (a *App) canUseAppWorkspace(user model.User, workspaceID string) bool {
	return a.IsWorkspaceMemberOrGroupMember(workspaceID, user.ID) &&
		a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid)
}

func (a *App) filterAppSectionsByTableVisibility(user model.User, sections []model.WorkspaceAppSection) []model.WorkspaceAppSection {
	return a.newAppSectionFilter(user).sections(sections)
}

// appSectionFilter keeps the sections whose table the user sees in Grid,
// reading each workspace's tables and access once however many apps it is
// asked about. A workspace-level role, admin included, is unrestricted here,
// as in Grid's own table list.
type appSectionFilter struct {
	a       *App
	user    model.User
	usable  map[string]bool
	visible map[string]map[string]bool
}

func (a *App) newAppSectionFilter(user model.User) *appSectionFilter {
	return &appSectionFilter{a: a, user: user, usable: map[string]bool{}, visible: map[string]map[string]bool{}}
}

func (f *appSectionFilter) sections(sections []model.WorkspaceAppSection) []model.WorkspaceAppSection {
	if len(sections) == 0 {
		return sections
	}

	visible := make([]model.WorkspaceAppSection, 0, len(sections))
	for _, s := range sections {
		if f.tables(s.WorkspaceID)[s.TableID] {
			visible = append(visible, s)
		}
	}

	return visible
}

func (f *appSectionFilter) tables(workspaceID string) map[string]bool {
	if tables, ok := f.visible[workspaceID]; ok {
		return tables
	}

	f.visible[workspaceID] = map[string]bool{}
	if !f.usable[workspaceID] && !f.a.canUseAppWorkspace(f.user, workspaceID) {
		return f.visible[workspaceID]
	}

	tables, err := f.a.Store.Workspace.GetAllTablesBasic(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve tables for app section visibility", "workspace_id", workspaceID, "error", err)
		return f.visible[workspaceID]
	}

	in := f.a.buildAccessInput(f.user, workspaceID)
	for _, t := range f.a.filterTablesByPerTableModeFromInput(in, tables) {
		f.visible[workspaceID][t.ID] = true
	}

	return f.visible[workspaceID]
}

func (a *App) UpdateWorkspaceApp(ctx context.Context, appID, workspaceID string, req model.WorkspaceApp, user model.User) (*model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	req.ID = appID
	req.WorkspaceID = workspaceID

	if appErr := a.checkAppSectionTables(ctx, user, req.Sections); appErr != nil {
		return nil, appErr
	}

	current, err := a.Store.Workspace.GetApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to read current app before update", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if current == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	incoming := make(map[string]struct{}, len(req.Sections))
	for _, s := range req.Sections {
		if s.ID != "" {
			incoming[s.ID] = struct{}{}
		}
	}

	for _, cs := range current.Sections {
		if !cs.HasSubmissions {
			continue
		}

		if _, kept := incoming[cs.ID]; !kept {
			return nil, model.NewAppError("workspace.app_section_locked", http.StatusBadRequest)
		}

		for _, rs := range req.Sections {
			if rs.ID == cs.ID && rs.TableID != cs.TableID {
				return nil, model.NewAppError("workspace.app_section_locked", http.StatusBadRequest)
			}
		}
	}

	if err := a.Store.Workspace.UpdateApp(ctx, &req); err != nil {
		tlog.Errorw("Failed to update workspace app", "app_id", appID, "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_update_failed", http.StatusInternalServerError)
	}

	updated, err := a.Store.Workspace.GetApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to read back updated app", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if updated == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	if updated.PublicToken != "" {
		a.publishProjectChange(ctx, projectChange{kind: "APP_CONFIG_CHANGED", workspaceID: workspaceID})
	}

	return updated, nil
}

func (a *App) DeleteWorkspaceApp(ctx context.Context, appID, workspaceID string, user model.User) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionDeleteApp) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if !validLinkID(appID) {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	deleted, err := a.Store.Workspace.DeleteApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to delete workspace app", "app_id", appID, "workspace_id", workspaceID, "error", err)
		return model.NewAppError("workspace.app_delete_failed", http.StatusInternalServerError)
	}

	if !deleted {
		return model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	return nil
}

// GetAllTablesForUser lists the tables of workspaceID an app may be built
// on, as the user's Grid shows them there: no other workspace's tables, and
// no field the user's roles hide.
func (a *App) GetAllTablesForUser(ctx context.Context, workspaceID string, user model.User) ([]model.WorkspaceTable, *model.AppError) {
	if !a.canUseAppWorkspace(user, workspaceID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	tables, err := a.Store.Workspace.GetAllTablesBasic(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve tables for workspace", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_tables_retrieval_failed", http.StatusInternalServerError)
	}

	filtered := a.filterTablesByPerTableModeFromInput(a.buildAccessInput(user, workspaceID), tables)
	if len(filtered) == 0 {
		return []model.WorkspaceTable{}, nil
	}

	workspaceName := ""
	if name, err := a.Store.Workspace.GetNameByID(workspaceID); err == nil && name != nil {
		workspaceName = *name
	}

	hidden := make([]map[string]bool, len(filtered))
	for i, t := range filtered {
		filtered[i].WorkspaceID = workspaceID
		filtered[i].WorkspaceName = workspaceName
		if !t.SingleSelect {
			hidden[i] = a.hiddenFieldsFor(user, workspaceID, t.ID)
		}
	}

	result := make([]model.WorkspaceTable, len(filtered))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)

	for i, rt := range filtered {
		wg.Add(1)
		go func(i int, rt model.WorkspaceTable) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			table := rt
			if rt.SingleSelect {
				items, _, err := a.Store.Workspace.GetAppLinkedTableRows(ctx, rt.Name, true, "", 1, 200, nil, model.SQLFilter{})
				if err != nil {
					table.DataBase = []map[string]any{}
				} else {
					table.DataBase = items
				}

				if colTypes, err := a.Store.Workspace.GetTableColumnTypes(rt.Name); err == nil {
					table.Headers = a.buildTableHeaders(rt.ID, colTypes, true, true)
				} else {
					table.Headers = []model.WorkspaceHeaders{}
				}
			} else {
				table.DataBase = []map[string]any{}
				if colTypes, err := a.Store.Workspace.GetTableColumnTypes(rt.Name); err == nil {
					table.Headers = a.buildTableHeaders(rt.ID, colTypes, true, true)
				} else {
					tlog.Warnw("Failed to get column types for table", "table_id", rt.ID, "error", err)
					table.Headers = []model.WorkspaceHeaders{}
				}
			}

			table.Headers = withoutHiddenHeaders(table.Headers, hidden[i])
			result[i] = table
		}(i, rt)
	}

	wg.Wait()
	return result, nil
}

func (a *App) enforceAppAccessAndLevel(ctx context.Context, app *model.WorkspaceApp, user *model.User) (int, *model.AppError) {
	return a.appMemberLevel(ctx, app, user)
}

// Who may use an app is set on workspace roles; an app_members row can only
// raise the section level.
func (a *App) appMemberLevel(ctx context.Context, app *model.WorkspaceApp, user *model.User) (int, *model.AppError) {
	if user == nil {
		return 0, model.NewAppError("workspace.forbidden", http.StatusUnauthorized)
	}

	if !a.IsWorkspaceMemberOrGroupMember(app.WorkspaceID, user.ID) {
		return 0, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	_, level, _ := a.Store.Workspace.IsAppMember(ctx, app.ID, user.ID)
	return level, nil
}

func (a *App) enforceAppAccess(ctx context.Context, app *model.WorkspaceApp, user *model.User) *model.AppError {
	_, appErr := a.enforceAppAccessAndLevel(ctx, app, user)
	return appErr
}

func onlyWorkspaceLevelRoles(roles []model.ProjectWorkspaceRole) bool {
	if len(roles) == 0 {
		return false
	}

	for _, r := range roles {
		if r.PerTableMode {
			return false
		}
	}

	return true
}

func generateAppToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return hex.EncodeToString(b), nil
}

func (a *App) GetTableFieldsForApp(ctx context.Context, workspaceID, tableID string, user model.User) ([]model.TableFieldInfo, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	dataTableID, err := a.Store.Workspace.GetDataTableID(ctx, workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to resolve the table an app reads fields from", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_fields_failed", http.StatusInternalServerError)
	}

	if dataTableID == "" || !a.canReadTable(ctx, user, workspaceID, dataTableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	fields, err := a.Store.Workspace.GetTableFieldsForApp(ctx, workspaceID, dataTableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve table fields for app", "workspace_id", workspaceID, "table_id", dataTableID, "error", err)
		return nil, model.NewAppError("workspace.table_fields_failed", http.StatusInternalServerError)
	}

	hidden := a.hiddenFieldsFor(user, workspaceID, dataTableID)

	return slices.DeleteFunc(fields, func(f model.TableFieldInfo) bool { return hidden[f.Name] }), nil
}
