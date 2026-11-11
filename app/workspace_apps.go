// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

func (a *App) CreateWorkspaceApp(ctx context.Context, workspaceID string, req model.WorkspaceApp, user model.User) (*model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionCreateApp) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}
	if !a.Server.License.HasAppBuilderForms() {
		return nil, model.NewAppError("license.feature_unavailable", http.StatusPaymentRequired)
	}
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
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
	// The creator must become a member here, not as a best-effort afterthought:
	// if this fails the app exists with nobody able to access it.
	owner := &model.WorkspaceAppMember{
		ID:                 model.NewID(),
		AppID:              req.ID,
		UserID:             user.ID,
		CanViewSubmissions: true,
		MaxPermLevel:       127,
		CreatedAt:          time.Now().Unix(),
	}
	if err := a.Store.Workspace.AddAppMember(ctx, owner); err != nil {
		tlog.Errorw("Failed to add creator as app owner", "app_id", req.ID, "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.app_create_failed", http.StatusInternalServerError)
	}
	return &req, nil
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
	if appErr := a.enforceAccessMode(ctx, app, &user); appErr != nil {
		return nil, appErr
	}
	app.Sections = a.filterAppSectionsByTableVisibility(user, app.Sections)
	return app, nil
}

// GetWorkspaceApps filters to apps the caller may see: every app needs the
// caller in its workspace, and their roles may hide some, per
// enforceAccessModeAndLevel.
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

	visible := make([]model.WorkspaceApp, 0, len(apps))
	for _, app := range apps {
		if a.enforceAccessMode(ctx, &app, &user) == nil {
			app.Sections = a.filterAppSectionsByTableVisibility(user, app.Sections)
			visible = append(visible, app)
		}
	}
	return visible, nil
}

// canCreateInAppSection reports whether the user's role may add items to the
// section's table. The table need not be visible to them: create_task on a
// hidden table is how a role adds only through apps, never in Grid.
func (a *App) canCreateInAppSection(ctx context.Context, user model.User, workspaceID, tableID string) bool {
	return a.CheckTableInWorkspace(ctx, workspaceID, tableID) == nil &&
		a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateTask, model.PermissionCreateTask)
}

// sectionsForUser keeps the sections the user's workspace roles let them use:
// a section that adds rows needs create_task on its table, even a table they
// cannot see, and any other section needs the table to be visible. The app is
// incomplete when a kept section depends on one that was dropped, such as
// repeating rows whose parent form is gone or a total over hidden rows.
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
	for _, s := range withWorkspace {
		usable := visible[s.ID]
		addsRows := s.SectionType != "list" && s.AllowCreate
		if addsRows {
			usable = a.canCreateInAppSection(ctx, *user, s.WorkspaceID, s.TableID)
		}

		if usable {
			s.Fields = usableSectionFields(s.Fields, a.restrictedFieldsFor(*user, s.WorkspaceID, s.TableID), addsRows)
			kept = append(kept, s)
		} else {
			dropped[s.ID] = true
		}
	}

	for _, s := range kept {
		for _, dep := range sectionDependencies(s, withWorkspace) {
			if dropped[dep] {
				return kept, true
			}
		}
	}

	return kept, false
}

// usableSectionFields leaves out the fields the user's roles keep from them:
// a hidden field everywhere, and a read-only one where the section adds rows,
// since the user may not set it there.
func usableSectionFields(fields []model.WorkspaceAppSectionField, restricted map[string]string, addsRows bool) []model.WorkspaceAppSectionField {
	if len(restricted) == 0 {
		return fields
	}

	kept := make([]model.WorkspaceAppSectionField, 0, len(fields))
	for _, f := range fields {
		access, limited := restricted[f.HeaderName]
		if limited && (access == model.FieldAccessHidden || addsRows) {
			continue
		}
		kept = append(kept, f)
	}

	return kept
}

// sectionDependencies lists the sections whose submitted values the section
// needs: the sources of its totals, the section its row names are copied
// from, and, for repeating rows, the form sections their links point at.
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

