// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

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

	applyTableRules(app)

	if a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		app.Sections = a.filterAppSectionsByTableVisibility(user, app.Sections)
		return app, nil
	}

	// Without the right to change the app, it is only what filling it in
	// needs, as its link gives it.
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

// The table need not be visible: create_task on a hidden table is how a
// role adds rows only through apps, never in Grid.
func (a *App) canCreateInAppSection(ctx context.Context, user model.User, workspaceID, tableID string) bool {
	return a.CheckTableInWorkspace(ctx, workspaceID, tableID) == nil &&
		a.canUseAppWorkspace(user, workspaceID) &&
		a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateTask, model.PermissionCreateTask)
}

// A section may sit in another workspace than its app's; it opens only to who
// may use that workspace's grid.
func (a *App) canUseAppWorkspace(user model.User, workspaceID string) bool {
	return a.IsWorkspaceMemberOrGroupMember(workspaceID, user.ID) &&
		a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid)
}

// A section that adds rows needs create_task on its table, even a hidden
// one; any other needs the table visible. The app is incomplete when a kept
// section depends on a dropped one.
func (a *App) sectionsForUser(ctx context.Context, user *model.User, app *model.WorkspaceApp, sections []model.WorkspaceAppSection) ([]model.WorkspaceAppSection, bool) {
	if user == nil {
		return sections, false
	}

	withWorkspace := sectionsWithWorkspace(app, sections)

	visible := make(map[string]bool)
	for _, s := range a.filterAppSectionsByTableVisibility(*user, withWorkspace) {
		visible[s.ID] = true
	}

	kept := make([]model.WorkspaceAppSection, 0, len(withWorkspace))
	dropped := make(map[string]bool)
	// Read from the sections as built: a kept section still needs what its
	// link to a hidden table points at, though the link is not shown.
	needs := make(map[string][]string, len(withWorkspace))
	for _, s := range withWorkspace {
		usable := visible[s.ID]
		addsRows := s.SectionType != "list" && s.AllowCreate
		if addsRows {
			usable = a.canCreateInAppSection(ctx, *user, s.WorkspaceID, s.TableID)
		}

		if usable {
			needs[s.ID] = sectionDependencies(s, withWorkspace)
			kept = append(kept, s)
		} else {
			dropped[s.ID] = true
		}
	}

	for _, s := range kept {
		for _, dep := range needs[s.ID] {
			if dropped[dep] {
				return kept, true
			}
		}
	}

	return kept, false
}

func addsRowsWithStatus(s model.WorkspaceAppSection) bool {
	if s.SectionType == "list" || !s.AllowCreate {
		return false
	}

	return slices.ContainsFunc(s.Fields, func(f model.WorkspaceAppSectionField) bool {
		return f.HeaderName == "status" && f.Visible
	})
}

// A hidden field is dropped; a read-only one is kept and marked, so it is
// shown but not taken from the user.
func usableSectionFields(fields []model.WorkspaceAppSectionField, restricted map[string]string) []model.WorkspaceAppSectionField {
	if len(restricted) == 0 {
		return fields
	}

	kept := make([]model.WorkspaceAppSectionField, 0, len(fields))
	for _, f := range fields {
		access, limited := restricted[f.HeaderName]
		if limited && access == model.FieldAccessHidden {
			continue
		}

		f.ReadOnly = f.ReadOnly || limited
		kept = append(kept, f)
	}

	return kept
}

func sectionDependencies(s model.WorkspaceAppSection, all []model.WorkspaceAppSection) []string {
	var deps []string
	for _, rule := range s.AggregationRules {
		deps = append(deps, rule.SourceSectionID)
	}

	if s.NameFillSectionID != "" {
		deps = append(deps, s.NameFillSectionID)
	}

	if s.SectionType != "repeating" {
		return deps
	}

	for _, f := range s.Fields {
		if f.ParentTableID == "" {
			continue
		}

		for _, other := range all {
			if other.SectionType == "form" && other.TableID == f.ParentTableID {
				deps = append(deps, other.ID)
			}
		}
	}

	return deps
}

