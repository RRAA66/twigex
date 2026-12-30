// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"regexp"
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

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	if appErr := a.checkAppSectionTables(ctx, user, req.Sections); appErr != nil {
		return nil, appErr
	}

	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, model.NewAppError("workspace.app_name_required", http.StatusBadRequest)
	}

	if appErr := checkAppLook(req); appErr != nil {
		return nil, appErr
	}

	if appErr := a.checkAppSectionNames(ctx, req.Sections, nil); appErr != nil {
		return nil, appErr
	}

	// Its images are set through their own calls, once the app exists.
	req.CoverImage, req.Logo = "", ""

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
	a.convertSavedAppLines(ctx, req.ID, user)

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

		if !ok || !a.ProjectWorkspaceHasPermission(user, sec.WorkspaceID, model.PermissionViewGrid) || !a.canReadTable(ctx, user, sec.WorkspaceID, sec.TableID) {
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

	if appErr := a.enforceAppAccess(ctx, app, &user); appErr != nil {
		return nil, appErr
	}

	applyTableRules(app)

	if a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp) {
		app.Sections = a.filterAppSectionsByTableVisibility(user, app.Sections)
		return app, nil
	}

	// Without the right to change the app, it is only what filling it in
	// needs, as its link gives it.
	app.Sections, app.AccessIncomplete = a.sectionsForUser(ctx, &user, app, app.Sections)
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

	access, appErr := a.appAccess(ctx, user, workspaceID)
	if appErr != nil {
		return nil, appErr
	}

	// Membership and grid access of the apps' own workspace were checked
	// above.
	filter := a.newAppSectionFilter(user)
	filter.usable[workspaceID] = true

	canUpdate := a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp)

	visible := make([]model.WorkspaceApp, 0, len(apps))
	for _, app := range apps {
		if access.AppVisible(app.ID) {
			app.Sections = filter.sections(app.Sections)
			if !canUpdate {
				for i, s := range app.Sections {
					s.WorkspaceID = cmp.Or(s.WorkspaceID, app.WorkspaceID)
					app.Sections[i].Fields = a.fieldsForUser(ctx, user, s)
				}
			}
			visible = append(visible, app)
		}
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
			s.Fields = a.fieldsForUser(ctx, *user, s)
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

func (a *App) fieldsForUser(ctx context.Context, user model.User, s model.WorkspaceAppSection) []model.WorkspaceAppSectionField {
	fields := usableSectionFields(slices.Clone(s.Fields), a.restrictedFieldsFor(user, s.WorkspaceID, s.TableID))
	s.Fields = fields
	unseen := a.unseenLinkFields(ctx, user, s)

	return slices.DeleteFunc(fields, func(f model.WorkspaceAppSectionField) bool { return unseen[f.HeaderName] })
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

// withFetchedFields adds to restricted, read-only, the fields a fetch rule
// of the table copies from the record a link picks: the server copies them,
// as it does for a field the role keeps read-only.
func withFetchedFields(restricted map[string]string, fields []model.WorkspaceAppSectionField) map[string]string {
	merged := maps.Clone(restricted)
	for _, f := range fields {
		if f.FetchFromField == "" || f.FetchFromCol == "" {
			continue
		}

		if _, limited := merged[f.HeaderName]; limited {
			continue
		}

		if merged == nil {
			merged = map[string]string{}
		}

		merged[f.HeaderName] = model.FieldAccessReadOnly
	}

	return merged
}

// unseenLinkFields are the section's link fields to a table the user does
// not see in Grid: the app neither shows them nor takes them from the user.
func (a *App) unseenLinkFields(ctx context.Context, user model.User, s model.WorkspaceAppSection) map[string]bool {
	unseen := map[string]bool{}
	for _, f := range s.Fields {
		if !isAppLinkField(f) || f.ParentTableID == "" {
			continue
		}

		if !a.canReadTable(ctx, user, s.WorkspaceID, f.ParentTableID) {
			unseen[f.HeaderName] = true
		}
	}

	return unseen
}

// A link field writes through its junction table; status and single-select
// fields are plain columns.
func isAppLinkField(f model.WorkspaceAppSectionField) bool {
	return f.LinkedID != "" && f.FieldType != "status" && f.FieldType != "single select"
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

// Unlike the app page, a table the user may only add to stays out: adding
// to a table is not reading it.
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

var appAccentColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// checkAppLook refuses an accent that is not a colour and a field default the
// app page does not know.
func checkAppLook(app model.WorkspaceApp) *model.AppError {
	if app.AccentColor != "" && !appAccentColor.MatchString(app.AccentColor) {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	for _, s := range app.Sections {
		for _, f := range s.Fields {
			if f.DefaultValue != "" && f.DefaultValue != model.AppFieldDefaultToday {
				return model.NewAppError("request.invalid", http.StatusBadRequest)
			}
		}
	}

	return nil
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

	if appErr := a.enforceAppAccess(ctx, current, &user); appErr != nil {
		return nil, appErr
	}

	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, model.NewAppError("workspace.app_name_required", http.StatusBadRequest)
	}

	if appErr := checkAppLook(req); appErr != nil {
		return nil, appErr
	}

	if appErr := a.checkAppSectionNames(ctx, req.Sections, current.Sections); appErr != nil {
		return nil, appErr
	}

	if req.AccentColor == "" {
		req.AccentColor = current.AccentColor
	}

	req.CoverImage, req.CoverPosition, req.Logo = current.CoverImage, current.CoverPosition, current.Logo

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

	a.convertSavedAppLines(ctx, appID, user)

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

	app, appErr := a.getAppForWorkspace(ctx, appID, workspaceID)
	if appErr != nil {
		return appErr
	}

	if appErr := a.enforceAppAccess(ctx, app, &user); appErr != nil {
		return appErr
	}

	images := a.appImages(app)

	deleted, err := a.Store.Workspace.DeleteApp(ctx, appID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to delete workspace app", "app_id", appID, "workspace_id", workspaceID, "error", err)
		return model.NewAppError("workspace.app_delete_failed", http.StatusInternalServerError)
	}

	if !deleted {
		return model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	a.removePendingAppFiles(ctx, appID)

	for _, image := range images {
		if err := a.Store.Workspace.SetAppImage(ctx, appID, strings.TrimPrefix(image.FieldID, "app_"), nil, image.ID); err != nil {
			tlog.Warnw("Failed to remove a deleted app's image", "app_id", appID, "file_id", image.ID, "error", err)
		}

		a.removeFormImageFile(ctx, image)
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

			table.Headers = withoutHiddenLinkedNames(withoutHiddenHeaders(table.Headers, hidden[i]), func(tableID string) map[string]bool {
				return a.hiddenFieldsFor(user, workspaceID, tableID)
			})
			result[i] = table
		}(i, rt)
	}

	wg.Wait()
	return result, nil
}

// Who may use an app is set on workspace roles.
func (a *App) enforceAppAccess(ctx context.Context, app *model.WorkspaceApp, user *model.User) *model.AppError {
	if user == nil {
		return model.NewAppError("workspace.forbidden", http.StatusUnauthorized)
	}

	if !a.IsWorkspaceMemberOrGroupMember(app.WorkspaceID, user.ID) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	access, appErr := a.appAccess(ctx, *user, app.WorkspaceID)
	if appErr != nil {
		return appErr
	}

	if !access.AppVisible(app.ID) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return nil
}

// App entries are read only here, so table checks elsewhere don't pay for
// the extra query.
func (a *App) appAccess(ctx context.Context, user model.User, workspaceID string) (interfaces.WorkspaceAccess, *model.AppError) {
	return a.appAccessFromInput(ctx, a.buildAccessInput(user, workspaceID), workspaceID)
}

func (a *App) appAccessFromInput(ctx context.Context, in interfaces.AccessInput, workspaceID string) (interfaces.WorkspaceAccess, *model.AppError) {
	roleIDs := make([]string, 0, len(in.Roles))
	for _, r := range in.Roles {
		roleIDs = append(roleIDs, r.ID)
	}

	perms, err := a.Store.Workspace.GetAppPermissionsForRoles(ctx, roleIDs, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to read app permissions", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.app_access_failed", http.StatusInternalServerError)
	}

	in.AppPerms = perms
	return a.resolveAccess(in), nil
}

// appSubmissions is what a viewer reads of an app's submissions: the
// sections whose table they see in Grid, without the fields their roles hide,
// and the rows Grid shows them.
type appSubmissions struct {
	app    *model.WorkspaceApp
	hidden map[string]map[string]bool
	rows   func(sec model.WorkspaceAppSection) model.SQLFilter
	// The sections the sessions are listed through, nil when the viewer sees
	// every row of every section.
	visible []model.AppSessionScope
}

// loadAppSubmissions lets in whoever may open the app and edits apps or sees
// one of its tables in Grid, as forms do. Someone who may only add to the
// app's tables sees only their own submissions, on the app page.
func (a *App) loadAppSubmissions(ctx context.Context, appID, workspaceID string, user model.User) (*appSubmissions, *model.AppError) {
	editor := a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateApp)
	if !editor && !a.canUseAppWorkspace(user, workspaceID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	app, appErr := a.getAppForWorkspace(ctx, appID, workspaceID)
	if appErr != nil {
		return nil, appErr
	}

	if appErr = a.enforceAppAccess(ctx, app, &user); appErr != nil {
		return nil, appErr
	}

	sections, hidden := a.readableAppSections(user, app)
	if !editor && len(sections) == 0 {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	view := &appSubmissions{app: app, hidden: hidden, rows: a.ownRowsOnly(user)}

	limited := len(sections) < len(app.Sections)
	for _, sec := range sections {
		limited = limited || view.rows(sec).SQL != ""
	}

	app.Sections = sections
	if !limited {
		return view, nil
	}

	view.visible = make([]model.AppSessionScope, 0, len(sections))
	for _, sec := range sections {
		tableName, err := a.Store.Workspace.GetTableName(sec.TableID)
		if err != nil {
			tlog.Errorw("Failed to get the table of an app section", "section_id", sec.ID, "table_id", sec.TableID, "error", err)
			return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
		}

		view.visible = append(view.visible, model.AppSessionScope{
			SectionID: sec.ID,
			TableName: tableName,
			Rows:      view.rows(sec),
			Picked:    sec.SectionType == "list",
		})
	}

	return view, nil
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

	applyTableRules(app)

	return app, nil
}

func (a *App) resolveUserFields(items []map[string]interface{}, headers []model.WorkspaceHeaders) {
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
	// A guest is refused before the token is looked up, so the answer does
	// not tell whether it exists.
	if user == nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusUnauthorized)
	}

	app, err := a.Store.Workspace.GetAppByToken(ctx, token)
	if err != nil {
		tlog.Errorw("Failed to retrieve public app", "error", err)
		return nil, model.NewAppError("workspace.app_retrieval_failed", http.StatusInternalServerError)
	}

	if app == nil {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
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

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	app.Sections, app.AccessIncomplete = a.sectionsForUser(ctx, user, app, app.Sections)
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

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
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

	// The search reads only name, so a list that does not show it is not
	// searched: the totals would spell it out.
	if !slices.Contains(fieldNames, "name") {
		search = ""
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

	if err := a.withViewerCalculatedColumns(ctx, *user, section.WorkspaceID, section.TableID, tableName, rows); err != nil {
		tlog.Errorw("Failed to work out list section rows", "table", tableName, "error", err)
		return nil, model.NewAppError("workspace.app_submit_failed", http.StatusInternalServerError)
	}

	if len(rows) > 0 {
		if colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName); err == nil {
			headers := a.buildTableHeaders(section.TableID, colTypes, true, true)
			a.hydrateLinkedAndSingleSelect(ctx, rows, headers)
			a.restrictLinkedItems(ctx, rows, headers, *user, section.WorkspaceID)
			a.resolveUserFields(rows, headers)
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

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
		return nil, appErr
	}
	// linkedTableID must be referenced by a field in a section the user can
	// access, and only that section's fetch-from columns are added to the items.
	workspaceID := ""
	var extraCols []string
	var picks []pickField
	sections, _ := a.sectionsForUser(ctx, user, app, app.Sections)
	for _, s := range sections {
		for _, f := range s.Fields {
			if f.Visible && (f.LinkedID == linkedTableID || f.ParentTableID == linkedTableID) {
				workspaceID = s.WorkspaceID
				picks = append(picks, pickField{s.TableID, f.HeaderName})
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
		scope = a.pickScope(*user, workspaceID, linkedTableID, picks)
	}

	items, total, err := a.Store.Workspace.GetAppLinkedTableRows(ctx, tableName, singleSelect, search, page, limit, extraCols, scope)
	if err != nil {
		tlog.Errorw("Failed to retrieve linked table rows for app", "table", tableName, "error", err)
		return nil, model.NewAppError("workspace.app_linked_failed", http.StatusInternalServerError)
	}

	if items == nil {
		items = []map[string]interface{}{}
	}

	if !singleSelect {
		if err := a.withViewerCalculatedColumns(ctx, *user, workspaceID, linkedTableID, tableName, items); err != nil {
			tlog.Errorw("Failed to work out linked table rows for app", "table", tableName, "error", err)
			return nil, model.NewAppError("workspace.app_linked_failed", http.StatusInternalServerError)
		}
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

// toFloatValue is formulaNumber with 0 for what does not read as a number,
// as toNumber(v) || 0 is in the browser.
func toFloatValue(v interface{}) float64 {
	n, ok := formulaNumber(v)
	if !ok {
		return 0
	}

	return n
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

func (a *App) GetMyAppSubmissions(ctx context.Context, token string, user *model.User) ([]model.WorkspaceAppSession, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	alive, appErr := a.mainRowScope(app)
	if appErr != nil {
		return nil, appErr
	}

	sessions, err := a.Store.Workspace.GetAppSessionsBySubmitter(ctx, app.ID, user.ID, mySubmissionsLimit, alive)
	if err != nil {
		tlog.Errorw("Failed to list the user's app submissions", "app_id", app.ID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	if err := a.mySubmissionsReader(ctx, *user, app).titleSessions(ctx, sessions); err != nil {
		tlog.Errorw("Failed to name the user's app submissions", "app_id", app.ID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	return sessions, nil
}

const mySubmissionsLimit = 100

// mainRowScope matches a session by its main record, the row of the app's
// first form section, so a submission whose row was deleted is no longer the
// user's to list or open. Nil, matching every session, when the app has no
// form section.
func (a *App) mainRowScope(app *model.WorkspaceApp) ([]model.AppSessionScope, *model.AppError) {
	i := slices.IndexFunc(app.Sections, func(s model.WorkspaceAppSection) bool { return s.SectionType == "form" })
	if i < 0 {
		return nil, nil
	}

	main := app.Sections[i]
	tableName, err := a.Store.Workspace.GetTableName(main.TableID)
	if err != nil {
		tlog.Errorw("Failed to get the table of an app's main section", "section_id", main.ID, "table_id", main.TableID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	return []model.AppSessionScope{{SectionID: main.ID, TableName: tableName}}, nil
}

func (a *App) GetMyAppSubmission(ctx context.Context, token, sessionID string, user *model.User) (*model.SessionDetail, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	app, appErr := a.loadPublicApp(ctx, token, user)
	if appErr != nil {
		return nil, appErr
	}

	if appErr := a.enforceAppAccess(ctx, app, user); appErr != nil {
		return nil, appErr
	}

	alive, appErr := a.mainRowScope(app)
	if appErr != nil {
		return nil, appErr
	}

	submitter, err := a.Store.Workspace.GetAppSessionSubmitter(ctx, sessionID, app.ID, alive)
	if err != nil {
		tlog.Errorw("Failed to read who submitted an app session", "app_id", app.ID, "session_id", sessionID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	if submitter == "" || submitter != user.ID {
		return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
	}

	r := a.mySubmissionsReader(ctx, *user, app)

	return a.buildSessionDetail(ctx, *user, r.app, sessionID, r.scope, r.hidden, true)
}

// mySubmissionsReader reads the user's own submissions: the sections they
// may read, and what they sent to a table they may only add to, which is
// still theirs to see: its rows of their sessions, without the fields their
// role hides.
func (a *App) mySubmissionsReader(ctx context.Context, user model.User, app *model.WorkspaceApp) *appSessionReader {
	sections, hidden := a.readableAppSections(user, app)

	readable := make(map[string]model.WorkspaceAppSection, len(sections))
	for _, sec := range sections {
		readable[sec.ID] = sec
	}

	shown := make([]model.WorkspaceAppSection, 0, len(app.Sections))
	sentOnly := map[string]bool{}
	for _, sec := range sectionsWithWorkspace(app, app.Sections) {
		if r, ok := readable[sec.ID]; ok {
			shown = append(shown, r)
			continue
		}

		if sec.SectionType == "list" || !sec.AllowCreate || !a.canCreateInAppSection(ctx, user, sec.WorkspaceID, sec.TableID) {
			continue
		}

		hidden[sec.ID] = a.hiddenFieldsFor(user, sec.WorkspaceID, sec.TableID)
		sec.Fields = slices.DeleteFunc(slices.Clone(sec.Fields), func(f model.WorkspaceAppSectionField) bool { return hidden[sec.ID][f.HeaderName] })
		sentOnly[sec.ID] = true
		shown = append(shown, sec)
	}

	app.Sections = shown
	rows := a.ownRowsOnly(user)

	return a.newAppSessionReader(user, app, func(sec model.WorkspaceAppSection) model.SQLFilter {
		if sentOnly[sec.ID] {
			return model.SQLFilter{}
		}

		return rows(sec)
	}, hidden, time.UTC)
}

func (a *App) GetAppSessions(ctx context.Context, appID, workspaceID string, user model.User, limit, offset int, dateFrom, dateTo int64) ([]model.WorkspaceAppSession, int, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	view, appErr := a.loadAppSubmissions(ctx, appID, workspaceID, user)
	if appErr != nil {
		return nil, 0, appErr
	}

	sessions, total, err := a.Store.Workspace.GetAppSessions(ctx, appID, limit, offset, dateFrom, dateTo, view.visible)
	if err != nil {
		tlog.Errorw("Failed to retrieve app sessions", "app_id", appID, "error", err)
		return nil, 0, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	if sessions == nil {
		return []model.WorkspaceAppSession{}, total, nil
	}

	if err := a.newAppSessionReader(user, view.app, view.rows, view.hidden, time.UTC).titleSessions(ctx, sessions); err != nil {
		tlog.Errorw("Failed to name app sessions", "app_id", appID, "error", err)
		return nil, 0, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	return sessions, total, nil
}

func (a *App) GetSessionDetail(ctx context.Context, sessionID, appID, workspaceID string, user model.User) (*model.SessionDetail, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	view, appErr := a.loadAppSubmissions(ctx, appID, workspaceID, user)
	if appErr != nil {
		return nil, appErr
	}

	if view.visible != nil {
		seen, err := a.Store.Workspace.IsAppSessionVisible(ctx, sessionID, appID, view.visible)
		if err != nil {
			tlog.Errorw("Failed to check an app session is visible", "app_id", appID, "session_id", sessionID, "error", err)
			return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
		}

		if !seen {
			return nil, model.NewAppError("workspace.app_not_found", http.StatusNotFound)
		}
	}

	return a.buildSessionDetail(ctx, user, view.app, sessionID, view.rows, view.hidden, false)
}

// Grid's row scope per app section, worked out once however many sessions
// are read.
func (a *App) ownRowsOnly(user model.User) func(sec model.WorkspaceAppSection) model.SQLFilter {
	known := make(map[string]model.SQLFilter)
	return func(sec model.WorkspaceAppSection) model.SQLFilter {
		scope, ok := known[sec.ID]
		if !ok {
			scope = a.rowScope(user, sec.WorkspaceID, sec.TableID)
			known[sec.ID] = scope
		}

		return scope
	}
}

// buildSessionDetail reads one session; with appShown, only the fields the
// app's fill page shows are listed and sent, as the user's own submissions
// show them.
func (a *App) buildSessionDetail(ctx context.Context, user model.User, app *model.WorkspaceApp, sessionID string, ownRowsOnly func(sec model.WorkspaceAppSection) model.SQLFilter, hiddenBySection map[string]map[string]bool, appShown bool) (*model.SessionDetail, *model.AppError) {
	loc, err := time.LoadLocation(a.resolveUserTimezone(user.ID))
	if err != nil {
		loc = time.UTC
	}

	r := a.newAppSessionReader(user, app, ownRowsOnly, hiddenBySection, loc)
	r.appShown = appShown
	ids, err := r.rowIDs(ctx, []string{sessionID})
	if err != nil {
		tlog.Errorw("Failed to get session rows", "session_id", sessionID, "error", err)
		return nil, model.NewAppError("workspace.app_list_failed", http.StatusInternalServerError)
	}

	return r.details(ctx, []string{sessionID}, ids)[sessionID], nil
}

// appSessionReader reads sessions of an app, one or a page of them, as Grid
// shows their rows to the user: only rows in their scope, with the linked
// records they may not see sent without names, calculations worked out from
// the row as it is now, in loc, and the fields their role hides left out.
// Each section's rows are read once for all the sessions.
type appSessionReader struct {
	a        *App
	user     model.User
	app      *model.WorkspaceApp
	scope    func(sec model.WorkspaceAppSection) model.SQLFilter
	hidden   map[string]map[string]bool
	appShown bool
	loc      *time.Location
	now      time.Time
	tables   map[string]*appSectionTable
	masters  map[string]map[string]string
}

// appSectionTable is a section's table, looked up once per reader; headers
// is nil when its columns could not be read.
type appSectionTable struct {
	name    string
	headers []model.WorkspaceHeaders
	calcs   []appSectionCalc
}

type appSectionCalc struct {
	field   string
	formula *model.FormulaSpec
}

// appSessionRowIDs are the ids of the rows sessions added and of the records
// they picked, by session and section, each in the order sent.
type appSessionRowIDs struct {
	added, picked map[string]map[string][]string
}

func (ids *appSessionRowIDs) of(sessionID, sectionID string) []string {
	return append(slices.Clone(ids.added[sessionID][sectionID]), ids.picked[sessionID][sectionID]...)
}

func (a *App) newAppSessionReader(user model.User, app *model.WorkspaceApp, scope func(sec model.WorkspaceAppSection) model.SQLFilter, hidden map[string]map[string]bool, loc *time.Location) *appSessionReader {
	return &appSessionReader{a: a, user: user, app: app, scope: scope, hidden: hidden, loc: loc, now: time.Now(), tables: map[string]*appSectionTable{}}
}

func (r *appSessionReader) rowIDs(ctx context.Context, sessionIDs []string) (*appSessionRowIDs, error) {
	subs, err := r.a.Store.Workspace.GetAppSessionsSubmissions(ctx, r.app.ID, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("read submissions: %w", err)
	}

	links, err := r.a.Store.Workspace.GetAppSessionsLinkedItems(ctx, r.app.ID, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("read linked items: %w", err)
	}

	ids := &appSessionRowIDs{added: map[string]map[string][]string{}, picked: map[string]map[string][]string{}}
	add := func(into map[string]map[string][]string, sessionID, sectionID, rowID string) {
		if into[sessionID] == nil {
			into[sessionID] = map[string][]string{}
		}

		into[sessionID][sectionID] = append(into[sessionID][sectionID], rowID)
	}

	for _, s := range subs {
		add(ids.added, s.SessionID, s.SectionID, s.TaskID)
	}

	for _, l := range links {
		add(ids.picked, l.SessionID, l.SectionID, l.RecordID)
	}

	return ids, nil
}

// titleSessions names each session after its main record, the row of the
// app's first form section, by that row's Name as the reader shows it: none
// when the user may not see the row or its Name.
func (r *appSessionReader) titleSessions(ctx context.Context, sessions []model.WorkspaceAppSession) error {
	i := slices.IndexFunc(r.app.Sections, func(s model.WorkspaceAppSection) bool { return s.SectionType == "form" })
	if i < 0 || len(sessions) == 0 {
		return nil
	}

	main := r.app.Sections[i]
	sessionIDs := make([]string, len(sessions))
	for j, s := range sessions {
		sessionIDs[j] = s.ID
	}

	ids, err := r.rowIDs(ctx, sessionIDs)
	if err != nil {
		return err
	}

	var first []string
	for _, id := range sessionIDs {
		if added := ids.added[id][main.ID]; len(added) > 0 {
			first = append(first, added[0])
		}
	}

	rows := r.sectionRows(ctx, main, first)
	for j, id := range sessionIDs {
		if added := ids.added[id][main.ID]; len(added) > 0 {
			sessions[j].Title, _ = rows[added[0]]["name"].(string)
		}
	}

	return nil
}

func (r *appSessionReader) details(ctx context.Context, sessionIDs []string, ids *appSessionRowIDs) map[string]*model.SessionDetail {
	details := make(map[string]*model.SessionDetail, len(sessionIDs))
	for _, id := range sessionIDs {
		details[id] = &model.SessionDetail{SessionID: id}
	}

	for _, sec := range r.app.Sections {
		var all []string
		for _, id := range sessionIDs {
			all = append(all, ids.of(id, sec.ID)...)
		}

		rows := r.sectionRows(ctx, sec, all)
		headers := submissionFields(sec)
		if r.appShown {
			headers = appShownFields(sec)
			keepOnlyFields(rows, headers)
		}

		for _, id := range sessionIDs {
			sd := model.SessionDetailSection{
				SectionID:   sec.ID,
				SectionName: sec.Name,
				SectionType: sec.SectionType,
				WorkspaceID: sec.WorkspaceID,
				TableID:     sec.TableID,
				Headers:     headers,
			}

			for _, rowID := range ids.of(id, sec.ID) {
				if row, ok := rows[rowID]; ok {
					sd.Tasks = append(sd.Tasks, row)
				}
			}

			details[id].Sections = append(details[id].Sections, sd)
		}
	}

	return details
}

// submissionFields are a section's fields as its submissions show them: a
// field the app works out or fills in, a calculation, a section's total or a
// value fetched from a picked record, shows even when the fill page hides it,
// as it holds the record's figures.
func submissionFields(sec model.WorkspaceAppSection) []model.WorkspaceAppSectionField {
	totals := make(map[string]bool, len(sec.AggregationRules))
	for _, rule := range sec.AggregationRules {
		totals[rule.TargetField] = true
	}

	fields := slices.Clone(sec.Fields)
	for i, f := range fields {
		if f.FieldType == "calculations" || totals[f.HeaderName] || f.FetchFromField != "" {
			fields[i].Visible = true
		}
	}

	return fields
}

// appShownFields are the fields the app's fill page shows: those the builder
// shows, and a section's totals, which its repeating section's footer shows.
func appShownFields(sec model.WorkspaceAppSection) []model.WorkspaceAppSectionField {
	totals := make(map[string]bool, len(sec.AggregationRules))
	for _, rule := range sec.AggregationRules {
		totals[rule.TargetField] = true
	}

	var fields []model.WorkspaceAppSectionField
	for _, f := range sec.Fields {
		if f.Visible || totals[f.HeaderName] {
			f.Visible = true
			fields = append(fields, f)
		}
	}

	return fields
}

func keepOnlyFields(rows map[string]map[string]interface{}, fields []model.WorkspaceAppSectionField) {
	keep := map[string]bool{"id": true}
	for _, f := range fields {
		keep[f.HeaderName] = true
	}

	for _, row := range rows {
		maps.DeleteFunc(row, func(k string, _ interface{}) bool { return !keep[k] })
	}
}

func (r *appSessionReader) table(sec model.WorkspaceAppSection) *appSectionTable {
	if t, ok := r.tables[sec.ID]; ok {
		return t
	}

	var t *appSectionTable
	if name, err := r.a.Store.Workspace.GetTableName(sec.TableID); err == nil && name != "" {
		t = &appSectionTable{name: name}
		if colTypes, err := r.a.Store.Workspace.GetTableColumnTypes(name); err == nil {
			t.headers = r.a.buildTableHeaders(sec.TableID, colTypes, true, true)
		}

		for _, f := range sec.Fields {
			if f.FieldType != "calculations" || f.Formula == nil {
				continue
			}

			var spec model.FormulaSpec
			if raw, err := json.Marshal(f.Formula); err == nil && json.Unmarshal(raw, &spec) == nil && spec.IsValid() {
				t.calcs = append(t.calcs, appSectionCalc{field: f.HeaderName, formula: &spec})
			}
		}
	}

	r.tables[sec.ID] = t
	return t
}

// calculate works a section's calculations out from each row as Grid and
// the forms export do, so a row edited since it was sent shows them as they
// are now. The values stored when it was sent are not read. Rollups and
// lookups are read from the linked rows as the user sees them, first, as
// calculations may read them.
func (r *appSessionReader) calculate(ctx context.Context, sec model.WorkspaceAppSection, t *appSectionTable, rows []map[string]interface{}) {
	if len(t.calcs) == 0 {
		return
	}

	var rollups []tableRollup
	for _, c := range t.calcs {
		if spec, ok := c.formula.Rollup(); ok {
			rollups = append(rollups, tableRollup{name: c.field, spec: spec})
		}
	}

	if len(rollups) > 0 {
		r.a.fillRollups(r.a.withRollupViewer(ctx, r.user, sec.WorkspaceID), sec.TableID, rollups, rows)
	}

	for _, row := range rows {
		values := calculationRow(row)
		for _, c := range t.calcs {
			if c.formula.Type == model.FormulaRollup {
				continue
			}

			if v := formCalculation(c.formula, values, r.loc, r.now); v != "" {
				row[c.field] = v
			} else {
				row[c.field] = nil
			}
		}
	}
}

// sectionRows reads a section's rows by id, those the user may see.
func (r *appSessionReader) sectionRows(ctx context.Context, sec model.WorkspaceAppSection, rowIDs []string) map[string]map[string]interface{} {
	if len(rowIDs) == 0 {
		return nil
	}

	t := r.table(sec)
	if t == nil {
		return nil
	}

	ids := slices.Compact(slices.Sorted(slices.Values(rowIDs)))
	if scope := r.scope(sec); scope.SQL != "" {
		seen, err := r.a.Store.Workspace.RowsMatching(ctx, t.name, ids, scope)
		if err != nil {
			return nil
		}

		ids = slices.DeleteFunc(ids, func(id string) bool { return !seen[id] })
	}

	byID, err := r.a.Store.Workspace.GetAppSectionRows(ctx, t.name, ids)
	if err != nil || len(byID) == 0 {
		return nil
	}

	rows := slices.Collect(maps.Values(byID))
	if t.headers != nil {
		r.a.withCalculatedValues(r.a.withRollupViewer(ctx, r.user, sec.WorkspaceID), sec.TableID, t.headers, rows)
		r.a.hydrateLinkedAndSingleSelect(ctx, rows, t.headers)
		r.a.restrictLinkedItems(ctx, rows, t.headers, r.user, sec.WorkspaceID)
	}

	r.calculate(ctx, sec, t, rows)
	if t.headers != nil {
		r.a.hydrateFileAttachments(ctx, rows, t.headers, sec.TableID)
		r.a.resolveUserFields(rows, t.headers)
	}

	r.nameMasterLinks(ctx, sec, rows)
	stripHiddenValues(rows, r.hidden[sec.ID])
	return byID
}

// nameMasterLinks names the table each master link picks, as the app page's
// picker lists it. A table the user may not see, or one deleted since, is
// sent as restricted, without its name.
func (r *appSessionReader) nameMasterLinks(ctx context.Context, sec model.WorkspaceAppSection, rows []map[string]interface{}) {
	var fields []string
	for _, f := range sec.Fields {
		if f.FieldType == "master link" {
			fields = append(fields, f.HeaderName)
		}
	}

	if len(fields) == 0 || len(rows) == 0 {
		return
	}

	names := r.linkTableNames(ctx, sec)
	for _, row := range rows {
		for _, field := range fields {
			var id string
			switch v := row[field].(type) {
			case string:
				id = v
			case []byte:
				id = string(v)
			}

			if id == "" {
				continue
			}

			if name, ok := names[id]; ok {
				row[field] = model.LinkedItem{ID: id, Name: name}
			} else {
				row[field] = model.LinkedItem{ID: id, Restricted: true}
			}
		}
	}
}

func (r *appSessionReader) linkTableNames(ctx context.Context, sec model.WorkspaceAppSection) map[string]string {
	if names, ok := r.masters[sec.WorkspaceID]; ok {
		return names
	}

	names := map[string]string{}
	tables, appErr := r.a.appMasterLinkTables(ctx, r.user, []model.WorkspaceAppSection{sec})
	if appErr != nil {
		tlog.Warnw("Failed to name the tables of an app's master links", "workspace_id", sec.WorkspaceID, "error", appErr)
	}

	for _, t := range tables {
		names[t.ID] = t.DisplayName
		if t.DisplayName == "" {
			names[t.ID] = exportTableName(model.WorkspaceTable{Name: t.Name})
		}
	}

	if r.masters == nil {
		r.masters = map[string]map[string]string{}
	}

	r.masters[sec.WorkspaceID] = names
	return names
}

// Linked fields and files arrive as linked items, {id, name} maps, or slices
// of them; print the names rather than Go's formatting. A linked record the user may
// not see has no name to print.
func csvCellText(v interface{}) string {
	switch val := v.(type) {
	case []model.LinkedItem:
		names := make([]string, 0, len(val))
		for _, item := range val {
			if !item.Restricted {
				names = append(names, item.Name)
			}
		}

		return strings.Join(names, ", ")
	case *model.TaskOrderField:
		if val == nil {
			return ""
		}

		return val.Name
	case model.LinkedItem:
		if val.Restricted {
			return ""
		}

		return val.Name
	case map[string]interface{}:
		if name, ok := val["name"].(string); ok {
			if last, _ := val["lastname"].(string); last != "" {
				return name + " " + last
			}

			return name
		}
	case []map[string]interface{}:
		names := make([]string, 0, len(val))
		for _, item := range val {
			names = append(names, csvCellText(item))
		}

		return strings.Join(names, ", ")
	case []interface{}:
		names := make([]string, 0, len(val))
		for _, item := range val {
			names = append(names, csvCellText(item))
		}

		return strings.Join(names, ", ")
	}

	return fmt.Sprintf("%v", v)
}

// A value prints as the submission shows it: a number field whole, a
// decimal with two decimals, a calculation's number with up to two (an
// Advanced one, or an amount worked out from a decimal field, with two), a
// date in the task report's layout, and a checkbox as TRUE or FALSE, as a
// calculation gives it.
func csvFieldText(f model.WorkspaceAppSectionField, v interface{}, dateLayout string, amount bool) string {
	if d, ok := v.(time.Time); ok && (f.FieldType == "date" || f.FieldType == "default_date") {
		if d.IsZero() {
			return ""
		}

		return d.Format(dateLayout)
	}

	// A person is sent as a map once found; one still an id was not found.
	if _, found := v.(map[string]interface{}); !found && isAppPersonField(f) {
		return ""
	}

	text := csvCellText(v)

	switch f.FieldType {
	case "number":
		if n, err := strconv.ParseFloat(text, 64); err == nil {
			return strconv.FormatFloat(n, 'f', 0, 64)
		}
	case "decimal":
		if n, err := strconv.ParseFloat(text, 64); err == nil {
			return strconv.FormatFloat(n, 'f', 2, 64)
		}
	case "calculations":
		if n, err := strconv.ParseFloat(text, 64); err == nil {
			if isExpressionFormula(f.Formula) || amount {
				return strconv.FormatFloat(roundDecimals(n, 2, math.Round), 'f', 2, 64)
			}

			return formatCalcValue(n)
		}
	case "date", "default_date":
		if d, err := time.Parse("2006-01-02", text); err == nil {
			return d.Format(dateLayout)
		}
	case "bool", "checkbox":
		if text == "1" || strings.EqualFold(text, "true") {
			return "TRUE"
		}

		return "FALSE"
	}

	return text
}

func isAppPersonField(f model.WorkspaceAppSectionField) bool {
	return f.FieldType == "assignee" || f.FieldType == "default_assignee" || f.FieldType == "user"
}

func isExpressionFormula(formula interface{}) bool {
	spec, _ := formula.(map[string]interface{})
	return spec["type"] == "expression"
}

var amountFunctions = []string{"SUM", "AVERAGE", "MIN", "MAX", "PRODUCT", "SUBTRACT", "DIVIDE", "ABS", "TAX_TOTAL", "TAX_AMOUNT"}

// decimalAmounts names a section's Simple calculations that work an amount
// out from a decimal field, as withCalcDecimals in appSectionSync.js does,
// so they print with the decimal field's two decimals, and its rollups that
// sum, average or pick a number, which the grid shows with two.
func decimalAmounts(fields []model.WorkspaceAppSectionField) map[string]bool {
	decimals := map[string]bool{}
	for _, f := range fields {
		if f.FieldType == "decimal" {
			decimals[f.HeaderName] = true
		}
	}

	amounts := map[string]bool{}
	for _, f := range fields {
		if f.FieldType != "calculations" {
			continue
		}

		raw, err := json.Marshal(f.Formula)
		if err != nil {
			continue
		}

		var spec appFormula
		if json.Unmarshal(raw, &spec) != nil || spec.Type == "expression" {
			continue
		}

		if spec.Type == model.FormulaRollup {
			numeric := slices.ContainsFunc(spec.Args, func(arg model.FormulaArg) bool {
				return arg.Type == "op" && slices.Contains(numericRollupOps, strings.ToUpper(arg.Value))
			})
			if numeric {
				amounts[f.HeaderName] = true
			}

			continue
		}

		if !slices.Contains(amountFunctions, strings.ToUpper(spec.Name)) {
			continue
		}

		for _, arg := range spec.Args {
			if arg.Type == "field" && decimals[stripFormulaQuotes(arg.Value)] {
				amounts[f.HeaderName] = true
			}
		}
	}

	return amounts
}

// A checkbox never ticked is as unticked: FALSE, as a calculation gives it.
func csvTaskText(f model.WorkspaceAppSectionField, task map[string]interface{}, dateLayout string, amount bool) (string, bool) {
	if !f.Visible {
		return "", false
	}

	if v, ok := task[f.HeaderName]; ok && v != nil {
		return csvFieldText(f, v, dateLayout, amount), true
	}

	if f.FieldType == "bool" || f.FieldType == "checkbox" {
		return "FALSE", true
	}

	return "", false
}

type AppSessionsExport struct {
	*TaskExport
	user     model.User
	view     *appSubmissions
	reader   *appSessionReader
	dateFrom int64
	dateTo   int64
	header   []string
	columns  []appExportColumn
	amounts  map[appExportColumn]bool
}

type appExportColumn struct{ section, field string }

func (a *App) PrepareAppSessionsExport(ctx context.Context, appID, workspaceID string, user model.User, dateFrom, dateTo int64, timezone, clock string) (*AppSessionsExport, *model.AppError) {
	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	view, appErr := a.loadAppSubmissions(dbCtx, appID, workspaceID, user)
	if appErr != nil {
		return nil, appErr
	}

	// Sessions sent while the file is written would shift the pages it
	// reads, so it ends at the moment it starts.
	if dateTo == 0 {
		dateTo = time.Now().Unix()
	}

	export := &AppSessionsExport{
		TaskExport: a.newTaskExport(user, timezone, clock),
		user:       user,
		view:       view,
		dateFrom:   dateFrom,
		dateTo:     dateTo,
		header:     []string{"Session ID", "Submitted At", "Submitter"},
		amounts:    map[appExportColumn]bool{},
	}
	export.reader = a.newAppSessionReader(user, view.app, view.rows, view.hidden, export.loc)

	for _, sec := range view.app.Sections {
		for field := range decimalAmounts(sec.Fields) {
			export.amounts[appExportColumn{section: sec.ID, field: field}] = true
		}

		for _, f := range submissionFields(sec) {
			if f.Visible {
				export.columns = append(export.columns, appExportColumn{section: sec.ID, field: f.HeaderName})
				export.header = append(export.header, inertCell(sec.Name+": "+firstNonEmpty(f.Label, f.DisplayName, f.HeaderName)))
			}
		}
	}

	return export, nil
}

func (e *AppSessionsExport) WriteCSV(ctx context.Context, w io.Writer, flush func()) error {
	// The byte order mark lets Excel read the file as UTF-8, as the form
	// export does.
	if _, err := io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return err
	}

	out := csv.NewWriter(w)
	if err := out.Write(e.header); err != nil {
		return err
	}

	var after *model.WorkspaceAppSession
	for {
		sessions, err := e.a.Store.Workspace.GetAppSessionsPage(ctx, e.view.app.ID, e.dateFrom, e.dateTo, taskExportChunk, after)
		if err != nil {
			return fmt.Errorf("read sessions: %w", err)
		}

		if err := e.writePage(ctx, out, sessions); err != nil {
			return err
		}

		out.Flush()
		if err := out.Error(); err != nil {
			return err
		}

		if flush != nil {
			flush()
		}

		if len(sessions) < taskExportChunk {
			return nil
		}

		after = &sessions[len(sessions)-1]
	}
}

// writePage writes a page of sessions, reading each section's rows once for
// the page and leaving out the sessions the viewer sees no row of.
func (e *AppSessionsExport) writePage(ctx context.Context, out *csv.Writer, sessions []model.WorkspaceAppSession) error {
	if len(sessions) == 0 {
		return nil
	}

	sessionIDs := make([]string, len(sessions))
	for i, s := range sessions {
		sessionIDs[i] = s.ID
	}

	ids, err := e.reader.rowIDs(ctx, sessionIDs)
	if err != nil {
		return err
	}

	seen, err := e.seen(ctx, sessionIDs, ids)
	if err != nil {
		return err
	}

	sessionIDs = slices.DeleteFunc(sessionIDs, func(id string) bool { return seen != nil && !seen[id] })
	details := e.reader.details(ctx, sessionIDs, ids)
	for _, s := range sessions {
		if detail := details[s.ID]; detail != nil {
			if err := e.writeSession(out, s, detail); err != nil {
				return err
			}
		}
	}

	return nil
}

const liveRowSQL = "(main.deleted_at IS NULL OR main.deleted_at = 0)"

// seen tells the sessions holding a live row the viewer sees of one of the
// sections the sessions are listed through, as GetAppSessions keeps them;
// nil when the viewer sees every session.
func (e *AppSessionsExport) seen(ctx context.Context, sessionIDs []string, ids *appSessionRowIDs) (map[string]bool, error) {
	if e.view.visible == nil {
		return nil, nil
	}

	seen := map[string]bool{}
	for _, v := range e.view.visible {
		from := ids.added
		if v.Picked {
			from = ids.picked
		}

		var rowIDs []string
		for _, id := range sessionIDs {
			rowIDs = append(rowIDs, from[id][v.SectionID]...)
		}

		if len(rowIDs) == 0 {
			continue
		}

		live := model.SQLFilter{SQL: liveRowSQL}
		if v.Rows.SQL != "" {
			live = model.SQLFilter{SQL: liveRowSQL + " AND " + v.Rows.SQL, Args: v.Rows.Args}
		}

		matching, err := e.a.Store.Workspace.RowsMatching(ctx, v.TableName, slices.Compact(slices.Sorted(slices.Values(rowIDs))), live)
		if err != nil {
			return nil, fmt.Errorf("read the rows the viewer sees: %w", err)
		}

		for _, id := range sessionIDs {
			for _, rowID := range from[id][v.SectionID] {
				seen[id] = seen[id] || matching[rowID]
			}
		}
	}

	return seen, nil
}

func (e *AppSessionsExport) writeSession(out *csv.Writer, s model.WorkspaceAppSession, detail *model.SessionDetail) error {
	submitter := ""
	var info map[string]interface{}
	if json.Unmarshal([]byte(s.SubmitterInfo), &info) == nil {
		name, _ := info["name"].(string)
		last, _ := info["lastname"].(string)
		submitter = name + " " + last
	}

	// A form section has one row, repeated on every line; repeating and list
	// sections give a line per row.
	singleVals := map[appExportColumn]string{}
	multiRowVals := make([][]map[appExportColumn]string, 0)
	rowCount := 1
	for _, sec := range detail.Sections {
		if sec.SectionType != "repeating" && sec.SectionType != "list" {
			for _, task := range sec.Tasks {
				for _, f := range sec.Headers {
					column := appExportColumn{section: sec.SectionID, field: f.HeaderName}
					if text, ok := csvTaskText(f, task, e.dateLayout, e.amounts[column]); ok {
						singleVals[column] = text
					}
				}
			}

			continue
		}

		var perTaskVals []map[appExportColumn]string
		for _, task := range sec.Tasks {
			vals := map[appExportColumn]string{}
			for _, f := range sec.Headers {
				column := appExportColumn{section: sec.SectionID, field: f.HeaderName}
				if text, ok := csvTaskText(f, task, e.dateLayout, e.amounts[column]); ok {
					vals[column] = text
				}
			}

			perTaskVals = append(perTaskVals, vals)
		}

		rowCount = max(rowCount, len(perTaskVals))
		multiRowVals = append(multiRowVals, perTaskVals)
	}

	for i := 0; i < rowCount; i++ {
		row := []string{s.ID, e.formatTime(s.SubmittedAt), inertCell(submitter)}
		for _, c := range e.columns {
			val, ok := singleVals[c]
			for _, perTaskVals := range multiRowVals {
				if !ok && i < len(perTaskVals) {
					val, ok = perTaskVals[i][c]
				}
			}

			row = append(row, inertCell(val))
		}

		if err := out.Write(row); err != nil {
			return err
		}
	}

	return nil
}

func (a *App) GetRoleAppPermissions(ctx context.Context, user model.User, workspaceID, roleID string) ([]model.AppPermission, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	perms, err := a.Store.Workspace.GetAppPermissionsForRole(ctx, roleID, workspaceID)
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

	// nil means the client sent no app access, which must leave it as stored;
	// an empty list clears it.
	if perms == nil {
		return nil
	}

	if repeats(perms, func(p model.AppPermission) [2]string { return [2]string{p.AppID, p.Action} }) {
		return model.NewAppError("workspace.app_permissions_invalid", http.StatusBadRequest)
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
		if !inWorkspace[p.AppID] || !validAppAction(p.Action) {
			return model.NewAppError("workspace.app_permissions_invalid", http.StatusBadRequest)
		}
	}

	if err := a.Store.Workspace.UpdateAppPermissionsForRole(ctx, roleID, workspaceID, perms); err != nil {
		tlog.Errorw("Failed to set app permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return model.NewAppError("workspace.app_permissions_update_failed", http.StatusInternalServerError)
	}

	return nil
}

func validAppAction(action string) bool {
	switch action {
	case model.AppActionView, model.AppActionHidden:
		return true
	}

	return false
}

// Unfiltered by the caller's own access, so a role editor can grant any app.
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
		result = append(result, model.WorkspaceApp{ID: app.ID, WorkspaceID: app.WorkspaceID, Name: app.Name})
	}

	return result, nil
}