// readableAppSections keeps the sections whose table the user's workspace
// roles show. Unlike the app page, a table they may only add to stays out:
// adding to a table is not reading it.
func (a *App) readableAppSections(user model.User, app *model.WorkspaceApp) ([]model.WorkspaceAppSection, map[string]map[string]bool) {
	sections := a.filterAppSectionsByTableVisibility(user, sectionsWithWorkspace(app, app.Sections))
	hiddenBySection := make(map[string]map[string]bool, len(sections))
	for i, s := range sections {
		hidden := a.hiddenFieldsFor(user, s.WorkspaceID, s.TableID)
		hiddenBySection[s.ID] = hidden

		fields := make([]model.WorkspaceAppSectionField, 0, len(s.Fields))
		for _, f := range s.Fields {
			if !hidden[f.HeaderName] {
				fields = append(fields, f)
			}
		}
		sections[i].Fields = fields
	}

	return sections, hiddenBySection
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

// filterAppSectionsByTableVisibility hides a section when the caller's role
// for the section's own workspace is in per-table mode and doesn't grant
// view access to the section's table. A workspace-level role (including
// admin) is unrestricted here, exactly like Grid's own table list.
func (a *App) filterAppSectionsByTableVisibility(user model.User, sections []model.WorkspaceAppSection) []model.WorkspaceAppSection {
	if len(sections) == 0 {
		return sections
	}

	visibleTableIDsByWorkspace := make(map[string]map[string]bool)
	visible := make([]model.WorkspaceAppSection, 0, len(sections))

	for _, s := range sections {
		visibleTableIDs, ok := visibleTableIDsByWorkspace[s.WorkspaceID]
		if !ok {
			tables, err := a.Store.Workspace.GetAllTablesBasic(s.WorkspaceID)
			if err != nil {
				tlog.Errorw("Failed to retrieve tables for app section visibility", "workspace_id", s.WorkspaceID, "error", err)
				visibleTableIDsByWorkspace[s.WorkspaceID] = map[string]bool{}
				continue
			}

			in := a.buildAccessInput(user, s.WorkspaceID)
			visibleTableIDs = make(map[string]bool, len(tables))
			for _, t := range a.filterTablesByPerTableModeFromInput(in, tables) {
				visibleTableIDs[t.ID] = true
			}
			visibleTableIDsByWorkspace[s.WorkspaceID] = visibleTableIDs
		}

		if visibleTableIDs[s.TableID] {
			visible = append(visible, s)
		}
	}
	return visible
}

func (a *App) UpdateWorkspaceApp(ctx context.Context, appID, workspaceID string, req model.WorkspaceApp, user model.User) (*model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	req.ID = appID
	req.WorkspaceID = workspaceID

	// Verify each section's table_id belongs to a workspace the caller can access.
	// Prevents cross-workspace writes by supplying a foreign table UUID.
	for _, sec := range req.Sections {
		if sec.TableID == "" {
			continue
		}
		ok, terr := a.Store.Workspace.TableBelongsToWorkspace(ctx, sec.TableID, sec.WorkspaceID)
		if terr != nil {
			tlog.Errorw("Failed to verify table ownership", "table_id", sec.TableID, "workspace_id", sec.WorkspaceID, "error", terr)
			return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
		}
		if !ok {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
		if !a.ProjectWorkspaceHasPermission(user, sec.WorkspaceID, model.PermissionViewGrid) {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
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
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	if err := a.Store.Workspace.DeleteApp(ctx, appID, workspaceID); err != nil {
		tlog.Errorw("Failed to delete workspace app", "app_id", appID, "workspace_id", workspaceID, "error", err)
		return model.NewAppError("workspace.app_delete_failed", http.StatusInternalServerError)
	}
	return nil
}

// GetAllTablesForUser lists every table across every workspace the user
// belongs to, for the app builder's table picker. There is no single store
// query for this, so it reads the user's workspaces and unions each one's
// tables, same as if the caller paged through GetWorkspaceTables per workspace.
func (a *App) GetAllTablesForUser(ctx context.Context, user model.User) ([]model.WorkspaceTable, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	workspaces, err := a.Store.Workspace.GetAllForUser(user.ID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspaces for user", "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.app_tables_retrieval_failed", http.StatusInternalServerError)
	}
	if len(workspaces) == 0 {
		return []model.WorkspaceTable{}, nil
	}

	var filtered []model.WorkspaceTable
	for _, ws := range workspaces {
		tables, err := a.Store.Workspace.GetAllTablesBasic(ws.ID)
		if err != nil {
			tlog.Errorw("Failed to retrieve tables for workspace", "workspace_id", ws.ID, "error", err)
			return nil, model.NewAppError("workspace.app_tables_retrieval_failed", http.StatusInternalServerError)
		}
		in := a.buildAccessInput(user, ws.ID)
		filtered = append(filtered, a.filterTablesByPerTableModeFromInput(in, tables)...)
	}
	if len(filtered) == 0 {
		return []model.WorkspaceTable{}, nil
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
			result[i] = table
		}(i, rt)
	}
	wg.Wait()
	return result, nil
}

// enforceAccessModeAndLevel applies the app's own access mode first, then
// the user's workspace roles: a role can hide the app or raise the section
// level the user sees.
func (a *App) enforceAccessModeAndLevel(ctx context.Context, app *model.WorkspaceApp, user *model.User) (int, *model.AppError) {
	level, appErr := a.accessModeLevel(ctx, app, user)
	if appErr != nil || user == nil {
		return level, appErr
	}

	access, appErr := a.appAccess(*user, app.WorkspaceID)
	if appErr != nil {
		return 0, appErr
	}

	if !access.AppVisible(app.ID) {
		return 0, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return max(level, access.AppLevel(app.ID)), nil
}

// appAccess resolves the user's workspace roles together with their app
// entries. Those entries are read only here, so table checks elsewhere don't
// pay for the extra query.
func (a *App) appAccess(user model.User, workspaceID string) (interfaces.WorkspaceAccess, *model.AppError) {
	return a.appAccessFromInput(a.buildAccessInput(user, workspaceID), workspaceID)
}

func (a *App) appAccessFromInput(in interfaces.AccessInput, workspaceID string) (interfaces.WorkspaceAccess, *model.AppError) {
	roleIDs := make([]string, 0, len(in.Roles))
	for _, r := range in.Roles {
		roleIDs = append(roleIDs, r.ID)
	}

	perms, err := a.Store.Workspace.GetAppPermissionsForRoles(roleIDs, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to read app permissions", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_access_failed", http.StatusInternalServerError)
	}

	in.AppPerms = perms
	return a.resolveAccess(in), nil
}

// accessModeLevel requires the user to belong to the app's workspace, whatever
// access mode the app has stored: who may use an app is set on workspace
// roles. An app_members row can still raise the section level.
func (a *App) accessModeLevel(ctx context.Context, app *model.WorkspaceApp, user *model.User) (int, *model.AppError) {
	if user == nil {
		return 0, model.NewAppError("workspace.forbidden", http.StatusUnauthorized)
	}

	if !a.IsWorkspaceMemberOrGroupMember(app.WorkspaceID, user.ID) {
		return 0, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	_, _, level, _ := a.Store.Workspace.IsAppMember(ctx, app.ID, user.ID)
	return level, nil
}

func (a *App) enforceAccessMode(ctx context.Context, app *model.WorkspaceApp, user *model.User) *model.AppError {
	_, appErr := a.enforceAccessModeAndLevel(ctx, app, user)
	return appErr
}

// appMemberCanViewSubmissions reports whether a user's app_members row has
// can_view_submissions set, one of their roles grants view_submissions, or
// their roles are all workspace-level and leave the app visible —
// additive to (never a replacement for) the workspace-level
// PermissionUpdateApp check: it lets a member view and export an app's
// submissions without needing full workspace admin rights.
func (a *App) appMemberCanViewSubmissions(ctx context.Context, appID, workspaceID string, user model.User) bool {
	ok, canView, _, err := a.Store.Workspace.IsAppMember(ctx, appID, user.ID)
	if err == nil && ok && canView {
		return true
	}

	in := a.buildAccessInput(user, workspaceID)
	access, appErr := a.appAccessFromInput(in, workspaceID)
	if appErr != nil {
		return false
	}

	if access.CanViewAppSubmissions(appID) {
		return true
	}

	// Roles that are all workspace-level already show every row of the app's
	// tables in Grid, so its submissions reveal nothing more.
	return onlyWorkspaceLevelRoles(in.Roles) && !access.AssignedOnlyAll() && access.AppVisible(appID)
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

func (a *App) getAppForWorkspace(ctx context.Context, appID, workspaceID string) (*model.WorkspaceApp, *model.AppError) {
	app, err := a.Store.Workspace.GetApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve app for workspace", "app_id", appID, "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}
	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}
	return app, nil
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

// loadPublicApp resolves a public app by its token for an anonymous or
// logged-in viewer, reporting a DB failure as 500 rather than a false 404.
func (a *App) loadPublicApp(ctx context.Context, token string, user *model.User) (*model.WorkspaceApp, *model.AppError) {
	app, err := a.Store.Workspace.GetAppByToken(ctx, token)
	if err != nil {
		tlog.Errorw("Failed to retrieve public app", "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}
	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}
	// Anonymous access is disabled for all apps for now, regardless of
	// RequiresLogin, until public submission gets its own hardening pass.
	if user == nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusUnauthorized)
	}
	return app, nil
}

func (a *App) GetPublicApp(ctx context.Context, token string, user *model.User) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}
	userLevel, appErr2 := a.enforceAccessModeAndLevel(ctx, app, user)
	if appErr2 != nil {
		return nil, appErr2
	}
	visible := app.Sections[:0]
	for _, s := range app.Sections {
		if s.PermLevel <= userLevel {
			visible = append(visible, s)
		}
	}
	app.Sections, app.AccessIncomplete = a.sectionsForUser(ctx, user, app, visible)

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

	linkedTableIDs := map[string]bool{}
	for _, s := range app.Sections {
		for _, f := range s.Fields {
			if f.LinkedID != "" {
				linkedTableIDs[f.LinkedID] = true
			}
		}
	}
	if len(linkedTableIDs) > 0 {
		allTables, err := a.Store.Workspace.GetAppLinkTables(ctx, app.WorkspaceID)
		if err != nil {
			tlog.Warnw("Failed to retrieve link tables for public app", "workspace_id", app.WorkspaceID, "error", err)
		} else {
			for _, t := range allTables {
				if linkedTableIDs[t.ID] {
					app.LinkTables = append(app.LinkTables, t)
				}
			}
		}
	}
	return app, nil
}

func (a *App) GetAppByToken(ctx context.Context, token string) (*model.WorkspaceApp, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	app, err := a.Store.Workspace.GetAppByToken(ctx, token)
	if err != nil {
		tlog.Errorw("Failed to retrieve app by token", "error", err)
		return nil, model.NewAppError("workspace.app_get_failed", http.StatusInternalServerError)
	}
	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}
	return app, nil
}