func sectionsWithWorkspace(app *model.WorkspaceApp, sections []model.WorkspaceAppSection) []model.WorkspaceAppSection {
	withWorkspace := make([]model.WorkspaceAppSection, len(sections))
	for i, s := range sections {
		if s.WorkspaceID == "" {
			s.WorkspaceID = app.WorkspaceID
		}

		withWorkspace[i] = s
	}

	return withWorkspace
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

	applyTableRules(updated)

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

	a.removePendingAppFiles(ctx, appID)

	return nil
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

func (a *App) resolveUserFields(ctx context.Context, items []map[string]interface{}, headers []model.WorkspaceHeaders) {
	var userFields []string
	for _, h := range headers {
		if h.HeaderUsage == "assignee" || h.HeaderUsage == "default_assignee" || h.HeaderUsage == "user" {
			userFields = append(userFields, h.Name)
		}
	}

	if len(userFields) == 0 || len(items) == 0 {
		return
	}

	idSet := make(map[string]struct{})
	for _, item := range items {
		for _, f := range userFields {
			if v, ok := item[f]; ok {
				switch s := v.(type) {
				case string:
					if s != "" {
						idSet[s] = struct{}{}
					}
				case []byte:
					if len(s) > 0 {
						idSet[string(s)] = struct{}{}
					}
				}
			}
		}
	}

	if len(idSet) == 0 {
		return
	}

	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}

	users, err := a.Store.User.GetByIDs(ids)
	if err != nil {
		return
	}

	userMap := make(map[string]map[string]interface{}, len(users))
	for _, u := range users {
		userMap[u.ID] = map[string]interface{}{
			"id": u.ID, "name": u.Name, "lastname": u.LastName, "photo": u.Photo,
		}
	}

	for i, item := range items {
		for _, f := range userFields {
			var raw string
			switch v := item[f].(type) {
			case string:
				raw = v
			case []byte:
				raw = string(v)
			}

			if info, ok := userMap[raw]; ok {
				items[i][f] = info
			}
		}
	}
}

func generateAppToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return hex.EncodeToString(b), nil
}
func (a *App) loadPublicApp(ctx context.Context, token string, user *model.User) (*model.WorkspaceApp, *model.AppError) {
	app, err := a.Store.Workspace.GetAppByToken(ctx, token)
	if err != nil {
		tlog.Errorw("Failed to retrieve public app", "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}
	// Anonymous access is disabled for all apps for now, until public
	// submission gets its own hardening pass.
	if user == nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusUnauthorized)
	}

	applyTableRules(app)

	return app, nil
}

func (a *App) GetPublicApp(ctx context.Context, token string, user *model.User) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	for i, s := range app.Sections {
		if addsRowsWithStatus(s) {
			app.Sections[i].NewRowStatuses = a.newRowStatuses(*user, s.WorkspaceID, s.TableID)
		}
	}

	if user != nil {
		if isMember, _ := a.Store.Workspace.IsMember(app.WorkspaceID, user.ID); isMember {
			members, err := a.Store.Workspace.GetMembers(app.WorkspaceID)
			if err != nil {
				tlog.Warnw("Failed to retrieve workspace members for public app", "workspace_id", app.WorkspaceID, "error", err)
			} else {
				for i := range members {
					members[i].UserInfo.Email = ""
				}

				app.Members = members
			}
		}
	}

	tables, appErr := a.appMasterLinkTables(ctx, *user, app.Sections)
	if appErr != nil {
		return nil, appErr
	}

	app.LinkTables = tables

	return app, nil
}

// appMasterLinkTables are the tables a master link field may name: those of
// its section's workspace the user sees.
func (a *App) appMasterLinkTables(ctx context.Context, user model.User, sections []model.WorkspaceAppSection) ([]model.FormLinkTable, *model.AppError) {
	var tables []model.FormLinkTable
	seen := map[string]bool{}
	for _, s := range sections {
		if seen[s.WorkspaceID] || !slices.ContainsFunc(s.Fields, func(f model.WorkspaceAppSectionField) bool { return f.FieldType == "master link" }) {
			continue
		}

		seen[s.WorkspaceID] = true
		linkable, err := a.Store.Workspace.GetAppLinkTables(ctx, s.WorkspaceID)
		if err != nil {
			tlog.Errorw("Failed to retrieve link tables for public app", "workspace_id", s.WorkspaceID, "error", err)
			return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
		}

		candidates := make([]model.WorkspaceTable, 0, len(linkable))
		for _, t := range linkable {
			candidates = append(candidates, model.WorkspaceTable{ID: t.ID})
		}

		visible := map[string]bool{}
		for _, t := range a.resolveAccess(a.buildAccessInput(user, s.WorkspaceID)).VisibleTables(candidates) {
			visible[t.ID] = true
		}

		for _, t := range linkable {
			if visible[t.ID] {
				tables = append(tables, t)
			}
		}
	}

	return tables, nil
}

type AppListSectionResponse struct {
	Columns []AppListColumn          `json:"columns"`
	Rows    []map[string]interface{} `json:"rows"`
	Total   int                      `json:"total"`
	Page    int                      `json:"page"`
	Limit   int                      `json:"limit"`
}

type AppListColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

func (a *App) GetPublicAppListSection(ctx context.Context, token, sectionID string, user *model.User, page, limit int, search string) (*AppListSectionResponse, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	sections, _ := a.sectionsForUser(ctx, user, app, app.Sections)
	var section *model.WorkspaceAppSection
	for i := range sections {
		if sections[i].ID == sectionID && sections[i].SectionType == "list" {
			section = &sections[i]
			break
		}
	}

	if section == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	tableName, err := a.Store.Workspace.GetTableName(section.TableID)
	if err != nil || tableName == "" {
		tlog.Errorw("Failed to get table name for list section", "section_id", sectionID, "error", err)
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	var columns []AppListColumn
	var fieldNames []string
	for _, f := range section.Fields {
		if f.Visible {
			columns = append(columns, AppListColumn{Key: f.HeaderName, Label: f.Label})
			fieldNames = append(fieldNames, f.HeaderName)
		}
	}

	scope := a.rowScope(*user, section.WorkspaceID, section.TableID)
	rows, total, err := a.Store.Workspace.GetAppListSectionRows(ctx, tableName, fieldNames, page, limit, search, scope)
	if err != nil {
		tlog.Errorw("Failed to fetch list section rows", "table", tableName, "error", err)
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	if rows == nil {
		rows = []map[string]interface{}{}
	}

	if len(rows) > 0 {
		if colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName); err == nil {
			headers := a.buildTableHeaders(section.TableID, colTypes, true, true)
			a.hydrateLinkedAndSingleSelect(ctx, rows, headers)
			a.restrictLinkedItems(ctx, rows, headers, *user, section.WorkspaceID)
			a.resolveUserFields(ctx, rows, headers)
		}
	}

	return &AppListSectionResponse{Columns: columns, Rows: rows, Total: total, Page: page, Limit: limit}, nil
}

func (a *App) GetPublicAppLinkedItems(ctx context.Context, token, linkedTableID string, user *model.User, search string, page, limit int) (*LinkedItemsResponse, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	// linkedTableID must be referenced by a field in a section the user can
	// access, and only that section's fetch-from columns are added to the items.
	workspaceID := ""
	var extraCols []string
	sections, _ := a.sectionsForUser(ctx, user, app, app.Sections)
	for _, s := range sections {
		for _, f := range s.Fields {
			if f.Visible && (f.LinkedID == linkedTableID || f.ParentTableID == linkedTableID) {
				workspaceID = s.WorkspaceID
				hidden := a.hiddenFieldsFor(*user, s.WorkspaceID, linkedTableID)
				extraCols = append(extraCols, fetchFromColsForLinkedField(s, f.HeaderName, hidden)...)
			}
		}
	}

	if workspaceID == "" {
		return nil, model.NewAppError("workspace.app_linked_not_found", http.StatusNotFound)
	}

	tableName, singleSelect, err := a.Store.Workspace.GetAppLinkedTableInfo(ctx, linkedTableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve linked table info for app", "linked_table_id", linkedTableID, "error", err)
		return nil, model.NewAppError("workspace.app_linked_failed", http.StatusInternalServerError)
	}

	if tableName == "" {
		return nil, model.NewAppError("workspace.app_linked_not_found", http.StatusNotFound)
	}

	// A single-select's options belong to the section's own table; a link's
	// rows are another table's.
	if !singleSelect && !a.canReadTable(ctx, *user, workspaceID, linkedTableID) {
		return nil, model.NewAppError("workspace.app_linked_not_found", http.StatusNotFound)
	}

	extraCols = a.validTableColumns(tableName, extraCols)
	var scope model.SQLFilter
	if !singleSelect {
		scope = a.rowScope(*user, workspaceID, linkedTableID)
	}

	items, total, err := a.Store.Workspace.GetAppLinkedTableRows(ctx, tableName, singleSelect, search, page, limit, extraCols, scope)
	if err != nil {
		tlog.Errorw("Failed to retrieve linked table rows for app", "table", tableName, "error", err)
		return nil, model.NewAppError("workspace.app_linked_failed", http.StatusInternalServerError)
	}

	if items == nil {
		items = []map[string]interface{}{}
	}

	return &LinkedItemsResponse{Items: items, Total: total, Page: page, Limit: limit}, nil
}

// Fetch-from is scoped to the linked picker's own section, never across
// sections, and to the linked table's columns the user's role does not hide.
// The fields the section's lookups read through the picker are given too, so
// the page shows them, and what reads them, before the save.
func fetchFromColsForLinkedField(section model.WorkspaceAppSection, linkedFieldHeaderName string, hidden map[string]bool) []string {
	var cols []string
	for _, f := range section.Fields {
		if f.FetchFromField == linkedFieldHeaderName && f.FetchFromCol != "" && !hidden[f.FetchFromCol] {
			cols = append(cols, f.FetchFromCol)
		}

		if lookup, ok := sectionLookup(f); ok && lookup.LinkField == linkedFieldHeaderName && !hidden[lookup.SourceField] {
			cols = append(cols, lookup.SourceField)
		}
	}

	return cols
}

// sectionLookup reads a section field's formula as a lookup.
func sectionLookup(f model.WorkspaceAppSectionField) (model.RollupSpec, bool) {
	if f.FieldType != "calculations" || f.Formula == nil {
		return model.RollupSpec{}, false
	}

	var spec model.FormulaSpec
	raw, err := json.Marshal(f.Formula)
	if err != nil || json.Unmarshal(raw, &spec) != nil {
		return model.RollupSpec{}, false
	}

	rollup, ok := spec.Rollup()

	return rollup, ok && rollup.Op == "LOOKUP"
}

// A fetch-from column renamed or removed since it was configured stops being
// fetched instead of breaking the query.
func (a *App) validTableColumns(tableName string, cols []string) []string {
	if len(cols) == 0 {
		return nil
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil
	}

	exists := make(map[string]bool, len(colTypes))
	for _, ct := range colTypes {
		exists[ct.Name()] = true
	}

	return filterKnownColumns(cols, exists)
}

func filterKnownColumns(cols []string, exists map[string]bool) []string {
	seen := make(map[string]bool, len(cols))
	var valid []string
	for _, c := range cols {
		if exists[c] && !seen[c] {
			seen[c] = true
			valid = append(valid, c)
		}
	}

	return valid
}

// Must match the frontend's toNumber: anything unparseable counts as 0.
func toFloatValue(v interface{}) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case string:
		cleaned := strings.ReplaceAll(val, ",", ".")
		var kept []rune
		for _, r := range cleaned {
			if (r >= '0' && r <= '9') || r == '.' || r == '-' {
				kept = append(kept, r)
			}
		}

		f, err := strconv.ParseFloat(string(kept), 64)
		if err != nil {
			return 0
		}

		return f
	default:
		return 0
	}
}

// Must match reduceAggregateValues in appSectionSync.js, or the preview and
// the saved total disagree.
func reduceAggregateValues(op string, values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	switch op {
	case "AVERAGE":
		var sum float64
		for _, v := range values {
			sum += v
		}

		return sum / float64(len(values))
	case "MIN":
		min := values[0]
		for _, v := range values[1:] {
			if v < min {
				min = v
			}
		}

		return min
	case "MAX":
		max := values[0]
		for _, v := range values[1:] {
			if v > max {
				max = v
			}
		}

		return max
	default:
		var sum float64
		for _, v := range values {
			sum += v
		}

		return sum
	}
}