func (a *App) GetTableFieldsForApp(ctx context.Context, workspaceID, tableID string, user model.User) ([]model.TableFieldInfo, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	fields, err := a.Store.Workspace.GetTableFieldsForApp(ctx, workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve table fields for app", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_fields_failed", http.StatusInternalServerError)
	}
	return fields, nil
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
	userLevel, appErr2 := a.enforceAccessModeAndLevel(ctx, app, user)
	if appErr2 != nil {
		return nil, appErr2
	}
	sections, _ := a.sectionsForUser(ctx, user, app, app.Sections)
	var section *model.WorkspaceAppSection
	for i := range sections {
		if sections[i].ID == sectionID && sections[i].SectionType == "list" && sections[i].PermLevel <= userLevel {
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
	rows, total, err := a.Store.Workspace.GetAppListSectionRows(ctx, tableName, fieldNames, page, limit, search)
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
	userLevel, appErr := a.enforceAccessModeAndLevel(ctx, app, user)
	if appErr != nil {
		return nil, appErr
	}
	// Whitelist: linkedTableID must be referenced by a field in a section the
	// user can access. While we're there, also collect any "fetch from"
	// columns sibling fields in that same section need from this link, so
	// the item list can include exactly those columns and nothing else —
	// never a full-row projection (see GetAppLinkedTableRows).
	allowed := false
	var extraCols []string
	sections, _ := a.sectionsForUser(ctx, user, app, app.Sections)
	for _, s := range sections {
		if s.PermLevel > userLevel {
			continue
		}
		for _, f := range s.Fields {
			if f.LinkedID == linkedTableID || f.ParentTableID == linkedTableID {
				allowed = true
				extraCols = append(extraCols, fetchFromColsForLinkedField(s, f.HeaderName)...)
			}
		}
	}
	if !allowed {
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
	extraCols = a.validTableColumns(tableName, extraCols)
	var scope model.SQLFilter
	if !singleSelect {
		scope = a.assignedOnlyFilter(*user, app.WorkspaceID, linkedTableID)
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

// fetchFromColsForLinkedField returns the distinct linked-table columns that
// sibling fields in the same section need, for any field configured to
// "fetch from" the one at linkedFieldHeaderName (fetch-from is scoped to
// fields within the same section as the linked picker, never cross-section).
func fetchFromColsForLinkedField(section model.WorkspaceAppSection, linkedFieldHeaderName string) []string {
	var cols []string
	for _, f := range section.Fields {
		if f.FetchFromField == linkedFieldHeaderName && f.FetchFromCol != "" {
			cols = append(cols, f.FetchFromCol)
		}
	}
	return cols
}

// validTableColumns filters cols down to ones that actually exist on
// tableName, so a stale "fetch from" column (e.g. one renamed or removed
// after the field was configured) just stops being fetched rather than
// breaking the linked-item query outright.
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

// filterKnownColumns keeps only the entries of cols present (as a key) in
// exists, deduplicated and in their original order.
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

// nameFillDisplayValue reads a name-fill source field as a string. A linked
// picker field's submitted value is the picked record's object (or, for
// multi-select, an array of them), not a plain string, so this mirrors the
// frontend's own displayValueOf: fall back to the item's own "name" rather
// than stringifying the object itself.
func nameFillDisplayValue(v interface{}) string {
	if arr, ok := v.([]interface{}); ok {
		if len(arr) == 0 {
			return ""
		}
		v = arr[len(arr)-1]
	}
	if m, ok := v.(map[string]interface{}); ok {
		name, _ := m["name"].(string)
		return name
	}
	s, _ := v.(string)
	return s
}

// toFloatValue reads a submitted field value as a number for aggregation,
// mirroring the frontend's own toNumber: strips everything but digits/./-,
// treats anything unparseable as 0 rather than erroring the whole request.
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

// reduceAggregateValues mirrors the frontend's reduceAggregateValues in
// appSectionSync.js exactly, so the live preview and this authoritative
// server-side recompute never disagree.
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
	default: // SUM, and the default for an unknown op
		var sum float64
		for _, v := range values {
			sum += v
		}
		return sum
	}
}

func (a *App) SubmitPublicApp(ctx context.Context, token string, req model.AppSubmitRequest, user *model.User, clientIP string) ([]map[string]interface{}, *model.AppError) {
	if req.Honeypot != "" {
		return nil, nil
	}
	if appErr := a.checkSubmitRateLimit(a.appSubmitLimiter(), clientIP, token, "Failed to check app submit rate limit"); appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}
	userLevel, appErr2 := a.enforceAccessModeAndLevel(ctx, app, user)
	if appErr2 != nil {
		return nil, appErr2
	}

	reachable := make([]model.WorkspaceAppSection, 0, len(app.Sections))
	for _, s := range app.Sections {
		if s.PermLevel <= userLevel {
			reachable = append(reachable, s)
		}
	}
	if _, incomplete := a.sectionsForUser(ctx, user, app, reachable); incomplete {
		return nil, model.NewAppError("workspace.app_submit_incomplete_access", http.StatusForbidden)
	}

	sessionID := model.NewID()
	now := time.Now().Unix()
	session := &model.WorkspaceAppSession{
		ID:          sessionID,
		AppID:       app.ID,
		SubmittedAt: now,
	}
	if user != nil {
		session.SubmittedBy = user.ID
		if info, err := json.Marshal(map[string]interface{}{
			"id": user.ID, "name": user.Name, "lastname": user.LastName, "photo": user.Photo,
		}); err == nil {
			session.SubmitterInfo = info
		}
	}

	type requiredField struct {
		name string
		rule *model.AppVisibilityRule
	}
	type sectionInfo struct {
		tableID           string
		workspaceID       string
		sectionType       string
		permLevel         int
		allowed           map[string]bool
		required          []requiredField
		fieldTypes        map[string]string // col → field type, for submission coercion
		fileFields        map[string]bool   // col → is file field
		fileFieldIDs      map[string]string // col → field ID
		linkedFieldIDs    map[string]string // col → the field's target data table ID
		nameFillSectionID string
		nameFillField     string
		aggregationRules  []model.AggregationRule
		allowCreate       bool
	}
	sectionMap := make(map[string]sectionInfo, len(app.Sections))
	for _, s := range app.Sections {
		if s.PermLevel > userLevel {
			continue
		}
		set := make(map[string]bool, len(s.Fields))
		fieldTypes := make(map[string]string, len(s.Fields))
		fileFields := make(map[string]bool)
		fileFieldIDs := make(map[string]string)
		linkedFieldIDs := make(map[string]string)
		var req []requiredField
		sectionWorkspace := s.WorkspaceID
		if sectionWorkspace == "" {
			sectionWorkspace = app.WorkspaceID
		}
		// A field the submitter may only read, or not see, is neither taken
		// from them nor required of them.
		restricted := a.restrictedFieldsFor(*user, sectionWorkspace, s.TableID)
		for _, f := range s.Fields {
			fieldTypes[f.HeaderName] = f.FieldType
			if _, limited := restricted[f.HeaderName]; f.Visible && !limited {
				set[f.HeaderName] = true
				if f.Required {
					req = append(req, requiredField{name: f.HeaderName, rule: f.VisibilityRule})
				}
				if f.FieldType == "file" {
					fileFields[f.HeaderName] = true
					fileFieldIDs[f.HeaderName] = f.WorkspaceFieldID
				}
			}
			// Tracked regardless of Visible: the repeating-row-to-parent auto-link
			// (below) fills this in itself via ChangeTaskLinks, so a submitter never
			// needs to see or fill it in themselves to have it work.
			//
			// f.SingleSelect folds together two different things (see
			// loadSectionFields' query: wt_l.single_select OR wr.single_link)
			// and only one of them means "not a junction-table link": a "link"
			// field constrained to one record (single_link) is still backed by
			// the same junction table as an unconstrained one, so it still
			// needs ChangeTaskLinks below — only a true dedicated "status" or
			// "single select" field (its own small built-in options list,
			// written as a plain column) does not.
			if f.LinkedID != "" && f.FieldType != "status" && f.FieldType != "single select" {
				linkedFieldIDs[f.HeaderName] = f.ParentTableID
			}
			if f.FieldType == "calculations" {
				set[f.HeaderName] = true
			}
		}
		for _, rule := range s.AggregationRules {
			set[rule.TargetField] = true
		}
		set["name"] = true // name column always exists; allow it even when the field is hidden
		wsID := s.WorkspaceID
		if wsID == "" {
			wsID = app.WorkspaceID
		}
		sectionMap[s.ID] = sectionInfo{tableID: s.TableID, workspaceID: wsID, permLevel: s.PermLevel, sectionType: s.SectionType, allowed: set, required: req, fieldTypes: fieldTypes, fileFields: fileFields, fileFieldIDs: fileFieldIDs, linkedFieldIDs: linkedFieldIDs, nameFillSectionID: s.NameFillSectionID, nameFillField: s.NameFillField, aggregationRules: s.AggregationRules, allowCreate: s.AllowCreate}
	}

	repeatingCount := map[string]int{}
	canCreate := map[string]bool{}
	limitsByWorkspace := map[string]map[string][]string{}
	for _, sec := range req.Sections {
		info, ok := sectionMap[sec.SectionID]
		if !ok {
			return nil, model.NewAppError("workspace.app_submit_invalid", http.StatusBadRequest)
		}
		if info.sectionType == "list" {
			continue
		}
		limits, ok := limitsByWorkspace[info.workspaceID]
		if !ok {
			limits = a.resolveAccess(a.buildAccessInput(*user, info.workspaceID)).RecordLimits()
			limitsByWorkspace[info.workspaceID] = limits
		}
		for col, linkedTableID := range info.linkedFieldIDs {
			allowed := limits[linkedTableID]
			if len(allowed) == 0 {
				continue
			}

			raw, _ := sec.Fields[col].(string)
			for _, id := range strings.Split(raw, ",") {
				if id = strings.TrimSpace(id); id != "" && !slices.Contains(allowed, id) {
					return nil, model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
				}
			}
		}
		if status, _ := sec.Fields["status"].(string); status != "" && info.allowed["status"] {
			if allowed, _ := a.statusMoveAllowed(*user, info.workspaceID, info.tableID, "", status); !allowed {
				return nil, model.NewAppError("workspace.status_move_not_allowed", http.StatusForbidden)
			}
		}
		if !info.allowCreate {
			return nil, model.NewAppError("workspace.app_submit_create_disabled", http.StatusForbidden)
		}
		allowed, checked := canCreate[sec.SectionID]
		if !checked {
			allowed = a.canCreateInAppSection(ctx, *user, info.workspaceID, info.tableID)
			canCreate[sec.SectionID] = allowed
		}
		if !allowed {
			return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
		for _, rf := range info.required {
			// A field's own visibility_rule can make it conditionally
			// required — evaluated server-side against this same
			// submission, not trusted from the client, so a hidden-by-
			// condition field can't be used to smuggle past a real
			// requirement by lying about the trigger field's value.
			if requiredFieldMissing(rf.rule, sec.Fields, rf.name) {
				return nil, model.NewAppError("workspace.app_submit_required_field", http.StatusBadRequest)
			}
		}
		if info.sectionType == "repeating" {
			repeatingCount[sec.SectionID]++
			if repeatingCount[sec.SectionID] > 50 {
				return nil, model.NewAppError("workspace.app_submit_too_many_rows", http.StatusBadRequest)
			}
		}
	}

	var insertedRows []insertedAppRow

	// failAfterInsert removes the rows this submission already wrote, so a
	// failure part-way through never leaves half a submission behind.
	failAfterInsert := func() ([]map[string]interface{}, *model.AppError) {
		a.discardAppRows(ctx, insertedRows)
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	insertRow := func(sec model.AppSectionSubmit, info sectionInfo, parentTaskID string) (taskID, tableName string, err error) {
		safe := make(map[string]interface{}, len(sec.Fields))
		for col, val := range sec.Fields {
			if !info.allowed[col] || col == "parent_task_id" {
				continue
			}
			// Skip empty strings: integer/date columns reject '' and should receive NULL.
			if s, ok := val.(string); ok && s == "" {
				continue
			}
			// start_date and due_date are intrinsic task columns, not entries in
			// workspace_fields, so info.fieldTypes never carries their real type.
			fieldType := info.fieldTypes[col]
			if col == "start_date" || col == "due_date" {
				fieldType = "default_date"
			}
			safe[col] = coerceFieldValue(fieldType, val)
		}
		if parentTaskID != "" {
			safe["parent_task_id"] = parentTaskID
		}
		if user != nil {
			safe["created_by"] = user.ID
		}
		tableName, err = a.Store.Workspace.GetTableName(info.tableID)
		if err != nil {
			return "", "", err
		}
		taskID, err = a.Store.Workspace.CreateAppSectionRow(ctx, tableName, safe)
		if err != nil {
			return taskID, tableName, err
		}
		insertedRows = append(insertedRows, insertedAppRow{workspaceID: info.workspaceID, tableID: info.tableID, taskID: taskID})
		// Lock every field this app section owns on the new row, so a later
		// direct Grid View edit can't silently diverge from what the
		// structured submission actually recorded. A field added to the
		// table outside this section (e.g. Status) is never in info.allowed,
		// so it stays freely editable.
		lockFields := make([]string, 0, len(info.allowed))
		for col := range info.allowed {
			lockFields = append(lockFields, col)
		}
		if lerr := a.Store.Workspace.LockRowFields(ctx, info.workspaceID, info.tableID, taskID, lockFields); lerr != nil {
			tlog.Warnw("Failed to lock app-submitted row fields", "task_id", taskID, "error", lerr)
		}
		// Write linked field selections to the junction table (same as grid view does on edit).
		for col := range info.linkedFieldIDs {
			raw, _ := sec.Fields[col].(string)
			if raw == "" {
				continue
			}
			ids := strings.Split(raw, ",")
			cleaned := ids[:0]
			for _, id := range ids {
				if s := strings.TrimSpace(id); s != "" {
					cleaned = append(cleaned, s)
				}
			}
			if len(cleaned) == 0 {
				continue
			}
			if _, lerr := a.Store.Workspace.ChangeTaskLinks(ctx, info.workspaceID, info.tableID, taskID, col, cleaned, nil); lerr != nil {
				tlog.Warnw("Failed to write junction table for linked field", "col", col, "task_id", taskID, "error", lerr)
			}
		}
		// Notify anyone with this table open live, the same way a row created
		// from Grid View itself would.
		a.publishTaskRow(ctx, "task_created", info.workspaceID, info.tableID, taskID)
		return taskID, tableName, err
	}

	type batchEntry struct {
		tableID   string
		tableName string
		taskIDs   []string
	}
	batchByWS := map[string]map[string]*batchEntry{}

	collect := func(workspaceID, tableID, tableName, taskID string) {
		if batchByWS[workspaceID] == nil {
			batchByWS[workspaceID] = map[string]*batchEntry{}
		}
		if batchByWS[workspaceID][tableID] == nil {
			batchByWS[workspaceID][tableID] = &batchEntry{tableID: tableID, tableName: tableName}
		}
		batchByWS[workspaceID][tableID].taskIDs = append(batchByWS[workspaceID][tableID].taskIDs, taskID)
	}

	var pendingSubmissions []*model.WorkspaceAppSubmission

	saveSubmission := func(sectionID, taskID, parentTaskID string) {
		sub := &model.WorkspaceAppSubmission{
			ID: model.NewID(), SessionID: sessionID, AppID: app.ID,
			SectionID: sectionID, TaskID: taskID, ParentTaskID: parentTaskID, SubmittedAt: now,
		}
		if user != nil {
			sub.SubmittedBy = user.ID
		}
		pendingSubmissions = append(pendingSubmissions, sub)
	}

	// promoteFiles promotes pending app uploads to workspace attachments (same storage as grid view).
	promoteFiles := func(sec model.AppSectionSubmit, info sectionInfo, taskID string) {
		localPendingDir := filepath.Join("data", "projects", app.WorkspaceID, "apps", app.ID, "pending")
		backendPendingSubDir := app.WorkspaceID + "/apps/" + app.ID + "/pending"
		now := time.Now().Unix()
		for col, val := range sec.Fields {
			if !info.fileFields[col] {
				continue
			}
			s, ok := val.(string)
			if !ok || s == "" {
				continue
			}
			for _, fileID := range strings.Split(s, ",") {
				fileID = strings.TrimSpace(fileID)
				if fileID == "" {
					continue
				}

				localFinalDir := filepath.Join("data", "projects", info.workspaceID, info.tableID, taskID)
				backendFinalSubDir := info.workspaceID + "/" + info.tableID + "/" + taskID
				meta, ok := a.promotePendingFile(ctx, localPendingDir, backendPendingSubDir, localFinalDir, backendFinalSubDir, fileID)
				if !ok {
					continue
				}

				origName := meta.Name
				if origName == "" {
					origName = fileID + meta.Ext
				}

				// Create workspace attachment record so grid view can serve it.
				attachment := &model.WorkspaceAttachment{
					ID:          fileID,
					WorkspaceID: info.workspaceID,
					TableID:     info.tableID,
					FieldID:     info.fileFieldIDs[col],
					TaskID:      taskID,
					UserID:      "",
					Name:        origName,
					Size:        meta.Size,
					MimeType:    meta.MimeType,
					StorageID:   meta.StorageID,
					CreatedAt:   now,
					UpdatedAt:   now,
				}
				if err := a.Store.Workspace.UpdateAttachment(attachment); err != nil {
					tlog.Warnw("Failed to save workspace attachment for app submission", "file_id", fileID, "error", err)
				}
			}
		}
	}

	type autoNumCfg struct {
		field, prefix string
		padding       int
	}
	autoNumMap := map[string]autoNumCfg{}
	for _, s := range app.Sections {
		if s.AutoNumberEnabled && s.AutoNumberField != "" {
			autoNumMap[s.ID] = autoNumCfg{field: s.AutoNumberField, prefix: s.AutoNumberPrefix, padding: s.AutoNumberPadding}
		}
	}

	// Recompute aggregation sums server-side rather than trusting the
	// client-submitted value, which the frontend only ever uses as a
	// convenience default — overwrite before any row is inserted.
	for i := range req.Sections {
		sec := &req.Sections[i]
		info, ok := sectionMap[sec.SectionID]
		if !ok || len(info.aggregationRules) == 0 {
			continue
		}
		if sec.Fields == nil {
			sec.Fields = make(map[string]interface{})
		}
		for _, rule := range info.aggregationRules {
			var values []float64
			for _, src := range req.Sections {
				if src.SectionID != rule.SourceSectionID {
					continue
				}
				values = append(values, toFloatValue(src.Fields[rule.SourceField]))
			}
			result := reduceAggregateValues(rule.Op, values)
			rounded := math.Round(result*100) / 100
			sec.Fields[rule.TargetField] = strconv.FormatFloat(rounded, 'f', -1, 64)
		}
	}

	// Pass 1: form sections. Track inserted task IDs for parent linking in Pass 2.
	seenForm := map[string]bool{}
	formTaskIDs := map[string]string{} // form sectionID → inserted taskID
	for i := range req.Sections {
		sec := &req.Sections[i]
		info, ok := sectionMap[sec.SectionID]
		if !ok {
			return nil, model.NewAppError("workspace.app_submit_invalid", http.StatusBadRequest)
		}
		if info.sectionType != "form" {
			continue
		}
		if seenForm[sec.SectionID] {
			continue
		}
		seenForm[sec.SectionID] = true

		if cfg, hasNum := autoNumMap[sec.SectionID]; hasNum {
			n, err := a.Store.Workspace.NextAutoNumber(ctx, sec.SectionID)
			if err != nil {
				tlog.Errorw("Failed to generate auto-number", "section_id", sec.SectionID, "error", err)
				return failAfterInsert()
			}
			padding := cfg.padding
			if padding <= 0 {
				padding = 4
			}
			formatted := fmt.Sprintf("%s%0*d", cfg.prefix, padding, n)
			if sec.Fields == nil {
				sec.Fields = make(map[string]interface{})
			}
			sec.Fields[cfg.field] = formatted
			// Also set name so the grid record title shows the invoice number.
			if _, nameSet := sec.Fields["name"]; !nameSet || sec.Fields["name"] == "" {
				sec.Fields["name"] = formatted
			}
			info.allowed[cfg.field] = true
			info.allowed["name"] = true
		}

		taskID, tblName, err := insertRow(*sec, info, "")
		if err != nil {
			tlog.Errorw("Failed to insert form row", "table_id", info.tableID, "error", err)
			return failAfterInsert()
		}
		formTaskIDs[sec.SectionID] = taskID
		saveSubmission(sec.SectionID, taskID, "")
		collect(info.workspaceID, info.tableID, tblName, taskID)
		promoteFiles(*sec, info, taskID)
	}

	// A repeating row's parent is unambiguous only when the app has exactly one
	// form section; with zero or multiple, there's no way to tell which one it belongs to.
	var repeatingParentTaskID, repeatingParentTableID string
	if len(formTaskIDs) == 1 {
		for sid, tid := range formTaskIDs {
			repeatingParentTaskID = tid
			repeatingParentTableID = sectionMap[sid].tableID
		}
	}

	// Pass 2: repeating sections. The 50-row-per-section cap was already
	// enforced above, before any row was inserted.
	for _, sec := range req.Sections {
		info, ok := sectionMap[sec.SectionID]
		if !ok || info.sectionType != "repeating" {
			continue
		}
		// Apply name fill: copy a field value from the linked form section into this row's name.
		if info.nameFillSectionID != "" && info.nameFillField != "" {
			existingName, _ := sec.Fields["name"].(string)
			if existingName == "" {
				for i := range req.Sections {
					if req.Sections[i].SectionID != info.nameFillSectionID {
						continue
					}
					if v, ok := req.Sections[i].Fields[info.nameFillField]; ok {
						if fillVal := nameFillDisplayValue(v); fillVal != "" {
							if sec.Fields == nil {
								sec.Fields = make(map[string]interface{})
							}
							sec.Fields["name"] = fillVal
						}
					}
					break
				}
			}
		}
		taskID, tblName, err := insertRow(sec, info, "")
		if err != nil {
			tlog.Errorw("Failed to insert repeating row", "table_id", info.tableID, "error", err)
			return failAfterInsert()
		}
		// If this row has a linked field pointing at the (single, unambiguous)
		// parent form section's table, connect it to the just-created parent
		// row — the client can never submit this itself, since that row
		// doesn't exist until this request creates it.
		if repeatingParentTaskID != "" {
			for col, linkedTableID := range info.linkedFieldIDs {
				if linkedTableID != repeatingParentTableID {
					continue
				}
				if _, lerr := a.Store.Workspace.ChangeTaskLinks(ctx, info.workspaceID, info.tableID, taskID, col, []string{repeatingParentTaskID}, nil); lerr != nil {
					tlog.Warnw("Failed to auto-link repeating row to its parent", "col", col, "task_id", taskID, "error", lerr)
				}
			}
		}
		saveSubmission(sec.SectionID, taskID, repeatingParentTaskID)
		collect(info.workspaceID, info.tableID, tblName, taskID)
		promoteFiles(sec, info, taskID)
	}

	if err := a.Store.Workspace.CreateAppSession(ctx, session); err != nil {
		tlog.Errorw("Failed to create app session", "app_id", app.ID, "error", err)
		return failAfterInsert()
	}

	for _, sub := range pendingSubmissions {
		if serr := a.Store.Workspace.CreateAppSubmission(ctx, sub); serr != nil {
			tlog.Warnw("Failed to save app submission record", "task_id", sub.TaskID, "error", serr)
		}
	}

	for _, sec := range req.Sections {
		if len(sec.LinkedItems) == 0 {
			continue
		}
		info, ok := sectionMap[sec.SectionID]
		if !ok || info.sectionType != "list" {
			continue
		}
		linkedItems := sec.LinkedItems
		if len(linkedItems) > 200 {
			linkedItems = linkedItems[:200]
		}
		tableName, terr := a.Store.Workspace.GetTableName(info.tableID)
		if terr != nil || tableName == "" {
			tlog.Warnw("Skipping list section links: table lookup failed", "section_id", sec.SectionID, "error", terr)
			continue
		}
		for _, recordID := range linkedItems {
			if row, _ := a.Store.Workspace.GetAppSectionRow(ctx, tableName, recordID); row == nil {
				continue
			}
			link := &model.WorkspaceAppSubmissionLink{
				ID:          model.NewID(),
				SessionID:   sessionID,
				AppID:       app.ID,
				SectionID:   sec.SectionID,
				WorkspaceID: info.workspaceID,
				TableID:     info.tableID,
				RecordID:    recordID,
				CreatedAt:   now,
			}
			if err := a.Store.Workspace.CreateAppSubmissionLink(ctx, link); err != nil {
				tlog.Warnw("Failed to save submission link", "section_id", sec.SectionID, "record_id", recordID, "error", err)
			}
		}
	}

	submitterName := ""
	if user != nil {
		submitterName = user.Name + " " + user.LastName
	}
	creator := model.User{}
	if user != nil {
		creator = *user
	}
	go a.createProjectNotification(app.WorkspaceID, creator, model.NOTIFICATION_APP_SUBMISSION, map[string]interface{}{
		"userID":        app.CreatedBy,
		"appName":       app.Name,
		"sessionID":     sessionID,
		"submitterName": submitterName,
	})

	// Hydrate the inserted rows so the caller's browser tab can push them onto
	// its own already-open workspace socket, the same way a public form
	// submission does — there is no backend push for this, by design.
	var createdRows []map[string]interface{}
	for wsID, tables := range batchByWS {
		for _, be := range tables {
			tasks := make([]map[string]interface{}, 0, len(be.taskIDs))
			for _, id := range be.taskIDs {
				row, rerr := a.Store.Workspace.GetAppSectionRow(ctx, be.tableName, id)
				if rerr != nil || row == nil {
					tasks = append(tasks, map[string]interface{}{"id": id})
					continue
				}
				tasks = append(tasks, row)
			}
			if len(tasks) > 0 {
				if colTypes, cerr := a.Store.Workspace.GetTableColumnTypes(be.tableName); cerr == nil {
					headers := a.buildTableHeaders(be.tableID, colTypes, true, true)
					a.hydrateLinkedAndSingleSelect(ctx, tasks, headers)
					a.hydrateFileAttachments(ctx, tasks, headers, be.tableID)
				}
			}
			createdRows = append(createdRows, map[string]interface{}{
				"workspace_id": wsID,
				"table_id":     be.tableID,
				"tasks":        tasks,
			})
		}
	}

	return createdRows, nil
}

// GetMyAppSubmissions lists the user's own submissions of the app, newest
// first.
func (a *App) GetMyAppSubmissions(ctx context.Context, token string, user *model.User) ([]model.WorkspaceAppSession, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if _, appErr := a.enforceAccessModeAndLevel(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	sessions, err := a.Store.Workspace.GetAppSessionsBySubmitter(ctx, app.ID, user.ID, mySubmissionsLimit)
	if err != nil {
		tlog.Errorw("Failed to list the user's app submissions", "app_id", app.ID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	return sessions, nil
}

const mySubmissionsLimit = 100

// GetMyAppSubmission shows one of the user's own submissions, as far as their
// roles let them read its tables, rows and fields.
func (a *App) GetMyAppSubmission(ctx context.Context, token, sessionID string, user *model.User) (*model.SessionDetail, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if _, appErr := a.enforceAccessModeAndLevel(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	submitter, err := a.Store.Workspace.GetAppSessionSubmitter(ctx, sessionID, app.ID)
	if err != nil {
		tlog.Errorw("Failed to read who submitted an app session", "app_id", app.ID, "session_id", sessionID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	if submitter == "" || submitter != user.ID {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	sections, hidden := a.readableAppSections(*user, app)
	app.Sections = sections

	return a.buildSessionDetail(ctx, app, sessionID, a.ownRowsOnly(*user), hidden)
}

type insertedAppRow struct {
	workspaceID string
	tableID     string
	taskID      string
}

func (a *App) discardAppRows(ctx context.Context, rows []insertedAppRow) {
	for _, row := range rows {
		tableName, isSingleSelect, err := a.Store.Workspace.GetTableMeta(row.tableID)
		if err != nil {
			tlog.Errorw("Failed to discard app-submitted row", "table_id", row.tableID, "task_id", row.taskID, "error", err)
			continue
		}

		deleted := projectChange{kind: "task_deleted", workspaceID: row.workspaceID, tableID: row.tableID}
		if isSingleSelect {
			deleted.data = map[string]any{"row_id": row.taskID}
		} else {
			deleted.task = a.taskRef(row.tableID, row.taskID)
		}

		cascades := a.taskDeleteCascades(row.tableID, isSingleSelect)
		if _, err := a.Store.Workspace.DeleteTaskTx(tableName, isSingleSelect, []string{row.taskID}, cascades); err != nil {
			tlog.Errorw("Failed to discard app-submitted row", "table_id", row.tableID, "task_id", row.taskID, "error", err)
			continue
		}

		a.publishProjectChange(ctx, deleted)
	}
}

func (a *App) GetAppSessions(ctx context.Context, appID, workspaceID string, user model.User, limit, offset int, dateFrom, dateTo int64) ([]model.WorkspaceAppSession, int, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) && !a.appMemberCanViewSubmissions(ctx, appID, workspaceID, user) {
		return nil, 0, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	if _, appErr := a.getAppForWorkspace(ctx, appID, workspaceID); appErr != nil {
		return nil, 0, appErr
	}
	sessions, total, err := a.Store.Workspace.GetAppSessions(ctx, appID, limit, offset, dateFrom, dateTo)
	if err != nil {
		tlog.Errorw("Failed to retrieve app sessions", "app_id", appID, "error", err)
		return nil, 0, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}
	if sessions == nil {
		return []model.WorkspaceAppSession{}, total, nil
	}
	return sessions, total, nil
}

func (a *App) GetSessionDetail(ctx context.Context, sessionID, appID, workspaceID string, user model.User) (*model.SessionDetail, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) && !a.appMemberCanViewSubmissions(ctx, appID, workspaceID, user) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, err := a.Store.Workspace.GetApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to load app for session detail", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}
	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}
	sections, hidden := a.readableAppSections(user, app)
	app.Sections = sections

	return a.buildSessionDetail(ctx, app, sessionID, a.ownRowsOnly(user), hidden)
}

// ownRowsOnly gives, per app section, the row scope the viewer's roles set
// in the section's table, the rule Grid applies; each section is worked out
// once however many sessions are read.
func (a *App) ownRowsOnly(user model.User) func(sec model.WorkspaceAppSection) model.SQLFilter {
	known := make(map[string]model.SQLFilter)
	return func(sec model.WorkspaceAppSection) model.SQLFilter {
		scope, ok := known[sec.ID]
		if !ok {
			scope = a.assignedOnlyFilter(user, sec.WorkspaceID, sec.TableID)
			known[sec.ID] = scope
		}
		return scope
	}
}

func (a *App) inRowScope(ctx context.Context, tableName, taskID string, scope model.SQLFilter) bool {
	visible, err := a.Store.Workspace.RowsMatching(ctx, tableName, []string{taskID}, scope)
	return err == nil && visible[taskID]
}

// buildSessionDetail is GetSessionDetail's core, reusable by a caller (like
// ExportAppSessionsCSV) that already holds the permission-checked app and
// wants to build detail for many sessions without redoing the permission
// check and app load on every one.
func (a *App) buildSessionDetail(ctx context.Context, app *model.WorkspaceApp, sessionID string, ownRowsOnly func(sec model.WorkspaceAppSection) model.SQLFilter, hiddenBySection map[string]map[string]bool) (*model.SessionDetail, *model.AppError) {
	appID := app.ID
	subs, err := a.Store.Workspace.GetAppSessionSubmissions(ctx, sessionID, appID)
	if err != nil {
		tlog.Errorw("Failed to get session submissions", "session_id", sessionID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	links, err := a.Store.Workspace.GetAppSessionLinkedItems(ctx, sessionID, appID)
	if err != nil {
		tlog.Errorw("Failed to get session linked items", "session_id", sessionID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	tasksBySec := make(map[string][]string)
	for _, s := range subs {
		tasksBySec[s.SectionID] = append(tasksBySec[s.SectionID], s.TaskID)
	}

	linksBySec := make(map[string][]model.WorkspaceAppSubmissionLink)
	for _, l := range links {
		linksBySec[l.SectionID] = append(linksBySec[l.SectionID], l)
	}

	detail := &model.SessionDetail{SessionID: sessionID}

	for _, sec := range app.Sections {
		sd := model.SessionDetailSection{
			SectionID:   sec.ID,
			SectionName: sec.Name,
			SectionType: sec.SectionType,
			WorkspaceID: sec.WorkspaceID,
			TableID:     sec.TableID,
			Headers:     sec.Fields,
		}

		switch sec.SectionType {
		case "form", "repeating":
			tableName, tErr := a.Store.Workspace.GetTableName(sec.TableID)
			if tErr != nil || tableName == "" {
				break
			}
			linkedTableCache := make(map[string]string) // tableID → tableName
			own := ownRowsOnly(sec)
			for _, taskID := range tasksBySec[sec.ID] {
				if own.SQL != "" && !a.inRowScope(ctx, tableName, taskID, own) {
					continue
				}
				row, rErr := a.Store.Workspace.GetAppSectionRow(ctx, tableName, taskID)
				if rErr == nil && row != nil {
					if colTypes, cErr := a.Store.Workspace.GetTableColumnTypes(tableName); cErr == nil {
						headers := a.buildTableHeaders(sec.TableID, colTypes, true, true)
						var ssHeaders []model.WorkspaceHeaders
						for _, h := range headers {
							if h.SingleSelect {
								ssHeaders = append(ssHeaders, h)
							}
						}
						a.hydrateLinkedAndSingleSelect(ctx, []map[string]interface{}{row}, ssHeaders)
						a.hydrateFileAttachments(ctx, []map[string]interface{}{row}, headers, sec.TableID)
						a.resolveUserFields(ctx, []map[string]interface{}{row}, headers)
					}
					// Hydrate linked picker fields (stored as UUID) → {id, name}
					for _, f := range sec.Fields {
						// Same distinction as the submit path: f.SingleSelect
						// also covers a "link" field merely constrained to one
						// record (single_link), which still needs this same
						// {id, name} hydration — only a true dedicated
						// "status"/"single select" field is already hydrated
						// above via ssHeaders and must be skipped here.
						if f.FieldType == "status" || f.FieldType == "single select" {
							continue
						}
						resolveID := f.ParentTableID
						if resolveID == "" {
							resolveID = f.LinkedID
						}
						if resolveID == "" {
							continue
						}
						if _, ok := linkedTableCache[resolveID]; !ok {
							lName, _, _ := a.Store.Workspace.GetAppLinkedTableInfo(ctx, resolveID)
							linkedTableCache[resolveID] = lName
						}
						lTable := linkedTableCache[resolveID]
						if lTable == "" {
							continue
						}
						rawID, ok := row[f.HeaderName].(string)
						if !ok || rawID == "" {
							continue
						}
						linked, lErr := a.Store.Workspace.GetAppSectionRow(ctx, lTable, rawID)
						if lErr != nil || linked == nil {
							continue
						}
						id, _ := linked["id"].(string)
						name, _ := linked["name"].(string)
						if id == "" {
							continue
						}
						row[f.HeaderName] = map[string]interface{}{"id": id, "name": name}
					}
					sd.Tasks = append(sd.Tasks, row)
				}
			}

		case "list":
			if len(linksBySec[sec.ID]) > 0 {
				tableName, tErr := a.Store.Workspace.GetTableName(sec.TableID)
				if tErr == nil && tableName != "" {
					colTypes, cErr := a.Store.Workspace.GetTableColumnTypes(tableName)
					if cErr == nil {
						headers := a.buildTableHeaders(sec.TableID, colTypes, true, true)
						own := ownRowsOnly(sec)
						for _, l := range linksBySec[sec.ID] {
							if own.SQL != "" && !a.inRowScope(ctx, tableName, l.RecordID, own) {
								continue
							}
							row, rErr := a.Store.Workspace.GetAppSectionRow(ctx, tableName, l.RecordID)
							if rErr == nil && row != nil {
								a.hydrateLinkedAndSingleSelect(ctx, []map[string]interface{}{row}, headers)
								a.hydrateFileAttachments(ctx, []map[string]interface{}{row}, headers, sec.TableID)
								a.resolveUserFields(ctx, []map[string]interface{}{row}, headers)
								sd.Tasks = append(sd.Tasks, row)
							}
						}
					}
				}
			}
		}

		stripHiddenValues(sd.Tasks, hiddenBySection[sec.ID])
		detail.Sections = append(detail.Sections, sd)
	}

	return detail, nil
}

// csvCellText renders a session-detail field value for a CSV cell. Linked
// fields come back as a {"id", "name"} map, or a slice of them for a
// multi-select, rather than a plain scalar — reduce those to the display
// name(s) instead of falling through to Go's default map/slice formatting.
func csvCellText(v interface{}) string {
	switch val := v.(type) {
	case map[string]interface{}:
		if name, ok := val["name"].(string); ok {
			return name
		}
	case []interface{}:
		names := make([]string, 0, len(val))
		for _, item := range val {
			names = append(names, csvCellText(item))
		}
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%v", v)
}

func (a *App) ExportAppSessionsCSV(ctx context.Context, appID, workspaceID string, user model.User) ([]byte, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) && !a.appMemberCanViewSubmissions(ctx, appID, workspaceID, user) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, err := a.Store.Workspace.GetApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to load app for CSV export", "app_id", appID, "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}
	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}
	sections, hidden := a.readableAppSections(user, app)
	app.Sections = sections
	ownRows := a.ownRowsOnly(user)

	sessions, err2 := a.Store.Workspace.GetAllAppSessions(ctx, appID)
	if err2 != nil {
		tlog.Errorw("Failed to retrieve app sessions for CSV export", "app_id", appID, "error", err2)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	type colDef struct{ section, field string }
	var colDefs []colDef
	for _, sec := range app.Sections {
		for _, f := range sec.Fields {
			if f.Visible {
				colDefs = append(colDefs, colDef{section: sec.Name, field: f.Label})
			}
		}
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	header := []string{"Session ID", "Submitted At", "Submitter"}
	for _, c := range colDefs {
		header = append(header, c.section+": "+c.field)
	}
	_ = w.Write(header)

	for _, s := range sessions {
		// buildSessionDetail, not GetSessionDetail: the permission check and
		// app load already happened once above, not once per session.
		detail, appErr := a.buildSessionDetail(ctx, app, s.ID, ownRows, hidden)
		if appErr != nil {
			continue
		}

		submitter := ""
		var info map[string]interface{}
		if json.Unmarshal([]byte(s.SubmitterInfo), &info) == nil {
			name, _ := info["name"].(string)
			last, _ := info["lastname"].(string)
			submitter = name + " " + last
		}

		// "form" sections have exactly one task, so their values repeat on
		// every expanded row below; "repeating"/"list" sections can have
		// many, so each becomes its own row instead of collapsing to the
		// last task's values.
		singleVals := map[string]string{}
		multiRowVals := make([][]map[string]string, 0)
		rowCount := 1
		for _, sec := range detail.Sections {
			if sec.SectionType != "repeating" && sec.SectionType != "list" {
				for _, task := range sec.Tasks {
					for _, f := range sec.Headers {
						if !f.Visible {
							continue
						}
						if v, ok := task[f.HeaderName]; ok && v != nil {
							singleVals[sec.SectionName+":"+f.Label] = csvCellText(v)
						}
					}
				}
				continue
			}
			var perTaskVals []map[string]string
			for _, task := range sec.Tasks {
				vals := map[string]string{}
				for _, f := range sec.Headers {
					if !f.Visible {
						continue
					}
					if v, ok := task[f.HeaderName]; ok && v != nil {
						vals[sec.SectionName+":"+f.Label] = csvCellText(v)
					}
				}
				perTaskVals = append(perTaskVals, vals)
			}
			if len(perTaskVals) > rowCount {
				rowCount = len(perTaskVals)
			}
			multiRowVals = append(multiRowVals, perTaskVals)
		}

		for i := 0; i < rowCount; i++ {
			row := []string{s.ID, fmt.Sprintf("%d", s.SubmittedAt), submitter}
			for _, c := range colDefs {
				key := c.section + ":" + c.field
				if v, ok := singleVals[key]; ok {
					row = append(row, v)
					continue
				}
				val := ""
				for _, perTaskVals := range multiRowVals {
					if i < len(perTaskVals) {
						if v, ok := perTaskVals[i][key]; ok {
							val = v
							break
						}
					}
				}
				row = append(row, val)
			}
			_ = w.Write(row)
		}
	}

	w.Flush()
	return buf.Bytes(), nil
}

func (a *App) UploadPublicAppFiles(ctx context.Context, token string, r *http.Request, user *model.User) ([]model.ProjectFileMetadata, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := a.enforceAccessMode(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	backendSubDir := app.WorkspaceID + "/apps/" + app.ID + "/pending"
	localDir := filepath.Join("data", "projects", app.WorkspaceID, "apps", app.ID, "pending")
	return a.savePendingUpload(ctx, backendSubDir, localDir, files)
}

func (a *App) GetRoleAppPermissions(user model.User, workspaceID, roleID string) ([]model.AppPermission, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	perms, err := a.Store.Workspace.GetAppPermissionsForRole(roleID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get app permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return nil, model.NewAppError("workspace.app_permissions_retrieval_failed", http.StatusInternalServerError)
	}

	return perms, nil
}

func (a *App) UpdateRoleAppPermissions(ctx context.Context, user model.User, workspaceID, roleID string, perms []model.AppPermission) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectRoleEdit(user, workspaceID, roleID); appErr != nil {
		return appErr
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	apps, err := a.Store.Workspace.GetAppsByWorkspace(ctx, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to list apps for role app permissions", "workspace_id", workspaceID, "error", err)
		return model.NewAppError("workspace.app_permissions_update_failed", http.StatusInternalServerError)
	}

	inWorkspace := make(map[string]bool, len(apps))
	for _, app := range apps {
		inWorkspace[app.ID] = true
	}

	for _, p := range perms {
		if !inWorkspace[p.AppID] || !validAppAction(p.Action) || p.Level < 0 || p.Level > model.MaxAppPermLevel {
			return model.NewAppError("workspace.app_permissions_invalid", http.StatusBadRequest)
		}
	}

	if err := a.Store.Workspace.UpdateAppPermissionsForRole(roleID, workspaceID, perms); err != nil {
		tlog.Errorw("Failed to set app permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return model.NewAppError("workspace.app_permissions_update_failed", http.StatusInternalServerError)
	}

	return nil
}

func validAppAction(action string) bool {
	switch action {
	case model.AppActionView, model.AppActionHidden, model.AppActionViewSubmissions:
		return true
	}

	return false
}

// GetWorkspaceAppsForRoleEditor lists every app in the workspace, unfiltered
// by the caller's own access, so a role editor can grant any of them.
func (a *App) GetWorkspaceAppsForRoleEditor(ctx context.Context, workspaceID string, user model.User) ([]model.WorkspaceApp, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	apps, err := a.Store.Workspace.GetAppsByWorkspace(ctx, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to list apps for role editor", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	result := make([]model.WorkspaceApp, 0, len(apps))
	for _, app := range apps {
		result = append(result, model.WorkspaceApp{ID: app.ID, WorkspaceID: app.WorkspaceID, Name: app.Name, AccessMode: app.AccessMode})
	}

	return result, nil
}
