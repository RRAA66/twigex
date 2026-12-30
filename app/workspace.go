// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

func (a *App) GetUserWorkspaceAttachment(fileID string, user model.User) (*model.WorkspaceAttachment, *model.AppError) {
	attachment, err := a.Store.Workspace.GetUserAttachment(fileID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace attachment",
			"file_id", fileID,
			"user_id", user.ID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.attachment_retrieval_failed", http.StatusInternalServerError)
	}

	if attachment == nil {
		return nil, model.NewAppError("workspace.attachment_not_found", http.StatusNotFound)
	}

	isMember, err := a.Store.Workspace.IsMember(attachment.WorkspaceID, user.ID)
	if err != nil {
		tlog.Errorw("Failed to check workspace membership",
			"workspace_id", attachment.WorkspaceID,
			"user_id", user.ID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.member_retrieval_failed", http.StatusInternalServerError)
	}

	if !isMember {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireAttachmentAccess(context.Background(), user, attachment.WorkspaceID, attachment); appErr != nil {
		return nil, appErr
	}

	return attachment, nil
}

// requireAttachmentAccess lets a user at a row's file only where they may
// see the table, the row and the field the file is in.
func (a *App) requireAttachmentAccess(ctx context.Context, user model.User, workspaceID string, attachment *model.WorkspaceAttachment) *model.AppError {
	if !a.canReadTable(ctx, user, workspaceID, attachment.TableID) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, attachment.TableID, attachment.TaskID); appErr != nil {
		return appErr
	}

	hidden := a.hiddenFieldsFor(user, workspaceID, attachment.TableID)
	if len(hidden) == 0 {
		return nil
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, attachment.TableID)
	if err != nil {
		tlog.Errorw("Failed to read the fields of a file's table", "table_id", attachment.TableID, "error", err)
		return model.NewAppError("workspace.attachment_retrieval_failed", http.StatusInternalServerError)
	}

	for name, field := range meta.Fields {
		if field.ID == attachment.FieldID && hidden[name] {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
	}

	return nil
}

func (a *App) GetProjectWorkspaceRoles(workspaceID string) ([]model.ProjectWorkspaceRole, *model.AppError) {
	roles, err := a.Store.Workspace.GetRoles(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace roles",
			"workspace_id", workspaceID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.role_retrieval_failed", http.StatusInternalServerError)
	}

	return roles, nil
}

func (a *App) UpdateProjectWorkspaceRole(user model.User, workspaceID, roleID string, patch model.ProjectWorkspaceRolePatch) (*model.ProjectWorkspaceRole, *model.AppError) {
	if appErr := a.RequireWorkspaceRoles(); appErr != nil {
		return nil, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectRoleEdit(user, workspaceID, roleID); appErr != nil {
		return nil, appErr
	}

	member, err := a.Store.Workspace.GetUserByUserID(user.ID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace member",
			"workspace_id", workspaceID,
			"user_id", user.ID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.member_retrieval_failed", http.StatusInternalServerError)
	}

	if member == nil {
		return nil, model.NewAppError("workspace.member_not_found", http.StatusForbidden)
	}

	role, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace role",
			"workspace_id", workspaceID,
			"role_id", roleID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.role_retrieval_failed", http.StatusInternalServerError)
	}

	role.Patch(&patch)

	if err = a.Store.Workspace.UpdateRole(workspaceID, role); err != nil {
		tlog.Errorw("Failed to update workspace role",
			"workspace_id", workspaceID,
			"role_id", roleID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.role_update_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return role, nil
}

func (a *App) CreateProjectWorkspaceRole(user model.User, workspaceID string, role model.ProjectWorkspaceRole) (*model.ProjectWorkspaceRole, *model.AppError) {
	if appErr := a.RequireWorkspaceRoles(); appErr != nil {
		return nil, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionCreateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	role.ID = model.NewID()
	role.WorkspaceID = workspaceID
	role.Name = strings.ReplaceAll(role.Name, " ", "_")

	if appErr := a.checkProjectRoleNameFree(workspaceID, role.Name); appErr != nil {
		return nil, appErr
	}

	r, err := a.Store.Workspace.CreateRole(role)
	if err != nil {
		tlog.Errorw("Failed to create workspace role",
			"workspace_id", workspaceID,
			"user_id", user.ID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.role_create_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return r, nil
}

func (a *App) DeleteProjectWorkspaceRole(ctx context.Context, user model.User, workspaceID string, roleID string) (bool, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionDeleteRoles) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	member, err := a.Store.Workspace.GetUserByUserID(user.ID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace member",
			"workspace_id", workspaceID,
			"user_id", user.ID,
			"error", err,
		)
		return false, model.NewAppError("workspace.member_retrieval_failed", http.StatusInternalServerError)
	}

	if member == nil {
		return false, model.NewAppError("workspace.member_not_found", http.StatusForbidden)
	}

	role, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace role",
			"workspace_id", workspaceID,
			"role_id", roleID,
			"error", err,
		)
		return false, model.NewAppError("workspace.role_retrieval_failed", http.StatusInternalServerError)
	}

	if role.Name == model.ProjectWorkspaceAdminRoleID || role.Name == model.ProjectWorkspaceUserRoleID {
		return false, model.NewAppError("workspace.role_delete_default_forbidden", http.StatusConflict)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	err = a.Store.Workspace.DeleteRole(ctx, workspaceID, roleID, role.Name, model.ProjectWorkspaceUserRoleID)
	if err != nil {
		tlog.Errorw("Failed to delete workspace role",
			"workspace_id", workspaceID,
			"role_id", roleID,
			"error", err,
		)
		return false, model.NewAppError("workspace.role_delete_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return true, nil
}

func (a *App) UpdateWorkspaceMemberRole(workspaceID string, memberID string, role string, user model.User) (bool, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectMemberRole(user, workspaceID, memberID, role); appErr != nil {
		return false, appErr
	}

	if appErr := a.keepProjectWorkspaceAdmin(workspaceID, memberID, role); appErr != nil {
		return false, appErr
	}

	return a.setProjectWorkspaceMemberRole(workspaceID, memberID, role, user)
}

func (a *App) setProjectWorkspaceMemberRole(workspaceID, memberID, role string, user model.User) (bool, *model.AppError) {
	// Allow clearing a role (role == "") so admins can remove restrictions after expiry.
	if !onlyBuiltInWorkspaceRoles(strings.Fields(role)) {
		if appErr := a.RequireWorkspaceRoles(); appErr != nil {
			return false, appErr
		}
	}

	roles, appErr := a.validProjectWorkspaceRoles(workspaceID, strings.Fields(role))
	if appErr != nil {
		return false, appErr
	}

	updated, err := a.Store.Workspace.UpdateMemberRole(workspaceID, memberID, strings.Join(roles, " "), user)
	if err != nil {
		tlog.Errorw("Failed to update workspace member role",
			"workspace_id", workspaceID,
			"member_id", memberID,
			"error", err,
		)
		return false, model.NewAppError("workspace.member_role_update_failed", http.StatusInternalServerError)
	}

	return updated, nil
}

func (a *App) UpdateWorkspaceFolder(ctx context.Context, workspaceID string, folderID string, name string, user model.User) (bool, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceFolder) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ok, err := a.Store.Workspace.UpdateFolder(workspaceID, folderID, name)
	if err != nil {
		tlog.Errorw("Failed to update workspace folder",
			"workspace_id", workspaceID,
			"folder_id", folderID,
			"error", err,
		)
		return false, model.NewAppError("workspace.folder_update_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "UPDATE_FOLDER_NAME", workspaceID: workspaceID,
		data: map[string]any{"folder_id": folderID, "data": map[string]any{"id": folderID, "name": name}}})
	return ok, nil
}

func (a *App) DeleteWorkspaceFolder(ctx context.Context, workspaceID string, folderID string, user model.User) (bool, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionDeleteWorkspaceFolder) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	withTables := a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionDeleteWorkspaceTable)

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	tableIDs, linkedFields, err := a.Store.Workspace.DeleteFolder(dbCtx, workspaceID, folderID, withTables)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, model.NewAppError("workspace.folder_not_found", http.StatusNotFound)
	case errors.Is(err, model.ErrFolderHasTables):
		return false, model.NewAppError("workspace.folder_has_tables", http.StatusBadRequest)
	case err != nil:
		tlog.Errorw("Failed to delete workspace folder",
			"workspace_id", workspaceID,
			"folder_id", folderID,
			"error", err,
		)
		return false, model.NewAppError("workspace.folder_delete_failed", http.StatusInternalServerError)
	}

	for _, tableID := range tableIDs {
		a.publishProjectChange(ctx, projectChange{kind: "DELETE_TABLE", workspaceID: workspaceID, tableID: tableID,
			data: map[string]any{"delete_id": tableID}})
	}

	a.publishLinkedFieldsGone(ctx, workspaceID, linkedFields)
	a.publishProjectChange(ctx, projectChange{kind: "DELETE_FOLDER", workspaceID: workspaceID,
		data: map[string]any{"folder_id": folderID}})
	return true, nil
}

// MoveWorkspaceItem puts a table or a folder in targetFolderID, or at the
// workspace root when targetFolderID is empty.
func (a *App) MoveWorkspaceItem(ctx context.Context, workspaceID, itemType, itemID, targetFolderID string, user model.User) *model.AppError {
	permission := model.PermissionUpdateWorkspaceTable
	switch itemType {
	case "table":
	case "folder":
		permission = model.PermissionUpdateWorkspaceFolder
	default:
		return model.NewAppError("workspace.move_item_invalid", http.StatusBadRequest)
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, permission) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	var err error
	if itemType == "table" {
		err = a.Store.Workspace.MoveTable(dbCtx, workspaceID, itemID, targetFolderID)
	} else {
		err = a.Store.Workspace.MoveFolder(dbCtx, workspaceID, itemID, targetFolderID)
	}

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return model.NewAppError("workspace.move_item_not_found", http.StatusNotFound)
	case errors.Is(err, model.ErrFolderCycle):
		return model.NewAppError("workspace.folder_move_into_itself", http.StatusBadRequest)
	case err != nil:
		tlog.Errorw("Failed to move workspace item",
			"workspace_id", workspaceID,
			"item_type", itemType,
			"item_id", itemID,
			"target_folder_id", targetFolderID,
			"error", err,
		)
		return model.NewAppError("workspace.move_item_failed", http.StatusInternalServerError)
	}

	change := projectChange{
		kind:        "MOVE_ITEM",
		workspaceID: workspaceID,
		data: map[string]any{
			"item_id":          itemID,
			"item_type":        itemType,
			"target_folder_id": targetFolderID,
		},
	}
	if itemType == "table" {
		change.tableID = itemID
	}

	a.publishProjectChange(ctx, change)
	return nil
}

func (a *App) DeleteWorkspaceMember(workspaceID string, memberID string, user model.User) (bool, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionDeleteWorkspaceMember) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return a.removeProjectWorkspaceMember(workspaceID, memberID)
}

func (a *App) removeProjectWorkspaceMember(workspaceID, memberID string) (bool, *model.AppError) {
	// If the user is still in a group attached to this workspace, keep their assignments
	if hasGroupAccess, _ := a.Store.Workspace.UserHasAnyGroupAccess(workspaceID, memberID); hasGroupAccess {
		deleted, storeErr := a.Store.Workspace.DeleteMember(workspaceID, memberID)
		if storeErr != nil {
			tlog.Errorw("Failed to delete workspace member",
				"workspace_id", workspaceID,
				"member_id", memberID,
				"error", storeErr,
			)
			return false, model.NewAppError("workspace.member_delete_failed", http.StatusInternalServerError)
		}

		return deleted, nil
	}

	rawTables, err := a.Store.Workspace.GetAllTablesBasic(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace tables for member deletion",
			"workspace_id", workspaceID,
			"member_id", memberID,
			"error", err,
		)
		return false, model.NewAppError("workspace.tables_retrieval_failed", http.StatusInternalServerError)
	}

	for _, rt := range rawTables {
		a.clearAllPersonFields(rt, memberID)
	}

	deleted, storeErr := a.Store.Workspace.DeleteMember(workspaceID, memberID)
	if storeErr != nil {
		tlog.Errorw("Failed to delete workspace member",
			"workspace_id", workspaceID,
			"member_id", memberID,
			"error", storeErr,
		)
		return false, model.NewAppError("workspace.member_delete_failed", http.StatusInternalServerError)
	}

	if !deleted {
		return false, model.NewAppError("workspace.member_not_found", http.StatusNotFound)
	}

	return true, nil
}

func parseInt64(val interface{}) int64 {
	switch v := val.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		if parsed, err := strconv.ParseInt(v, 10, 64); err == nil {
			return parsed
		}
	}

	return 0
}

// runItemWorkers fans out fn over items using up to maxWorkers goroutines.
func runItemWorkers(items []map[string]interface{}, maxWorkers int, mu *sync.Mutex, fn func(map[string]interface{})) {
	if len(items) == 0 {
		return
	}

	type job struct{ idx int }
	jobs := make(chan job, len(items))
	workers := maxWorkers
	if workers > len(items) {
		workers = len(items)
	}

	if workers < 1 {
		workers = 1
	}

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				item := items[j.idx]
				mu.Lock()
				fn(item)
				mu.Unlock()
			}
		}()
	}

	for i := range items {
		jobs <- job{idx: i}
	}

	close(jobs)
	wg.Wait()
}

func sortItemsByDueDate(items []map[string]interface{}) {
	sort.SliceStable(items, func(i, j int) bool {
		return dueSortKey(items[i]) < dueSortKey(items[j])
	})
}

func dueSortKey(item map[string]interface{}) int64 {
	switch due := item["due_date"].(type) {
	case time.Time:
		return due.Unix()
	case string:
		if day, err := time.Parse(time.DateOnly, due); err == nil {
			return day.Unix()
		}
	}

	return parseInt64(item["created_at"])
}

func normalizeStatusFilters(filters model.FilterPayload) model.FilterPayload {
	for i, f := range filters.FlatFilters {
		if f.Field == "status" && f.Value != "" && len(f.Values) == 0 {
			var ids []string
			if err := json.Unmarshal([]byte(f.Value), &ids); err == nil {
				filters.FlatFilters[i].Values = ids
			}
		}
	}

	for gi, group := range filters.Groups {
		for fi, f := range group.Filters {
			if f.Field == "status" && f.Value != "" && len(f.Values) == 0 {
				var ids []string
				if err := json.Unmarshal([]byte(f.Value), &ids); err == nil {
					filters.Groups[gi].Filters[fi].Values = ids
				}
			}
		}
	}

	return filters
}

// statusOnlyFilter reads filters, which give the SQL filter, as one that
// picks rows by their status alone: none, or one status filter whose values
// are all filled in. ok is false for any other filter.
func statusOnlyFilter(filters model.FilterPayload, filter model.SQLFilter) (byStatus *model.StatusFilter, ok bool) {
	all := slices.Clone(filters.FlatFilters)
	for _, group := range filters.Groups {
		all = append(all, group.Filters...)
	}

	if len(all) == 0 {
		return nil, filter.SQL == ""
	}

	f := all[0]
	op := strings.ToLower(f.Operator)
	if len(all) > 1 || f.Field != "status" || op != "is" && op != "is_not" || len(f.Values) == 0 || slices.Contains(f.Values, "") {
		return nil, false
	}

	return &model.StatusFilter{Values: f.Values, Not: op == "is_not"}, true
}

// rowScope limits rows to those the user's roles show them in the table:
// their own where a role shows only those, rows meeting a row rule, and rows
// within record limits. Roles that cannot be read show no row.
func (a *App) rowScope(user model.User, workspaceID, tableID string) model.SQLFilter {
	return a.rowScopeFilter(a.resolveAccess(a.buildAccessInput(user, workspaceID)), user.ID, tableID)
}

// Written against the table aliased as main, with the owner column left
// unqualified for the queries that read a single table.
func (a *App) rowScopeFilter(access interfaces.WorkspaceAccess, userID, tableID string) model.SQLFilter {
	if shared, ok := access.(*sharedAccess); ok {
		return shared.scope(a, userID, tableID)
	}

	return a.scopeFilter(access, userID, tableID)
}

func (a *App) scopeFilter(access interfaces.WorkspaceAccess, userID, tableID string) model.SQLFilter {
	noMatch := model.SQLFilter{SQL: "1 = 0"}
	if _, closed := access.(closedAccess); closed {
		return noMatch
	}

	scopes := access.RowScopes(tableID)
	if len(scopes) == 0 {
		return model.SQLFilter{}
	}
	// A workspace-wide rule names every table, but an option table, such as
	// the statuses a task picks from, has no one assigned to its rows.
	if isOptions, err := a.Store.Workspace.IsTableSingleSelect(tableID); err == nil && isOptions {
		return model.SQLFilter{}
	}

	var filters []model.SQLFilter
	for _, scope := range scopes {
		filter := a.oneScopeFilter(access, scope, userID, tableID)
		if filter.SQL == "" {
			return model.SQLFilter{}
		}

		filters = append(filters, filter)
	}

	if len(filters) == 1 {
		return filters[0]
	}

	var parts []string
	var args []any
	for _, f := range filters {
		parts = append(parts, "("+f.SQL+")")
		args = append(args, f.Args...)
	}

	return model.SQLFilter{SQL: "(" + strings.Join(parts, " OR ") + ")", Args: args}
}

func (a *App) oneScopeFilter(access interfaces.WorkspaceAccess, scope model.RowScope, userID, tableID string) model.SQLFilter {
	var filter model.SQLFilter
	if scope.OwnerColumn == "assignee" || scope.OwnerColumn == "created_by" {
		filter = model.SQLFilter{SQL: "`" + scope.OwnerColumn + "` = ?", Args: []any{userID}}
	}

	if len(scope.Conditions) > 0 {
		filter = filter.And(a.rowRuleFilter(tableID, userID, scope.Conditions))
	}

	limits := scope.RecordLimits
	if ids := limits[tableID]; len(ids) > 0 {
		filter = filter.And(model.SQLFilter{SQL: "main.id IN (" + placeholders(len(ids)) + ")", Args: stringArgs(ids)})
	}

	if len(limits) > 0 {
		filter = filter.And(a.recordLimitFilter(tableID, limits))
	}

	if scope.LinesOf != "" {
		filter = filter.And(a.lineParentFilter(access, userID, tableID, scope.LinesOf, scope.LinesLink))
	}

	return filter
}

// A row with no such link stays: a record rule limits what a row links to,
// not that it links at all.
func (a *App) recordLimitFilter(tableID string, limits map[string][]string) model.SQLFilter {
	noMatch := model.SQLFilter{SQL: "1 = 0"}

	fields, err := a.limitedLinkFields(tableID, limits)
	if err != nil {
		return noMatch
	}

	var filter model.SQLFilter
	for _, h := range fields {
		junction, err := a.Store.Workspace.GetTableName(h.LinkedID)
		if err != nil || !safeTableName.MatchString(junction) {
			return noMatch
		}

		allowed := limits[h.ParentTableID]
		in := placeholders(len(allowed))
		outside := fmt.Sprintf("link.table_item_id = main.id AND link.parent_table_item_id NOT IN (%s)", in)
		args := stringArgs(allowed)
		if h.LinkBothDirections {
			outside = fmt.Sprintf("(%s) OR (link.parent_table_item_id = main.id AND link.table_item_id NOT IN (%s))", outside, in)
			args = append(args, stringArgs(allowed)...)
		}

		filter = filter.And(model.SQLFilter{
			SQL:  fmt.Sprintf("NOT EXISTS (SELECT 1 FROM `%s` AS link WHERE %s)", junction, outside),
			Args: args,
		})
	}

	return filter
}

func (a *App) limitedLinkFields(tableID string, limits map[string][]string) ([]model.WorkspaceHeaders, error) {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, err
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, err
	}

	var fields []model.WorkspaceHeaders
	for _, h := range a.buildTableHeaders(tableID, colTypes, false, true) {
		if h.LinkedID != "" && !h.SingleSelect && h.ParentTableID != "" && len(limits[h.ParentTableID]) > 0 {
			fields = append(fields, h)
		}
	}

	return fields, nil
}

// requireRuleFieldKept refuses a change that leaves field holding none of the
// records the user's row rules allow on it: the row would leave the rows
// they see. Empty counts as none, also on a row they created. It checks only
// a field that every row rule of the user on the table is about.
func (a *App) requireRuleFieldKept(user model.User, workspaceID, tableID, field string, values []string) *model.AppError {
	allowed, limited := ruleFieldRecords(a.resolveAccess(a.buildAccessInput(user, workspaceID)).RowScopes(tableID), field)
	if !limited || slices.ContainsFunc(values, func(v string) bool { return slices.Contains(allowed, v) }) {
		return nil
	}

	return model.NewAppError("workspace.row_rule_value_not_allowed", http.StatusForbidden)
}

// requireRuleLinksKept is requireRuleFieldKept for a link field, with the
// links the field keeps after a change adds and removes some.
func (a *App) requireRuleLinksKept(ctx context.Context, user model.User, workspaceID, tableID, taskID, junctionID, field string, add, remove []string) *model.AppError {
	if _, limited := ruleFieldRecords(a.resolveAccess(a.buildAccessInput(user, workspaceID)).RowScopes(tableID), field); !limited {
		return nil
	}

	current, err := a.Store.Workspace.GetLinkedIDsBatch(ctx, junctionID, []string{taskID})
	if err != nil {
		tlog.Errorw("Failed to read the task's links", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
		return model.NewAppError("workspace.task_link_update_failed", http.StatusInternalServerError)
	}

	kept := slices.Clone(add)
	for _, item := range current[taskID] {
		if !slices.Contains(remove, item.ID) {
			kept = append(kept, item.ID)
		}
	}

	return a.requireRuleFieldKept(user, workspaceID, tableID, field, kept)
}

// ruleFieldRecords is the records field must hold for one of the scopes to
// show a row; limited is false when a scope shows rows whatever it holds.
func ruleFieldRecords(scopes []model.RowScope, field string) (ids []string, limited bool) {
	if len(scopes) == 0 {
		return nil, false
	}

	for _, scope := range scopes {
		onField := len(scope.Conditions) > 0 && !slices.ContainsFunc(scope.Conditions, func(c model.RowCondition) bool {
			return c.Field != field
		})
		if !onField {
			return nil, false
		}

		for _, c := range scope.Conditions {
			ids = append(ids, c.RecordIDs...)
		}
	}

	return ids, true
}

func (a *App) requireAllowedRecords(user model.User, workspaceID, tableID, field string, ids []string) *model.AppError {
	in := a.buildAccessInput(user, workspaceID)
	if in.Unread {
		return model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	limits := a.resolveAccess(in).RecordLimits()
	if len(limits) == 0 || len(ids) == 0 {
		return nil
	}

	fields, err := a.limitedLinkFields(tableID, limits)
	if err != nil {
		tlog.Errorw("Failed to read the table's link fields", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	for _, h := range fields {
		if h.Name != field {
			continue
		}

		for _, id := range ids {
			if !slices.Contains(limits[h.ParentTableID], id) {
				return model.NewAppError("workspace.record_not_allowed", http.StatusForbidden)
			}
		}
	}

	return nil
}

var safeTableName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func stringArgs(values []string) []any {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}

	return args
}

// A rule that no longer resolves, such as one on a deleted field, matches
// nothing rather than everything. A row the user added that has none of the
// rule's fields filled in yet also matches: otherwise a row added in the grid,
// which starts empty, would be gone before they could fill it in.
func (a *App) rowRuleFilter(tableID, userID string, conditions []model.RowCondition) model.SQLFilter {
	noMatch := model.SQLFilter{SQL: "1 = 0"}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return noMatch
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return noMatch
	}

	var filters []model.Filter
	for _, c := range conditions {
		for _, id := range c.RecordIDs {
			filters = append(filters, model.Filter{Field: c.Field, Operator: "is", Value: id, OperatorBetween: "OR"})
		}
	}

	headers := a.buildTableHeaders(tableID, colTypes, false, true)
	filter := a.filterSQLForHeaders(tableID, headers, model.FilterPayload{FlatFilters: filters}, time.UTC)
	if filter.SQL == "" {
		return noMatch
	}

	var unfilled []model.Filter
	for _, c := range conditions {
		if !slices.ContainsFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == c.Field }) {
			return filter
		}

		unfilled = append(unfilled, model.Filter{Field: c.Field, Operator: "is_not_set", OperatorBetween: "AND"})
	}

	empty := a.filterSQLForHeaders(tableID, headers, model.FilterPayload{FlatFilters: unfilled}, time.UTC)
	if empty.SQL == "" {
		return filter
	}

	own := model.SQLFilter{SQL: "`created_by` = ?", Args: []any{userID}}.And(empty)

	return model.SQLFilter{
		SQL:  "(" + filter.SQL + " OR (" + own.SQL + "))",
		Args: append(slices.Clone(filter.Args), own.Args...),
	}
}

func (a *App) keepVisibleRows(ctx context.Context, items []map[string]interface{}, tableName string, scope model.SQLFilter) []map[string]interface{} {
	if scope.SQL == "" || len(items) == 0 {
		return items
	}

	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id, ok := item["id"].(string); ok {
			ids = append(ids, id)
		}
	}

	visible, err := a.Store.Workspace.RowsMatching(ctx, tableName, ids, scope)
	if err != nil {
		tlog.Errorw("Failed to check which rows the user may see", "table", tableName, "error", err)
		return items[:0]
	}

	out := items[:0]
	for _, item := range items {
		if id, _ := item["id"].(string); visible[id] {
			out = append(out, item)
		}
	}

	return out
}

// taskFilterSQL turns a filter payload from the filter builder into SQL for
// the table, or into an empty filter when it holds no conditions.
func (a *App) taskFilterSQL(ctx context.Context, workspaceID, tableID, tableName string, filters model.FilterPayload, user model.User) (model.SQLFilter, error) {
	if len(filters.Groups) == 0 && len(filters.FlatFilters) == 0 {
		return model.SQLFilter{}, nil
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return model.SQLFilter{}, err
	}

	headers := a.buildTableHeaders(tableID, colTypes, false, true)
	a.withRollupSQL(ctx, a.rollupViewerOf(user, workspaceID), tableID, headers, filters)

	return a.filterSQLForHeaders(tableID, headers, filters, a.filterLocation(filters, user)), nil
}

// filterLocation is the time zone a filter's dates are read in: the one the
// request names, or else the user's.
func (a *App) filterLocation(filters model.FilterPayload, user model.User) *time.Location {
	timezone := filters.Timezone
	if timezone == "" {
		timezone = a.resolveUserTimezone(user.ID)
	}

	loc, err := time.LoadLocation(timezone)
	if err != nil || timezone == "" {
		return time.UTC
	}

	return loc
}

// filterSQLForHeaders turns a filter payload into SQL for a table whose
// headers are already loaded, resolving the tables its link fields point to.
func (a *App) filterSQLForHeaders(tableID string, headers []model.WorkspaceHeaders, filters model.FilterPayload, loc *time.Location) model.SQLFilter {
	if len(filters.Groups) == 0 && len(filters.FlatFilters) == 0 {
		return model.SQLFilter{}
	}

	filters = normalizeStatusFilters(filters)

	tableNames, err := a.Store.Workspace.GetTableNamesByIDs(collectLinkedTableIDs(headers))
	if err != nil {
		tlog.Warnw("Failed to resolve linked table names for filter", "table_id", tableID, "error", err)
	}

	return a.Store.Workspace.BuildFilterSQLInline(filters, headers, loc, tableNames)
}

func (a *App) openTasksFilter(tableID string) model.SQLFilter {
	statusMap, _ := a.Store.Workspace.GetStatusTypeMap(tableID)
	var doneIDs []any
	for id, st := range statusMap {
		if st == "Done" || st == "Closed" {
			doneIDs = append(doneIDs, id)
		}
	}

	if len(doneIDs) == 0 {
		return model.SQLFilter{}
	}

	return model.SQLFilter{
		SQL:  "(main.status IS NULL OR main.status NOT IN (" + sqlPlaceholderList(len(doneIDs)) + "))",
		Args: doneIDs,
	}
}

func (a *App) buildTableHeaders(tableID string, colTypes []*sql.ColumnType, withLinkedName, withBothDirections bool) []model.WorkspaceHeaders {
	headers := make([]model.WorkspaceHeaders, 0, len(colTypes))
	if len(colTypes) == 0 {
		return headers
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(context.Background(), tableID)
	if err != nil {
		tlog.Errorw("Failed to load table headers", "table_id", tableID, "error", err)
		return headers
	}

	for _, ct := range colTypes {
		field := model.SystemFieldData(tableID, ct.Name())
		if field == nil {
			f, ok := meta.Fields[ct.Name()]
			if !ok {
				continue
			}

			field = &f
		}

		linkedID := meta.Links[ct.Name()]
		linked := meta.LinkedTables[linkedID]
		h := model.WorkspaceHeaders{
			ID:            field.ID,
			Name:          ct.Name(),
			HeaderType:    ct.DatabaseTypeName(),
			LinkedID:      linkedID,
			SingleSelect:  linked.SingleSelect,
			SingleLink:    meta.SingleLinkFields[ct.Name()],
			HeaderUsage:   field.FieldType,
			ParentTableID: linked.ParentTableID,
			DisplayName:   field.DisplayName,
			Formula:       field.Formula,
			StatusType:    field.StatusType,
		}
		h.RollupResult = a.rollupResult(field.Formula)

		if withBothDirections {
			h.LinkBothDirections = linked.BothDirections
		}

		if withLinkedName {
			h.LinkedName = meta.LinkedFieldNames[linked.ParentTableID+"/"+field.ID]
		}

		h.NamedByRule = h.Name == "name" && a.rulesNameRows(context.Background(), tableID)
		headers = append(headers, h)
	}

	return headers
}

// hydrateLinkedAndSingleSelect enriches items in-place with linked IDs and
// single-select resolved values, reading each field once for all the items.
func (a *App) hydrateLinkedAndSingleSelect(ctx context.Context, items []map[string]interface{}, headers []model.WorkspaceHeaders) {
	if len(items) == 0 {
		return
	}

	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id, _ := item["id"].(string); id != "" {
			ids = append(ids, id)
		}
	}

	rawValue := func(item map[string]interface{}, name string) string {
		switch v := item[name].(type) {
		case string:
			return v
		case []byte:
			return string(v)
		}

		return ""
	}

	for _, header := range headers {
		switch {
		case header.SingleSelect:
			seen := map[string]bool{}
			var raws []string
			for _, item := range items {
				if raw := rawValue(item, header.Name); raw != "" && !seen[raw] {
					seen[raw] = true
					raws = append(raws, raw)
				}
			}

			if len(raws) == 0 {
				continue
			}

			options := map[string]*model.TaskOrderField{}
			var err error
			for chunk := range slices.Chunk(raws, 1000) {
				var part map[string]*model.TaskOrderField
				if part, err = a.Store.Workspace.GetSingleSelectOptions(ctx, header.LinkedID, chunk); err != nil {
					break
				}

				maps.Copy(options, part)
			}

			if err != nil {
				tlog.Warnw("Failed to load single-select options", "linked_id", header.LinkedID, "error", err)
				continue
			}

			for _, item := range items {
				if raw := rawValue(item, header.Name); raw != "" {
					item[header.Name] = options[raw]
				}
			}
		case header.LinkedID != "" && len(ids) > 0:
			links := map[string][]model.LinkedItem{}
			var err error
			for chunk := range slices.Chunk(ids, 1000) {
				var part map[string][]model.LinkedItem
				if part, err = a.Store.Workspace.GetLinkedIDsBatch(ctx, header.LinkedID, chunk); err != nil {
					break
				}

				maps.Copy(links, part)
			}

			if err != nil {
				tlog.Warnw("Failed to load linked items", "linked_id", header.LinkedID, "error", err)
				continue
			}

			for _, item := range items {
				if id, _ := item["id"].(string); id != "" {
					item[header.Name] = links[id]
				}
			}
		}
	}
}

// Lets Grid warn that an edit will be rejected before the editor gets a 403.
func (a *App) hydrateLockedFields(ctx context.Context, items []map[string]interface{}, tableID string) {
	taskIDs := make([]string, 0, len(items))
	for _, item := range items {
		if id, ok := item["id"].(string); ok {
			taskIDs = append(taskIDs, id)
		}
	}

	locked, err := a.Store.Workspace.GetLockedFieldsForRows(ctx, tableID, taskIDs)
	if err != nil {
		tlog.Warnw("Failed to load locked fields", "table_id", tableID, "error", err)
		return
	}

	for _, item := range items {
		id, ok := item["id"].(string)
		if !ok {
			continue
		}

		if lf := locked[id]; lf != nil {
			item["locked_fields"] = lf
		} else {
			item["locked_fields"] = []string{}
		}
	}

	a.hydrateDocumentStates(ctx, items, tableID, taskIDs)
}

// hydrateDocumentStates marks the rows of a submitted or cancelled document,
// which no one may edit, with its state.
func (a *App) hydrateDocumentStates(ctx context.Context, items []map[string]interface{}, tableID string, taskIDs []string) {
	closed, err := a.Store.Workspace.ClosedDocumentRows(ctx, tableID, taskIDs)
	if err != nil {
		tlog.Warnw("Failed to load the document states of rows", "table_id", tableID, "error", err)
		return
	}

	for _, item := range items {
		id, _ := item["id"].(string)
		if state := closed[id]; state != "" {
			item["document_state"] = state
		}
	}
}

// hydrateFileAttachments loads file attachments for all file-type headers into items.
func (a *App) hydrateFileAttachments(ctx context.Context, items []map[string]interface{}, headers []model.WorkspaceHeaders, tableID string) {
	taskIDs := make([]string, 0, len(items))
	for _, item := range items {
		if id, ok := item["id"].(string); ok {
			taskIDs = append(taskIDs, id)
		}
	}

	for _, h := range headers {
		if h.HeaderUsage != "file" {
			continue
		}

		files, err := a.Store.Workspace.GetAttachmentsForTasks(ctx, tableID, h.ID, taskIDs)
		if err != nil {
			tlog.Warnw("Failed to load file attachments", "table_id", tableID, "field_id", h.ID, "error", err)
		}

		for _, item := range items {
			id, ok := item["id"].(string)
			if !ok {
				continue
			}

			if f := files[id]; f != nil {
				item[h.Name] = f
			} else {
				item[h.Name] = []map[string]interface{}{}
			}
		}
	}
}

func (a *App) getTableItems(tableName, tableID string) ([]map[string]interface{}, []model.WorkspaceHeaders, error) {
	items, err := a.Store.Workspace.GetTableRows(tableName)
	if err != nil {
		return nil, nil, err
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, nil, err
	}

	headers := a.buildTableHeaders(tableID, colTypes, true, true)

	var mu sync.Mutex

	for _, header := range headers {
		if header.SingleSelect || header.LinkedID == "" {
			continue
		}

		h := header
		runItemWorkers(items, 16, &mu, func(item map[string]interface{}) {
			id, _ := item["id"].(string)
			if ids, err := a.Store.Workspace.GetLinkedIDs(h.LinkedID, id); err == nil {
				item[h.Name] = ids
			}
		})
	}

	for _, header := range headers {
		if !header.SingleSelect {
			continue
		}

		h := header
		runItemWorkers(items, 16, &mu, func(item map[string]interface{}) {
			nameVal, ok := item[h.Name].(string)
			if !ok {
				return
			}

			if linked, err := a.Store.Workspace.GetSingleSelectValues(h.LinkedID, nameVal); err == nil {
				item[h.Name] = linked
			}
		})
	}

	a.hydrateFileAttachments(context.Background(), items, headers, tableID)

	sortItemsByDueDate(items)

	return items, headers, nil
}

func (a *App) resolveUserTimezone(userID string) string {
	tz, err := a.Store.Workspace.GetUserTimezone(userID)
	if err != nil || tz == nil {
		return "UTC"
	}

	if tz.UseAutomaticTimezone {
		return tz.AutomaticTimezone
	}

	return tz.ManualTimezone
}

func (a *App) GetAllStatusIndex(workspaceIDs []string) (*model.StatusIndex, *model.AppError) {
	tables, err := a.Store.Workspace.GetTableMetas(workspaceIDs)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace tables for status index", "error", err)
		return nil, model.NewAppError("workspace.status_index_retrieval_failed", http.StatusInternalServerError)
	}

	if len(tables) == 0 {
		return &model.StatusIndex{
			NameToIDs: map[string][]string{},
			FlatList:  []model.StatusField{},
		}, nil
	}

	var linkedIDSet sync.Map
	var wg sync.WaitGroup

	for _, table := range tables {
		wg.Add(1)
		go func(tbl model.WorkspaceTable) {
			defer wg.Done()
			// Only need column metadata. Do NOT call getTableItems (it loads all rows).
			colTypes, err := a.Store.Workspace.GetTableColumnTypes(tbl.Name)
			if err != nil {
				return
			}

			headers := a.buildTableHeaders(tbl.ID, colTypes, true, true)
			for _, header := range headers {
				if strings.EqualFold(header.Name, "status") && header.LinkedID != "" {
					linkedIDSet.Store(header.LinkedID, struct{}{})
				}
			}
		}(table)
	}

	wg.Wait()

	var linkedIDs []string
	linkedIDSet.Range(func(key, value any) bool {
		linkedIDs = append(linkedIDs, key.(string))
		return true
	})

	if len(linkedIDs) == 0 {
		return &model.StatusIndex{
			NameToIDs: map[string][]string{},
			FlatList:  []model.StatusField{},
		}, nil
	}

	linkedTables, err := a.Store.Workspace.GetTablesByIDs(linkedIDs)
	if err != nil {
		tlog.Errorw("Failed to retrieve linked tables for status index", "error", err)
		return nil, model.NewAppError("workspace.status_index_retrieval_failed", http.StatusInternalServerError)
	}

	var nameToIDs sync.Map
	var flatListMu sync.Mutex
	var flatList []model.StatusField
	wg = sync.WaitGroup{}

	for _, t := range linkedTables {
		wg.Add(1)
		go func(tbl model.WorkspaceTable) {
			defer wg.Done()
			items, _, err := a.getTableItems(tbl.Name, tbl.ID)
			if err != nil {
				return
			}

			var localList []model.StatusField
			for _, item := range items {
				idRaw, ok := item["id"]
				if !ok {
					continue
				}

				nameRaw, ok := item["name"]
				if !ok {
					continue
				}

				idStr, ok1 := idRaw.(string)
				nameStr, ok2 := nameRaw.(string)
				if !ok1 || !ok2 {
					continue
				}

				statusType := ""
				if typeRaw, ok := item["status_type"]; ok {
					if typeStr, ok := typeRaw.(string); ok {
						statusType = typeStr
					}
				}

				status := model.StatusField{ID: idStr, Name: nameStr, StatusType: statusType}
				localList = append(localList, status)

				existing, _ := nameToIDs.Load(nameStr)
				if existing != nil {
					list := existing.([]string)
					nameToIDs.Store(nameStr, append(list, idStr))
				} else {
					nameToIDs.Store(nameStr, []string{idStr})
				}
			}

			flatListMu.Lock()
			flatList = append(flatList, localList...)
			flatListMu.Unlock()
		}(t)
	}

	wg.Wait()

	finalMap := make(map[string][]string)
	nameToIDs.Range(func(key, value any) bool {
		finalMap[key.(string)] = value.([]string)
		return true
	})

	return &model.StatusIndex{NameToIDs: finalMap, FlatList: flatList}, nil
}

// GetAllWorkspaceTasks reads tasks across every workspace named, or every
// workspace when none is, without checking membership, so it is limited to
// system admins.
func (a *App) GetAllWorkspaceTasks(ctx context.Context, workspaceIDs []string, user model.User, page, limit int, count bool, filters model.FilterPayload) (*model.AllWorkspaceTasksPage, *model.AppError) {
	if user.Role != model.SystemAdminRoleId {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	if page < 1 {
		page = 1
	}

	if limit <= 0 {
		limit = 100
	}

	tables, err := a.Store.Workspace.GetTableMetas(workspaceIDs)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace tables", "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.tasks_retrieval_failed", http.StatusInternalServerError)
	}

	allFilters := a.taskReportFilters(user.ID)
	if len(tables) == 0 {
		return &model.AllWorkspaceTasksPage{
			DataBase:  []map[string]interface{}{},
			Total:     model.NewInt(0),
			RootTotal: model.NewInt(0),
			Filters:   allFilters,
		}, nil
	}

	filters, appErr := a.widenStatusFilters(filters, workspaceIDs)
	if appErr != nil {
		return nil, appErr
	}

	failed := func(msg string, err error) (*model.AllWorkspaceTasksPage, *model.AppError) {
		tlog.Errorw("GetAllWorkspaceTasks: "+msg, "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.tasks_retrieval_failed", http.StatusInternalServerError)
	}

	type reportTable struct {
		table   model.WorkspaceTable
		headers []model.WorkspaceHeaders
		filter  model.SQLFilter
	}

	byID := make(map[string]reportTable, len(tables))
	sources := make([]model.TaskSource, 0, len(tables))
	var allHeaders []model.WorkspaceHeaders
	seenHeaders := map[string]bool{}
	loc := a.filterLocation(filters, user)

	for _, tbl := range tables {
		colTypes, err := a.Store.Workspace.GetTableColumnTypes(tbl.Name)
		if err != nil {
			tlog.Warnw("Skipping a table in the task report", "table_id", tbl.ID, "error", err)
			continue
		}

		headers := a.buildTableHeaders(tbl.ID, colTypes, true, true)
		filter := a.filterSQLForHeaders(tbl.ID, headers, filters, loc)

		columns := make(map[string]bool, len(colTypes))
		for _, ct := range colTypes {
			columns[ct.Name()] = true
		}

		byID[tbl.ID] = reportTable{table: tbl, headers: headers, filter: filter}
		sources = append(sources, model.TaskSource{TableID: tbl.ID, TableName: tbl.Name, Filter: filter, Columns: columns})
		for _, h := range headers {
			if !seenHeaders[h.Name] {
				seenHeaders[h.Name] = true
				allHeaders = append(allHeaders, h)
			}
		}
	}

	result := &model.AllWorkspaceTasksPage{
		DataBase: []map[string]interface{}{},
		Headers:  allHeaders,
		Filters:  allFilters,
	}

	offset := (page - 1) * limit

	if count {
		counts, err := a.Store.Workspace.CountTasksAcrossTables(ctx, sources, []model.SQLFilter{
			{SQL: model.TopLevelTaskSQL},
			{SQL: "1 = 1"},
		})
		if err != nil {
			return failed("failed to count tasks", err)
		}

		result.Total = model.NewInt(counts[0] + counts[1])
		result.RootTotal = model.NewInt(counts[0])
		if offset >= *result.Total {
			return result, nil
		}
	}

	keys, err := a.Store.Workspace.GetTaskPageKeys(ctx, sources, filters.Sort, limit, offset)
	if err != nil {
		return failed("failed to page tasks", err)
	}

	idsByTable := map[string][]any{}
	for _, k := range keys {
		idsByTable[k.TableID] = append(idsByTable[k.TableID], k.ID)
	}

	workspaceByTable := make(map[string]string, len(idsByTable))
	for id := range idsByTable {
		workspaceByTable[id] = byID[id].table.WorkspaceID
	}

	mainViewIDs, _ := a.Store.Workspace.GetMainViewIDs(workspaceByTable)

	rowsByKey := make(map[model.TaskKey]map[string]interface{}, len(keys))
	for tableID, ids := range idsByTable {
		rt := byID[tableID]
		rows, err := a.Store.Workspace.GetTableRowsFiltered(ctx, rt.table.Name,
			model.SQLFilter{SQL: "main.id IN (" + sqlPlaceholderList(len(ids)) + ")", Args: ids})
		if err != nil {
			return failed("failed to load tasks", err)
		}

		a.hydrateLinkedAndSingleSelect(ctx, rows, rt.headers)
		linkToTable := map[string]string{"workspace_id": rt.table.WorkspaceID, "table_id": tableID, "view_id": mainViewIDs[tableID]}
		for _, row := range rows {
			row["workspace_name"] = rt.table.WorkspaceName
			row["table_name"] = exportTableName(rt.table)
			row["link_to_table"] = linkToTable
			id, _ := row["id"].(string)
			rowsByKey[model.TaskKey{TableID: tableID, ID: id}] = row
		}
	}

	for _, k := range keys {
		if row, ok := rowsByKey[k]; ok {
			result.DataBase = append(result.DataBase, row)
		}
	}

	return result, nil
}

// widenStatusFilters makes each status filter match every status that shares
// a name with the ones it names, across the given workspaces. Each table has
// its own status options, so a status picked in one would otherwise match
// that table alone.
func (a *App) widenStatusFilters(filters model.FilterPayload, workspaceIDs []string) (model.FilterPayload, *model.AppError) {
	hasStatus := false
	for _, f := range filters.FlatFilters {
		hasStatus = hasStatus || f.Field == "status"
	}

	for _, g := range filters.Groups {
		for _, f := range g.Filters {
			hasStatus = hasStatus || f.Field == "status"
		}
	}

	if !hasStatus {
		return filters, nil
	}

	index, appErr := a.GetAllStatusIndex(workspaceIDs)
	if appErr != nil {
		return filters, appErr
	}

	nameByID := make(map[string]string, len(index.FlatList))
	for _, s := range index.FlatList {
		nameByID[s.ID] = s.Name
	}

	widen := func(f model.Filter) model.Filter {
		if f.Field != "status" || (f.Operator != "is" && f.Operator != "is_not") {
			return f
		}

		ids := f.Values
		if len(ids) == 0 && f.Value != "" {
			ids = []string{f.Value}
		}

		seen := map[string]bool{}
		var widened []string
		for _, id := range ids {
			matches := []string{id}
			if name, ok := nameByID[id]; ok {
				matches = index.NameToIDs[name]
			}

			for _, m := range matches {
				if !seen[m] {
					seen[m] = true
					widened = append(widened, m)
				}
			}
		}

		f.Values = widened
		return f
	}

	out := filters
	out.FlatFilters = make([]model.Filter, len(filters.FlatFilters))
	for i, f := range filters.FlatFilters {
		out.FlatFilters[i] = widen(f)
	}

	out.Groups = make([]model.FilterGroup, len(filters.Groups))
	for i, g := range filters.Groups {
		g.Filters = slices.Clone(g.Filters)
		for j, f := range g.Filters {
			g.Filters[j] = widen(f)
		}

		out.Groups[i] = g
	}

	return out, nil
}

func sqlPlaceholderList(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// GetTaskReportFilters returns the user's saved task report filters with no
// tasks, for a report that loads its tasks once it knows its filter.
func (a *App) GetTaskReportFilters(user model.User) (*model.AllWorkspaceTasksPage, *model.AppError) {
	if user.Role != model.SystemAdminRoleId {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return &model.AllWorkspaceTasksPage{
		DataBase: []map[string]interface{}{},
		Filters:  a.taskReportFilters(user.ID),
	}, nil
}

func (a *App) taskReportFilters(userID string) []model.SavedFilterWithPayload {
	saved, _ := a.Store.Workspace.GetTableFilters("all", "detailed-task-report", userID)
	var filters []model.SavedFilterWithPayload
	seen := map[string]bool{}
	for _, f := range saved {
		if seen[f.FilterID] {
			continue
		}

		seen[f.FilterID] = true
		var payload model.FilterPayload
		if json.Unmarshal([]byte(f.FilterSettings), &payload) == nil {
			f.Filters = &payload
		}

		filters = append(filters, f)
	}

	return filters
}

// assignedSection is a due-date group on the assigned tasks page.
type assignedSection struct {
	key    string
	filter model.SQLFilter
}

// assignedSections splits tasks by due date in the user's time zone, in the
// order the page shows them.
func assignedSections(now time.Time) []assignedSection {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	tomorrow := time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	weekEnd := time.Date(y, m, d+8, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	return []assignedSection{
		{"overdue", model.SQLFilter{SQL: "main.due_date < ?", Args: []any{today}}},
		{"today", model.SQLFilter{SQL: "(main.due_date >= ? AND main.due_date < ?)", Args: []any{today, tomorrow}}},
		{"thisWeek", model.SQLFilter{SQL: "(main.due_date >= ? AND main.due_date < ?)", Args: []any{tomorrow, weekEnd}}},
		{"upcoming", model.SQLFilter{SQL: "main.due_date >= ?", Args: []any{weekEnd}}},
		{"noDueDate", model.SQLFilter{SQL: "main.due_date IS NULL"}},
	}
}

// GetAssignedToMe returns the open tasks assigned to the user across their
// workspaces, grouped by due date: each group's size and first page of tasks,
// or, when section is set, that group's size and the page after the cursor.
func (a *App) GetAssignedToMe(ctx context.Context, userID, timezone, section, cursor string, limit int) (*model.AssignedToMePage, *model.AppError) {
	var after *taskCursor
	if section != "" {
		var appErr *model.AppError
		if after, appErr = decodeTaskCursor(cursor); appErr != nil {
			return nil, appErr
		}
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	page := &model.AssignedToMePage{Sections: []model.AssignedSection{}, Tables: map[string]model.AssignedTable{}}

	tables, err := a.Store.Workspace.GetTableMetasForUser(userID)
	if err != nil {
		tlog.Errorw("Failed to retrieve workspace tables for assigned tasks", "user_id", userID, "error", err)
		return nil, model.NewAppError("workspace.assigned_tasks_retrieval_failed", http.StatusInternalServerError)
	}

	if timezone == "" {
		timezone = a.resolveUserTimezone(userID)
	}

	loc, lerr := time.LoadLocation(timezone)
	if lerr != nil || timezone == "" {
		loc = time.UTC
	}

	sections := assignedSections(time.Now().In(loc))
	if section != "" {
		sections = slices.DeleteFunc(sections, func(s assignedSection) bool { return s.key != section })
	}

	sources := make([]model.TaskSource, 0, len(tables))
	tableByID := make(map[string]model.WorkspaceTable, len(tables))
	hiddenByTable := map[string]map[string]bool{}
	accessByWorkspace := map[string]interfaces.WorkspaceAccess{}
	for _, t := range tables {
		access, ok := accessByWorkspace[t.WorkspaceID]
		if !ok {
			access = a.resolveAccess(a.buildAccessInput(model.User{ID: userID}, t.WorkspaceID))
			accessByWorkspace[t.WorkspaceID] = access
		}

		if len(access.VisibleTables([]model.WorkspaceTable{t})) == 0 {
			continue
		}

		filter := model.SQLFilter{SQL: "main.assignee = ?", Args: []any{userID}}.
			And(a.openTasksFilter(t.ID)).
			And(a.rowScopeFilter(access, userID, t.ID))
		sources = append(sources, model.TaskSource{TableID: t.ID, TableName: t.Name, Filter: filter})
		tableByID[t.ID] = t
		hiddenByTable[t.ID] = hiddenOnly(access.RestrictedFields(t.ID))
	}

	filters := make([]model.SQLFilter, len(sections))
	for i, s := range sections {
		filters[i] = s.filter
	}

	counts, err := a.Store.Workspace.CountTasksAcrossTables(ctx, sources, filters)
	if err != nil {
		if !clientLeft(ctx) {
			tlog.Errorw("Failed to count assigned tasks", "user_id", userID, "error", err)
		}

		return nil, model.NewAppError("workspace.assigned_tasks_retrieval_failed", http.StatusInternalServerError)
	}

	var shown []map[string]interface{}
	for i, s := range sections {
		result := model.AssignedSection{Key: s.key, Total: counts[i], Tasks: []map[string]interface{}{}}

		if counts[i] > 0 {
			inSection := make([]model.TaskSource, len(sources))
			for j, src := range sources {
				src.Filter = src.Filter.And(s.filter)
				if after != nil {
					src.Filter = src.Filter.And(after.after("main.due_date"))
				}

				inSection[j] = src
			}

			rows, err := a.Store.Workspace.GetTasksAcrossTables(ctx, inSection, limit+1)
			if err != nil {
				if !clientLeft(ctx) {
					tlog.Errorw("Failed to retrieve assigned tasks", "user_id", userID, "section", s.key, "error", err)
				}

				return nil, model.NewAppError("workspace.assigned_tasks_retrieval_failed", http.StatusInternalServerError)
			}

			if len(rows) > limit {
				rows = rows[:limit]
				last := rows[limit-1]
				result.Next = taskCursor{ID: fmt.Sprint(last["id"]), Day: cursorDay(last["due_date"])}.encode()
			}

			result.Tasks = append(result.Tasks, rows...)
		}

		shown = append(shown, result.Tasks...)
		page.Sections = append(page.Sections, result)
	}

	for _, row := range shown {
		tableID, _ := row["table_id"].(string)
		stripHiddenValues([]map[string]interface{}{row}, hiddenByTable[tableID])
	}

	a.hydrateAssignedStatuses(shown)

	workspaceByTable := map[string]string{}
	for _, row := range shown {
		if id, _ := row["table_id"].(string); id != "" {
			workspaceByTable[id] = tableByID[id].WorkspaceID
		}
	}

	viewIDs, err := a.Store.Workspace.GetMainViewIDs(workspaceByTable)
	if err != nil {
		tlog.Warnw("Failed to load main views for assigned tasks", "user_id", userID, "error", err)
	}

	for id := range workspaceByTable {
		t := tableByID[id]
		name := t.DisplayName.String
		if !t.DisplayName.Valid || name == "" {
			name = strings.TrimPrefix(t.Name, t.Prefix)
		}

		page.Tables[id] = model.AssignedTable{WorkspaceID: t.WorkspaceID, WorkspaceName: t.WorkspaceName, TableName: name, ViewID: viewIDs[id]}
	}

	return page, nil
}

// hydrateAssignedStatuses replaces each task's status id with the status
// option, reading each option once however many tasks share it.
func (a *App) hydrateAssignedStatuses(tasks []map[string]interface{}) {
	statusTables := map[string]string{}
	options := map[string]interface{}{}
	for _, task := range tasks {
		tableID, _ := task["table_id"].(string)
		raw, _ := task["status"].(string)
		if tableID == "" || raw == "" {
			continue
		}

		statusTable, ok := statusTables[tableID]
		if !ok {
			statusTable = a.Store.Workspace.GetLinkedTableIDByName(tableID, "status")
			statusTables[tableID] = statusTable
		}

		if statusTable == "" {
			continue
		}

		key := statusTable + "/" + raw
		option, ok := options[key]
		if !ok {
			if linked, err := a.Store.Workspace.GetSingleSelectValues(statusTable, raw); err == nil {
				option = linked
			}

			options[key] = option
		}

		if option != nil {
			task["status"] = option
		}
	}
}

func (a *App) CreateView(ctx context.Context, workspaceID string, tableID string, order string, name string, viewType string, isPublic bool, user model.User, groupField string, parentTableID string) (*model.WorkspaceView, *model.AppError) {
	if !a.canChangeTableViews(user, workspaceID, tableID, model.PermissionCreateWorkspaceView) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	// A form view is made with its form by CreateForm; one made here would have none.
	if viewType == "form" {
		return nil, model.NewAppError("workspace.view_form_type_invalid", http.StatusBadRequest)
	}

	exists, err := a.Store.Workspace.ViewExistsByName(tableID, name)
	if err != nil {
		tlog.Errorw("Failed to check view name",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.view_create_failed", http.StatusInternalServerError)
	}

	if exists {
		return nil, model.NewAppError("workspace.view_already_exists", http.StatusConflict)
	}

	switch viewType {
	case "kanban":
		builtOrder, appErr := a.buildKanbanViewOrder(ctx, tableID, groupField)
		if appErr != nil {
			return nil, appErr
		}

		order = builtOrder
	case "grid":
		builtOrder, appErr := a.buildGridViewOrder(workspaceID, tableID)
		if appErr != nil {
			return nil, appErr
		}

		order = builtOrder
	}

	view, err := a.Store.Workspace.CreateView(workspaceID, tableID, order, name, viewType, user.ID, parentTableID, model.NewID())
	if err != nil {
		tlog.Errorw("Failed to create view",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.view_create_failed", http.StatusInternalServerError)
	}

	if !isPublic {
		if setErr := a.Store.Workspace.UpdateViewPublic(view.ID, workspaceID, tableID, false); setErr != nil {
			tlog.Errorw("Failed to set view visibility", "view_id", view.ID, "error", setErr)
		}
	}

	view.IsPublic = isPublic
	kind := "VIEW_CREATED"
	if viewType == "grid" {
		kind = "CREATE_GRID_VIEW"
	}

	a.publishViewChange(ctx, view.ID, projectChange{kind: kind, workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": view}})

	return view, nil
}

// resolveTaskFieldValue turns what a request sent into what the column
// stores. Only a checkbox's true and false need turning; the database reads
// numbers from text itself, and text is kept as typed, so 007 stays 007.
func resolveTaskFieldValue(value string, isRelationship bool, fieldType string) interface{} {
	isNull := value == "" || value == "null" || value == "NaN" || value == "NULL"
	if isNull {
		if isRelationship && value == "" {
			return ""
		}

		return nil
	}

	if isRelationship {
		return value
	}

	if fieldType == "bool" && (value == "true" || value == "false") {
		return value == "true"
	}

	return value
}

// safeLink reports whether a link may be stored and shown: http, https and
// mailto, or one without a scheme. Any other scheme, javascript: above all,
// would run in the browser of whoever clicks it.
func safeLink(link string) bool {
	s := strings.ToLower(strings.TrimSpace(link))
	for _, scheme := range []string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(s, scheme) {
			return true
		}
	}

	i := strings.IndexAny(s, ":/?#")
	return i == -1 || s[i] != ':'
}

// Hydration is skipped intentionally: the frontend resolves single-select options
// from the nav data_base, avoiding 40k+ N+1 queries for large tables.
func (a *App) GetTasksByDateRange(ctx context.Context, workspaceID, tableID string, from, to string, filters model.FilterPayload, user model.User) (*model.WorkspaceTable, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) || !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGantt) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	from, fromOK := taskDay(from)
	to, toOK := taskDay(to)
	if !fromOK || !toOK || from == "" || to == "" {
		return nil, model.NewAppError("workspace.date_range_failed", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve table name",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.date_range_failed", http.StatusInternalServerError)
	}

	hidden := a.hiddenFieldsFor(user, workspaceID, tableID)
	filter, err := a.taskFilterSQL(ctx, workspaceID, tableID, tableName, withoutHiddenFilters(filters, hidden), user)
	if err != nil {
		tlog.Errorw("Failed to retrieve table column types for gantt filter",
			"table_id", tableID, "error", err,
		)
		return nil, model.NewAppError("workspace.date_range_failed", http.StatusInternalServerError)
	}

	filter = filter.And(a.rowScope(user, workspaceID, tableID))
	items, total, err := a.Store.Workspace.GetTasksByDateRange(ctx, tableName, from, to, filter, GanttTaskLimit)
	if err != nil {
		tlog.Errorw("Failed to retrieve tasks by date range",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.date_range_failed", http.StatusInternalServerError)
	}

	headers := []model.WorkspaceHeaders{
		{Name: "id"},
		{Name: "name"},
		{Name: "start_date"},
		{Name: "due_date"},
	}

	stripHiddenValues(items, hidden)

	return &model.WorkspaceTable{
		ID:       tableID,
		DataBase: items,
		Headers:  headers,
		Total:    total,
	}, nil
}

// GanttTaskLimit is how many tasks, nearest today, one Gantt request returns.
// The chart shows no more than this, and says so when there are more.
const GanttTaskLimit = 500

func (a *App) GetTasksByCalendarRange(ctx context.Context, workspaceID, tableID string, from, to string, filters model.FilterPayload, user model.User) (*model.WorkspaceTable, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) || !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewCalendar) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	from, fromOK := taskDay(from)
	to, toOK := taskDay(to)
	if !fromOK || !toOK || from == "" || to == "" {
		return nil, model.NewAppError("workspace.calendar_range_invalid", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve table name", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.calendar_range_failed", http.StatusInternalServerError)
	}

	hidden := a.hiddenFieldsFor(user, workspaceID, tableID)
	filter, err := a.taskFilterSQL(ctx, workspaceID, tableID, tableName, withoutHiddenFilters(filters, hidden), user)
	if err != nil {
		tlog.Errorw("Failed to retrieve table column types for calendar filter", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.calendar_range_failed", http.StatusInternalServerError)
	}

	filter = filter.And(a.rowScope(user, workspaceID, tableID))
	items, err := a.Store.Workspace.GetTasksByCalendarRange(ctx, tableName, from, to, filter)
	if err != nil {
		if !clientLeft(ctx) {
			tlog.Errorw("Failed to retrieve tasks by calendar range", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		}

		return nil, model.NewAppError("workspace.calendar_range_failed", http.StatusInternalServerError)
	}

	headers := []model.WorkspaceHeaders{
		{Name: "id"},
		{Name: "name"},
		{Name: "start_date"},
		{Name: "due_date"},
	}

	stripHiddenValues(items, hidden)

	return &model.WorkspaceTable{ID: tableID, DataBase: items, Headers: headers}, nil
}

// maxLinkedRecordIDs caps how many rows one request may look up by id.
const maxLinkedRecordIDs = 200

// GetLinkedRecordsLite returns one page of a linked table's rows as id and
// name, for a picker: those matching search, or the rows with the given ids,
// so a picker can show the name of a value it has not loaded.
func (a *App) GetLinkedRecordsLite(ctx context.Context, workspaceID, tableID, search string, ids []string, limit, offset int, user model.User) ([]map[string]interface{}, *model.AppError) {
	return a.linkedRecordsLite(ctx, workspaceID, tableID, search, ids, limit, offset, user, false)
}

// GetLinkedRecordsByName lists the rows as GetLinkedRecordsLite does, but by
// name when browsing too, as a form's own picker lists them.
func (a *App) GetLinkedRecordsByName(ctx context.Context, workspaceID, tableID, search string, ids []string, limit, offset int, user model.User) ([]map[string]interface{}, *model.AppError) {
	return a.linkedRecordsLite(ctx, workspaceID, tableID, search, ids, limit, offset, user, true)
}

func (a *App) linkedRecordsLite(ctx context.Context, workspaceID, tableID, search string, ids []string, limit, offset int, user model.User, byName bool) ([]map[string]interface{}, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionViewGrid) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if len(ids) > maxLinkedRecordIDs {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	if !a.canReadRowsOf(ctx, user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("GetLinkedRecordsLite: failed to get table name", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.linked_records_failed", http.StatusInternalServerError)
	}

	list := a.Store.Workspace.GetLinkedRecordsLite
	if byName {
		list = a.Store.Workspace.GetLinkedRecordsByName
	}

	items, err := list(ctx, tableName, search, ids, limit, offset, a.rowScope(user, workspaceID, tableID))
	if err != nil {
		tlog.Errorw("GetLinkedRecordsLite: failed to get records", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.linked_records_failed", http.StatusInternalServerError)
	}

	return items, nil
}

// canReadRowsOf answers for a table the user sees in Grid. The options of a
// single-select field go with the table the field belongs to: its parent
// table, or, for options that name none, the table of the field using them.
func (a *App) canReadRowsOf(ctx context.Context, user model.User, workspaceID, tableID string) bool {
	isOptions, err := a.Store.Workspace.IsTableSingleSelect(tableID)
	if err != nil {
		return false
	}

	if isOptions {
		optionsID := tableID
		tableID = a.Store.Workspace.GetTableParentID(optionsID)
		if tableID == "" {
			if tableID, _, err = a.Store.Workspace.GetOptionTableField(ctx, optionsID); err != nil {
				return false
			}
		}
	}

	return tableID != "" && a.canReadTable(ctx, user, workspaceID, tableID)
}

// kanbanSavedOrderLimit caps how many cards of a column's saved order decide
// the column's order; the rest follow by when they were created.
const kanbanSavedOrderLimit = 2000

// kanbanViewOrder is the part of a Kanban view's item_order the board is
// built from: the field it groups by and its columns, each with the cards
// in the order they were last arranged.
type kanbanViewOrder struct {
	Section string `json:"section"`
	Fields  []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Order []struct {
			ID any `json:"id"`
		} `json:"order"`
	} `json:"fields"`
}

// GetKanbanData returns a page of a Kanban view's board: each column's size
// and first cards or, when column is set, that column's size and the cards
// after the cursor, with the subtasks of those cards.
func (a *App) GetKanbanData(ctx context.Context, workspaceID, tableID, viewID, column, cursor string, limit int, filters model.FilterPayload, user model.User) (*model.KanbanPage, *model.AppError) {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return nil, appErr
	}

	if !a.canReadTable(ctx, user, workspaceID, tableID) || !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	var after *taskCursor
	if column != "" {
		var appErr *model.AppError
		if after, appErr = decodeTaskCursor(cursor); appErr != nil {
			return nil, appErr
		}
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	failed := func(msg string, err error) (*model.KanbanPage, *model.AppError) {
		if !clientLeft(ctx) {
			tlog.Errorw("GetKanbanData: "+msg, "table_id", tableID, "view_id", viewID, "error", err)
		}

		return nil, model.NewAppError("workspace.kanban_data_failed", http.StatusInternalServerError)
	}

	view, err := a.Store.Workspace.GetView(ctx, viewID)
	if err != nil || view.TableID != tableID {
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	}

	var order kanbanViewOrder
	if err := json.Unmarshal([]byte(view.TaskOrder), &order); err != nil {
		return failed("failed to read the view's order", err)
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return failed("failed to get table name", err)
	}

	if hasSection, err := a.Store.Workspace.TableHasColumn(tableName, order.Section); err != nil {
		return failed("failed to check the grouped field", err)
	} else if !hasSection {
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	}

	// A board grouped by a field kept from the user would show its values by
	// the column a card sits in.
	hidden := a.hiddenFieldsFor(user, workspaceID, tableID)
	if hidden[order.Section] {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return failed("failed to get columns", err)
	}

	filter, err := a.taskFilterSQL(ctx, workspaceID, tableID, tableName, withoutHiddenFilters(filters, hidden), user)
	if err != nil {
		return failed("failed to build filter", err)
	}

	filter = filter.And(a.rowScope(user, workspaceID, tableID))
	cards := filter.And(model.SQLFilter{SQL: kanbanCardsSQL})

	allGroups := kanbanColumnFilters(order)
	var columns []int
	var groups []model.SQLFilter
	for i, field := range order.Fields {
		if column == "" || column == field.ID {
			columns = append(columns, i)
			groups = append(groups, allGroups[i])
		}
	}

	counts, err := a.Store.Workspace.CountTasksAcrossTables(ctx, []model.TaskSource{{TableID: tableID, TableName: tableName, Filter: cards}}, groups)
	if err != nil {
		return failed("failed to count cards", err)
	}

	page := &model.KanbanPage{Columns: []model.KanbanColumnPage{}, Subtasks: []map[string]interface{}{}}
	var shown []map[string]interface{}
	for n, i := range columns {
		field := order.Fields[i]
		result := model.KanbanColumnPage{ID: field.ID, Total: counts[n], Tasks: []map[string]interface{}{}}

		if counts[n] > 0 {
			saved := make([]string, 0, min(len(field.Order), kanbanSavedOrderLimit))
			for _, o := range field.Order {
				if len(saved) == kanbanSavedOrderLimit {
					break
				}

				if id := fmt.Sprint(o.ID); o.ID != nil && id != "" {
					saved = append(saved, id)
				}
			}

			result.Tasks, result.Next, err = a.kanbanColumnPage(ctx, tableName, cards.And(groups[n]), saved, after, limit)
			if err != nil {
				return failed("failed to get cards", err)
			}
		}

		shown = append(shown, result.Tasks...)
		page.Columns = append(page.Columns, result)
	}

	if len(shown) > 0 {
		parents := make([]any, 0, len(shown))
		for _, task := range shown {
			parents = append(parents, task["id"])
		}

		subtasks, err := a.Store.Workspace.GetTableRowsFiltered(ctx, tableName,
			filter.And(model.SQLFilter{SQL: "main.parent_task_id IN (" + sqlPlaceholderList(len(parents)) + ")", Args: parents}))
		if err != nil {
			return failed("failed to get subtasks", err)
		}

		if subtasks != nil {
			page.Subtasks = subtasks
		}
	}

	rows := append(shown, page.Subtasks...)
	headers := a.buildTableHeaders(tableID, colTypes, true, true)
	a.withCalculatedValues(a.withRollupViewer(ctx, user, workspaceID), tableID, headers, rows)
	a.hydrateKanbanRows(ctx, tableID, colTypes, rows)
	stripHiddenValues(rows, hidden)
	a.restrictLinkedItems(ctx, rows, headers, user, workspaceID)
	return page, nil
}

// kanbanColumnPage returns the cards of a column that follow the cursor, at
// most limit of them, and the cursor for the page after them. The cards in
// the column's saved order come first, in that order, then the rest by when
// they were created.
func (a *App) kanbanColumnPage(ctx context.Context, tableName string, cards model.SQLFilter, saved []string, after *taskCursor, limit int) ([]map[string]interface{}, string, error) {
	first := saved
	switch {
	case after != nil && after.Saved != nil:
		// A card dragged out of the saved order since the page before is
		// found by where it was.
		pos := slices.Index(saved, after.ID)
		if pos < 0 {
			pos = max(-1, min(*after.Saved, len(saved)-1))
		}

		first = saved[pos+1:]
		cards = cards.And(notInFilter("main.id", saved[:pos+1]))

	case after != nil:
		first = nil
		cards = cards.And(notInFilter("main.id", saved)).And(after.after("main.created_at"))
	}

	rows, err := a.Store.Workspace.GetTableRowsPage(ctx, tableName, cards, first, limit+1)
	if err != nil || len(rows) <= limit {
		return rows, "", err
	}

	rows = rows[:limit]
	last := rows[limit-1]
	next := taskCursor{ID: fmt.Sprint(last["id"])}
	if pos := slices.Index(saved, next.ID); pos >= 0 {
		next.Saved = &pos
	} else {
		next.Value = cursorValue(last["created_at"])
	}

	return rows, next.encode(), nil
}

// kanbanColumnFilters returns the condition for each of a board's columns.
// The Unassigned column, id "0" or named Unassigned, holds cards with no
// value in the grouped field or one that is none of the other columns.
func kanbanColumnFilters(order kanbanViewOrder) []model.SQLFilter {
	section := "main.`" + strings.ReplaceAll(order.Section, "`", "``") + "`"
	unassigned := func(i int) bool { return order.Fields[i].ID == "0" || order.Fields[i].Name == "Unassigned" }
	var others []any
	for i, f := range order.Fields {
		if !unassigned(i) {
			others = append(others, f.ID)
		}
	}

	filters := make([]model.SQLFilter, len(order.Fields))
	for i, f := range order.Fields {
		switch {
		case !unassigned(i):
			filters[i] = model.SQLFilter{SQL: section + " = ?", Args: []any{f.ID}}
		case len(others) == 0:
			filters[i] = model.SQLFilter{SQL: "1 = 1"}
		default:
			filters[i] = model.SQLFilter{
				SQL:  "(" + section + " IS NULL OR " + section + " = '' OR " + section + " NOT IN (" + sqlPlaceholderList(len(others)) + "))",
				Args: others,
			}
		}
	}

	return filters
}

// hydrateKanbanRows fills in the linked fields Kanban cards show and drops
// the description, which cards do not show and which can be large.
// Single-select options come from the workspace navigation instead.
func (a *App) hydrateKanbanRows(ctx context.Context, tableID string, colTypes []*sql.ColumnType, items []map[string]interface{}) {
	if len(items) > 0 {
		headers := a.buildTableHeaders(tableID, colTypes, true, true)

		taskIDs := make([]string, 0, len(items))
		for _, item := range items {
			if id, _ := item["id"].(string); id != "" {
				taskIDs = append(taskIDs, id)
			}
		}

		type linkedResult struct {
			name      string
			linkedMap map[string][]model.LinkedItem
		}

		results := make(chan linkedResult, len(headers))
		var wg sync.WaitGroup

		for _, h := range headers {
			if h.LinkedID == "" || h.SingleSelect {
				continue
			}

			if h.HeaderUsage == "assignee" || h.HeaderUsage == "default_assignee" {
				continue
			}

			wg.Add(1)
			go func(h model.WorkspaceHeaders) {
				defer wg.Done()
				lm, err := a.Store.Workspace.GetLinkedIDsBatch(ctx, h.LinkedID, taskIDs)
				if err == nil && lm != nil {
					results <- linkedResult{name: h.Name, linkedMap: lm}
				}
			}(h)
		}

		go func() { wg.Wait(); close(results) }()

		for r := range results {
			for i, item := range items {
				taskID, _ := item["id"].(string)
				if links, ok := r.linkedMap[taskID]; ok {
					items[i][r.name] = links
				}
			}
		}
	}

	for i := range items {
		delete(items[i], "description")
	}
}

func (a *App) buildKanbanViewOrder(ctx context.Context, tableID, groupField string) (string, *model.AppError) {
	// Column structure only, no tasks; tasks load lazily when the kanban view opens.
	section := groupField

	linkedTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, section)
	if err != nil {
		tlog.Errorw("Failed to get linked table for kanban view",
			"table_id", tableID,
			"section", section,
			"error", err,
		)
		return "", model.NewAppError("workspace.view_create_failed", http.StatusInternalServerError)
	}

	linkedTableName, err := a.Store.Workspace.GetTableName(linkedTableID)
	if err != nil {
		tlog.Errorw("Failed to get linked table name for kanban view",
			"linked_table_id", linkedTableID,
			"error", err,
		)
		return "", model.NewAppError("workspace.view_create_failed", http.StatusInternalServerError)
	}

	statusOptions, err := a.Store.Workspace.GetKanbanStatusOptions(linkedTableName)
	if err != nil {
		tlog.Errorw("Failed to get kanban status options",
			"linked_table_name", linkedTableName,
			"error", err,
		)
		return "", model.NewAppError("workspace.view_create_failed", http.StatusInternalServerError)
	}

	fieldMap := make(map[string]map[string]interface{})
	var unassignedField map[string]interface{}

	for _, opt := range statusOptions {
		field := map[string]interface{}{
			"id":           opt.ID,
			"name":         opt.Name,
			"display_name": "",
			"width":        "300",
			"color":        opt.Color,
			"order":        []map[string]interface{}{},
			"visible":      true,
		}
		if opt.ID == "0" || opt.Name == "Unassigned" {
			unassignedField = field
			continue
		}

		fieldMap[opt.Name] = field
	}

	statusOrder := []string{"Completed", "Cancelled"}
	var fieldArray []map[string]interface{}
	for _, s := range statusOrder {
		if field, ok := fieldMap[s]; ok {
			fieldArray = append(fieldArray, field)
			delete(fieldMap, s)
		}
	}

	for _, field := range fieldMap {
		fieldArray = append(fieldArray, field)
	}

	if unassignedField == nil {
		unassignedField = map[string]interface{}{
			"id":      "0",
			"name":    "Unassigned",
			"width":   "300",
			"color":   "#000000",
			"order":   []map[string]interface{}{},
			"visible": true,
		}
	}

	fieldArray = append(fieldArray, unassignedField)

	viewOrder := map[string]interface{}{
		"section": section,
		"fields":  fieldArray,
	}
	viewOrderJSON, err := json.Marshal(viewOrder)
	if err != nil {
		tlog.Errorw("Failed to marshal kanban view order", "table_id", tableID, "error", err)
		return "", model.NewAppError("workspace.view_create_failed", http.StatusInternalServerError)
	}

	return string(viewOrderJSON), nil
}

func (a *App) UpdateView(ctx context.Context, itemID string, workspaceID string, tableID string, order string, name string, user model.User) (*model.WorkspaceView, *model.AppError) {
	if appErr := a.requireViewAccess(ctx, user.ID, itemID); appErr != nil {
		return nil, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	current, err := a.Store.Workspace.GetView(ctx, itemID)
	if err != nil || current.TableID != tableID || current.WorkspaceID != workspaceID {
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	}
	// The view's own type decides how its order is saved, not the caller.
	viewType := current.ViewType
	if name == "" {
		name = current.Name
	}

	if !strings.EqualFold(name, current.Name) {
		exists, err := a.Store.Workspace.ViewExistsByName(tableID, name)
		if err != nil {
			tlog.Errorw("Failed to check view name",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"view_id", itemID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.view_update_failed", http.StatusInternalServerError)
		}

		if exists {
			return nil, model.NewAppError("workspace.view_already_exists", http.StatusConflict)
		}
	}

	switch {
	case order == "":
		// A rename: the view keeps its columns, filters and card order.
		err = a.Store.Workspace.UpdateViewName(itemID, workspaceID, tableID, name)
		order = current.TaskOrder
	case viewType == "kanban":
		if !json.Valid([]byte(order)) {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}

		order, err = a.Store.Workspace.ChangeViewOrder(ctx, itemID, workspaceID, tableID, func(stored string) (string, error) {
			return mergeKanbanColumns(stored, order)
		})
		if err == nil {
			err = a.Store.Workspace.UpdateViewName(itemID, workspaceID, tableID, name)
		}
	default:
		if viewType == "grid" {
			if dropsNameColumn(order) {
				return nil, nameColumnRequired()
			}

			order = withNameColumn(withOmittedColumns(current.TaskOrder, order))
		}

		_, err = a.Store.Workspace.UpdateView(itemID, workspaceID, tableID, order, name, viewType)
	}

	if err != nil {
		tlog.Errorw("Failed to update view",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"view_id", itemID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.view_update_failed", http.StatusInternalServerError)
	}

	view := &model.WorkspaceView{
		ID:          itemID,
		WorkspaceID: workspaceID,
		TableID:     tableID,
		ViewType:    viewType,
		Name:        name,
		TaskOrder:   order,
	}
	if viewType == "kanban" {
		view.TaskOrder = withoutPlacedCards(order)
		a.publishKanbanColumns(ctx, workspaceID, tableID, itemID, view.TaskOrder)
	}

	if name != current.Name {
		a.publishViewRenamed(ctx, workspaceID, tableID, itemID, viewType, name)
	}

	return view, nil
}

// publishKanbanColumns tells a Kanban view's viewers its columns changed:
// their names, colours, widths, visibility or order. Where cards sit is
// published card by card as they move.
func (a *App) publishKanbanColumns(ctx context.Context, workspaceID, tableID, viewID, order string) {
	a.publishViewChange(ctx, viewID, projectChange{kind: "KANBAN_COLUMNS", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"view_id": viewID, "order": order}})
}

func (a *App) SetViewPublic(ctx context.Context, user model.User, workspaceID, tableID, viewID string, isPublic bool) *model.AppError {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	before, beforeErr := a.viewAudience(ctx, viewID)
	if err := a.Store.Workspace.UpdateViewPublic(viewID, workspaceID, tableID, isPublic); err != nil {
		tlog.Errorw("Failed to set view visibility", "view_id", viewID, "error", err)
		return model.NewAppError("workspace.view_update_failed", http.StatusInternalServerError)
	}

	if beforeErr == nil {
		a.publishViewAccessChange(ctx, workspaceID, tableID, viewID, before)
	}

	return nil
}

func (a *App) GetViewShares(user model.User, workspaceID, viewID string) ([]string, *model.AppError) {
	if appErr := a.requireViewAccess(context.Background(), user.ID, viewID); appErr != nil {
		return nil, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ids, err := a.Store.Workspace.GetViewSharedUserIDs(viewID)
	if err != nil {
		tlog.Errorw("Failed to get view shares", "view_id", viewID, "error", err)
		return nil, model.NewAppError("workspace.view_shares_get_failed", http.StatusInternalServerError)
	}

	return ids, nil
}

func (a *App) SetViewShares(ctx context.Context, user model.User, workspaceID, tableID, viewID string, userIDs []string) *model.AppError {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	before, beforeErr := a.viewAudience(ctx, viewID)
	// Setting shares also marks the view as private automatically.
	if err := a.Store.Workspace.UpdateViewPublic(viewID, workspaceID, tableID, false); err != nil {
		tlog.Errorw("Failed to mark view private", "view_id", viewID, "error", err)
		return model.NewAppError("workspace.view_update_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.UpdateViewShares(viewID, workspaceID, userIDs); err != nil {
		tlog.Errorw("Failed to set view shares", "view_id", viewID, "error", err)
		return model.NewAppError("workspace.view_shares_set_failed", http.StatusInternalServerError)
	}

	if beforeErr == nil {
		a.publishViewAccessChange(ctx, workspaceID, tableID, viewID, before)
	}

	return nil
}

func (a *App) optionTableField(ctx context.Context, tableID string) (string, string, error) {
	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	return a.Store.Workspace.GetOptionTableField(dbCtx, tableID)
}

func (a *App) isBuiltInStatus(tableID string, fieldName string, optionID string) (bool, error) {
	if fieldName != "status" {
		return false, nil
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return false, err
	}

	name, err := a.Store.Workspace.GetTaskFieldValue(tableName, optionID, "name")
	if err != nil {
		return false, err
	}

	isBuiltIn := name == "Completed" || name == "Cancelled"

	return isBuiltIn, nil
}

func (a *App) canManageOptions(user model.User, workspaceID string, parentTableID string) bool {
	if a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) {
		return true
	}

	return a.CanPerformRowAction(user, workspaceID, parentTableID, model.PermissionCreateFields, model.PermissionCreateFields)
}

func (a *App) requireOptionTableOf(ctx context.Context, tableID string, optionTableID string) *model.AppError {
	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	isOption, err := a.Store.Workspace.IsOptionTableOf(dbCtx, tableID, optionTableID)
	if err != nil {
		tlog.Errorw("Failed to check the option table", "table_id", tableID, "linked_table_id", optionTableID, "error", err)
		return model.NewAppError("workspace.single_select_update_failed", http.StatusInternalServerError)
	}

	if !isOption {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return nil
}

func (a *App) UpdateWorkspaceSingleSelectName(ctx context.Context, workspaceID string, tableID string, taskID string, field string, value string, user model.User, LinkedTableID string) (*map[string]interface{}, *model.AppError) {
	if !a.canManageOptions(user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, LinkedTableID); appErr != nil {
		return nil, appErr
	}

	if isOptions, err := a.Store.Workspace.IsTableSingleSelect(LinkedTableID); err != nil || !isOptions {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	appErr := a.requireOptionTableOf(ctx, tableID, LinkedTableID)
	if appErr != nil {
		return nil, appErr
	}

	linkedTableName, err := a.Store.Workspace.GetTableName(LinkedTableID)
	if err != nil {
		tlog.Errorw("Failed to get linked table name for rename",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"linked_table_id", LinkedTableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.single_select_update_failed", http.StatusInternalServerError)
	}

	oldName, err := a.Store.Workspace.GetTaskFieldValue(linkedTableName, taskID, "name")
	if err != nil {
		tlog.Errorw("Failed to get current option name for rename",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.single_select_update_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.RenameTaskAndKanbanSectionTx(workspaceID, tableID, taskID, field, value, oldName, linkedTableName, LinkedTableID); err != nil {
		tlog.Errorw("Failed to rename single select option",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.single_select_update_failed", http.StatusInternalServerError)
	}

	a.storeOptionReadersAgain(ctx, workspaceID, LinkedTableID)

	result := map[string]interface{}{
		"task_id":  taskID,
		"old_name": oldName,
		"new_name": value,
	}

	a.publishProjectChange(ctx, projectChange{kind: "UPDATE_SINGLE_SELECT_HEADER_NAME", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": result, "payload": map[string]any{
			"workspace_id": workspaceID, "table_id": tableID, "task_id": taskID,
			"field": field, "value": value, "linked_table_id": LinkedTableID,
		}}, revealsField: field})
	return &result, nil
}

func (a *App) UpdateWorkspaceTask(ctx context.Context, workspaceID string, tableID string, taskID string, field string, value string, user model.User, fieldID string, override bool) (*map[string]interface{}, *model.AppError) {
	parentID, optionField, err := a.optionTableField(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to check the option table", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	isOption := parentID != ""

	if isOption && !a.canManageOptions(user, workspaceID, parentID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if !isOption && !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireEditableField(user, workspaceID, tableID, field); appErr != nil {
		return nil, appErr
	}

	if !isOption {
		if appErr := a.requireRuleFieldKept(user, workspaceID, tableID, field, []string{value}); appErr != nil {
			return nil, appErr
		}
	}

	locked, lerr := a.Store.Workspace.IsFieldLocked(ctx, tableID, taskID, field)
	if lerr != nil {
		tlog.Errorw("Failed to check field lock", "table_id", tableID, "task_id", taskID, "field", field, "error", lerr)
		return nil, model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	if locked && (!override || !a.canEditLockedFields(user, workspaceID, tableID)) {
		return nil, model.NewAppError("workspace.field_locked", http.StatusForbidden)
	}

	if field == "name" && value == "" {
		return nil, model.NewAppError("workspace.task_name_empty", http.StatusBadRequest)
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to get table name for task update",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	if !a.writableColumn(ctx, tableName, field) {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if isOption && field == "name" {
		builtIn, err := a.isBuiltInStatus(tableID, optionField, taskID)
		if err != nil {
			tlog.Errorw("Failed to get current task name",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"task_id", taskID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
		}

		if builtIn {
			return nil, model.NewAppError("workspace.task_update_protected", http.StatusBadRequest)
		}
	}

	linkedTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, field)
	if err != nil {
		tlog.Errorw("Failed to check field relationship",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"field", field,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	isRelationship := linkedTableID != ""

	fieldType, err := a.Store.Workspace.GetFieldType(ctx, tableID, field)
	if err != nil {
		tlog.Errorw("Failed to check the field's type", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	if fieldType == "url" && value != "" && !safeLink(value) {
		return nil, model.NewAppError("workspace.task_url_invalid", http.StatusBadRequest)
	}

	if (fieldType == "link" || fieldType == "master link") && value != "" && !validLinkID(value) {
		return nil, model.NewAppError("workspace.task_link_value_invalid", http.StatusBadRequest)
	}

	if (fieldType == "number" || fieldType == "decimal") && strings.EqualFold(value, "NaN") {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if field == "start_date" || field == "due_date" || fieldType == "date" || fieldType == "default_date" {
		day, ok := taskDay(value)
		if !ok {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}

		if field == "start_date" || field == "due_date" {
			if appErr := a.checkTaskDatesInOrder(tableName, taskID, field, day); appErr != nil {
				return nil, appErr
			}
		}

		value = day
	}

	typedValue := resolveTaskFieldValue(value, isRelationship, fieldType)

	if value != "" {
		isPerson, err := a.isPersonField(tableID, field)
		if err != nil {
			tlog.Errorw("Failed to check the field's type", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
			return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
		}

		if isPerson {
			members, err := a.Store.Workspace.GetMemberUserIDs(ctx, workspaceID, []string{value})
			if err != nil {
				tlog.Errorw("Failed to check the assignee's membership", "workspace_id", workspaceID, "user_id", value, "error", err)
				return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
			}

			if len(members) == 0 {
				return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
			}
		}
	}

	isKanbanField := false
	if linkedTableID != "" {
		isKanbanField, err = a.Store.Workspace.IsTableSingleSelect(linkedTableID)
		if err != nil {
			tlog.Errorw("Failed to check kanban field type",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"field", field,
				"error", err,
			)
			return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
		}
	}

	if isKanbanField && value != "" && value != "0" {
		options, err := a.Store.Workspace.GetSingleSelectOptions(ctx, linkedTableID, []string{value})
		if err != nil {
			tlog.Errorw("Failed to check the chosen option", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
			return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
		}

		if options[value] == nil {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}
	}

	hasUpdatedAt, err := a.Store.Workspace.TableHasColumn(tableName, "updated_at")
	if err != nil {
		tlog.Errorw("Failed to check table schema",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	syncColors := field == "color" && typedValue != nil

	// A row rule reads the assignee or a picked option or record, so a
	// change to one may move the row into or out of what a member sees.
	movesRow := field == "assignee" || isRelationship

	var viewersBefore map[string]bool
	if movesRow {
		viewersBefore = a.scopedViewers(ctx, workspaceID, tableID, []string{taskID})[taskID]
	}

	locksRow := false
	guard := model.RowWriteGuard{RespectLocks: !override || !a.canEditLockedFields(user, workspaceID, tableID)}
	if field == "status" {
		current := ""
		if row, err := a.Store.Workspace.GetTableRowByID(tableName, taskID); err == nil && row != nil {
			current, _ = row["status"].(string)
		}

		allowed, locks := a.statusMoveAllowed(user, workspaceID, tableID, current, value)
		if !allowed {
			return nil, model.NewAppError("workspace.status_move_not_allowed", http.StatusForbidden)
		}

		locksRow = locks
		guard.StatusFrom = &current
	}

	workspaceTask, err := a.Store.Workspace.UpdateTaskTx(ctx, workspaceID, tableID, taskID, field, value, typedValue, hasUpdatedAt, isKanbanField, syncColors, guard, user.ID)
	switch {
	case errors.Is(err, model.ErrFieldLocked):
		return nil, model.NewAppError("workspace.field_locked", http.StatusForbidden)
	case errors.Is(err, model.ErrRowChanged):
		return nil, model.NewAppError("workspace.row_changed", http.StatusConflict)
	case errors.Is(err, model.ErrFieldKeptByRules):
		return nil, model.NewAppError("workspace.field_kept_by_rules", http.StatusConflict)
	case errors.Is(err, model.ErrDocumentClosed):
		return nil, model.NewAppError("workspace.document_closed", http.StatusConflict)
	case errors.Is(err, model.ErrValueRejected):
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	case err != nil:
		tlog.Errorw("Failed to update task", "workspace_id", workspaceID, "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)
	}

	if isOption && field == "name" {
		a.storeOptionReadersAgain(ctx, workspaceID, tableID)
	}

	if locksRow {
		a.lockRowOnArrival(ctx, workspaceID, tableID, taskID)
		// The grid that moved the row shows its locks from the answer.
		if locked, err := a.Store.Workspace.GetLockedFieldsForRows(ctx, tableID, []string{taskID}); err == nil && workspaceTask != nil {
			(*workspaceTask)["locked_fields"] = locked[taskID]
		}
	}

	switch {
	case field == "assignee":
		a.publishTaskUpdate(ctx, workspaceID, tableID, taskID, viewersBefore)
	case movesRow:
		// Rollups may read the option or record itself, so everyone gets the
		// rows that read this one, not only those whose view changed.
		a.publishTaskUpdate(ctx, workspaceID, tableID, taskID, viewersBefore)
		a.publishRollupParents(withPublishAccess(ctx), workspaceID, a.rollupParentsOf(ctx, tableID, []string{taskID}))
	default:
		a.publishTaskRow(ctx, "task_updated", workspaceID, tableID, taskID)
	}

	a.publishDocuments(ctx, workspaceID, tableID, []string{taskID})

	if field == "status" {
		var assignee *model.WorkspaceMember
		if tableName, err := a.Store.Workspace.GetTableName(tableID); err == nil {
			if assigneeUserID, err := a.Store.Workspace.GetTaskAssigneeID(tableName, taskID); err == nil && assigneeUserID != "" {
				assignee, _ = a.Store.Workspace.GetMemberByUserID(workspaceID, assigneeUserID)
			}
		}

		workspaceTaskName, err := a.Store.Workspace.GetTaskNameByID(workspaceID, tableID, taskID)
		if err != nil {
			tlog.Errorw("Failed to get task name for notification",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"task_id", taskID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.task_name_failed", http.StatusInternalServerError)
		}

		var statusName string
		if value != "" && value != "0" {
			linkedTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, "status")
			if err != nil {
				tlog.Errorw("Failed to get status linked table for notification",
					"workspace_id", workspaceID,
					"table_id", tableID,
					"error", err,
				)
				return nil, model.NewAppError("workspace.task_status_name_failed", http.StatusInternalServerError)
			}

			statusTableName, err := a.Store.Workspace.GetTableName(linkedTableID)
			if err != nil {
				tlog.Errorw("Failed to get status table name for notification",
					"workspace_id", workspaceID,
					"table_id", tableID,
					"error", err,
				)
				return nil, model.NewAppError("workspace.task_status_name_failed", http.StatusInternalServerError)
			}

			statusName, err = a.Store.Workspace.GetStatusNameByID(statusTableName, value)
			if err != nil {
				tlog.Errorw("Failed to get status name for notification",
					"workspace_id", workspaceID,
					"table_id", tableID,
					"error", err,
				)
				return nil, model.NewAppError("workspace.task_status_name_failed", http.StatusInternalServerError)
			}
		}

		mainViewID, err := a.Store.Workspace.GetMainViewByTableID(workspaceID, tableID)
		if err != nil {
			tlog.Errorw("Failed to get main view for notification",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.task_main_view_failed", http.StatusInternalServerError)
		}

		if assignee != nil && assignee.UserID != "" {
			a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_TASK_STATUS_CHANGED, map[string]interface{}{
				"userID":       assignee.UserID,
				"taskName":     *workspaceTaskName,
				"value":        value,
				"statusName":   statusName,
				"changedField": "status",
				"tableID":      tableID,
				"taskID":       taskID,
				"viewID":       mainViewID,
			})

			a.RecordActivity(user.ID, model.AppProjects, model.ActivityTaskStatusChanged, tableID, taskID, map[string]any{
				"workspaceID": workspaceID,
				"AddedUser":   assignee.UserID,
				"taskName":    *workspaceTaskName,
				"newStatus":   statusName,
				"tableID":     tableID,
				"taskID":      taskID,
				"viewID":      mainViewID,
			})
		}
	}

	if workspaceTask != nil {
		a.withViewerCalculations(ctx, user, workspaceID, tableID, []map[string]any{*workspaceTask})
	}

	stripHiddenTaskValues(workspaceTask, a.hiddenFieldsFor(user, workspaceID, tableID))

	return workspaceTask, nil
}

func (a *App) AddFieldValue(ctx context.Context, workspaceID string, tableID string, name string, field string, user model.User) (*model.TaskOrderField, *model.AppError) {
	linkedTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, field)
	if err != nil {
		tlog.Errorw("Failed to get linked table ID",
			"table_id", tableID,
			"field", field,
			"error", err,
		)
		return nil, model.NewAppError("workspace.field_value_add_failed", http.StatusInternalServerError)
	}

	if linkedTableID == "" {
		return nil, model.NewAppError("workspace.relationship_not_found", http.StatusNotFound)
	}

	if !a.canManageOptions(user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	tableName, err := a.Store.Workspace.GetTableName(linkedTableID)
	if err != nil {
		tlog.Errorw("Failed to get linked table name",
			"linked_table_id", linkedTableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.linked_table_not_found", http.StatusNotFound)
	}

	options, err := a.Store.Workspace.GetKanbanStatusOptions(tableName)
	if err != nil {
		tlog.Errorw("Failed to get existing field values",
			"table_name", tableName,
			"error", err,
		)
		return nil, model.NewAppError("workspace.field_value_add_failed", http.StatusInternalServerError)
	}

	for _, opt := range options {
		if opt.Name == name {
			return nil, model.NewAppError("workspace.field_value_already_exists", http.StatusConflict)
		}
	}

	value, err := a.Store.Workspace.CreateFieldValue(workspaceID, tableID, linkedTableID, tableName, name, field, model.NewID(), "#16a34a")
	if err != nil {
		tlog.Errorw("Failed to add field value",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.field_value_add_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "NEW_KANBAN_SECTION_ADDED", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": value, "field": field, "parent_table_id": linkedTableID}})

	return value, nil
}

// Unlike the single select type, this limits an existing link field to one
// record without recreating it. force confirms discarding links from rows
// holding more than one; it is ignored when turning the limit off.
func (a *App) SetFieldSingleLink(ctx context.Context, workspaceID string, tableID string, field string, singleLink bool, force bool, user model.User) (*model.SingleLinkUpdateResult, *model.AppError) {
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionEditFields, model.PermissionEditFields) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	linkedTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, field)
	if err != nil {
		tlog.Errorw("Failed to look up linked table", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
		return nil, model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	if linkedTableID == "" {
		return nil, model.NewAppError("workspace.relationship_not_found", http.StatusNotFound)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	if !singleLink {
		if appErr := a.checkLinkNotInRules(ctx, tableID, field); appErr != nil {
			return nil, appErr
		}
	}

	if singleLink {
		affected, err := a.Store.Workspace.CountMultiLinkedRows(ctx, workspaceID, tableID, field)
		if err != nil {
			tlog.Errorw("Failed to count multi-linked rows", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
			return nil, model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
		}

		if affected > 0 {
			if !force {
				return &model.SingleLinkUpdateResult{NeedsConfirmation: true, AffectedRows: affected}, nil
			}

			err := a.Store.Workspace.TruncateMultiLinkedRows(ctx, workspaceID, tableID, field)
			if errors.Is(err, model.ErrDocumentClosed) {
				return nil, model.NewAppError("workspace.document_closed", http.StatusConflict)
			}

			if err != nil {
				tlog.Errorw("Failed to truncate multi-linked rows", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
				return nil, model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
			}
		}
	}

	if err := a.Store.Workspace.UpdateRelationshipSingleLink(ctx, workspaceID, tableID, field, singleLink); err != nil {
		tlog.Errorw("Failed to update field single_link", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
		return nil, model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "FIELD_SINGLE_LINK_UPDATED", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"field": field, "single_link": singleLink}})

	return &model.SingleLinkUpdateResult{}, nil
}

// GetWorkspaceLinkedTaskData returns the option a task's single-select field
// holds, read from the option table the field on the task's table points to.
func (a *App) GetWorkspaceLinkedTaskData(tableID, field, optionID string) (*model.TaskOrderField, *model.AppError) {
	optionTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, field)
	if err != nil || optionTableID == "" {
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	}

	workspaceTask, err := a.Store.Workspace.GetLinkedTaskData(optionTableID, optionID)
	if err != nil {
		tlog.Errorw("Failed to retrieve linked task data",
			"table_id", tableID,
			"field", field,
			"option_id", optionID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.linked_task_data_failed", http.StatusInternalServerError)
	}

	return workspaceTask, nil
}

// GetTaskPageNumber returns the 1-based page of the grid that shows a task,
// which is the page of the branch it is in.
func (a *App) GetTaskPageNumber(ctx context.Context, workspaceID, tableID, taskID string, limit int, filters model.FilterPayload, user model.User) (int, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return 1, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	hidden := a.hiddenFieldsFor(user, workspaceID, tableID)
	filters = withoutHiddenFilters(filters, hidden)

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return 1, model.NewAppError("workspace.task_page_retrieval_failed", http.StatusInternalServerError)
	}
	// Build the filter using the same approach as GetFilteredTableData so positions match fetchPage.
	var filter model.SQLFilter
	var headers []model.WorkspaceHeaders
	colTypes, cErr := a.Store.Workspace.GetTableColumnTypes(tableName)
	filtered := len(filters.FlatFilters) > 0 || len(filters.Groups) > 0
	if cErr == nil && (filtered || len(filters.Sort) > 0) {
		headers = withoutHiddenHeaders(a.buildTableHeaders(tableID, colTypes, false, true), hidden)
		filters = a.withoutUnseenLinkNames(ctx, user, workspaceID, headers, filters)
		a.markTypedHeaders(ctx, tableID, tableName, headers)
		a.withRollupSQL(ctx, a.rollupViewerOf(user, workspaceID), tableID, headers, filters)
	}

	if cErr == nil && filtered {
		filter = a.filterSQLForHeaders(tableID, headers, filters, a.filterLocation(filters, user))
	}

	var linkedSort map[string]string
	if len(filters.Sort) > 0 {
		names, _ := a.Store.Workspace.GetTableNamesByIDs(collectLinkedTableIDs(headers))
		linkedSort = linkSortExprs(headers, names)
	}

	sortSQL := a.gridOrder(ctx, tableID, filters.Sort, columnSet(colTypes), calculatedSet(headers), linkedSort, sortOrders(headers))
	access := a.rowScope(user, workspaceID, tableID)

	q := &gridQuery{tableName: tableName, headers: headers, access: access, filter: filter, sort: filters.Sort}
	roots, _, sortedHere, err := a.rootsSortedHere(a.withRollupViewer(ctx, user, workspaceID), tableID, q, sortSQL)

	position := 0
	switch {
	case err != nil:
	case sortedHere:
		position = a.branchPlace(roots, tableName, taskID)
	default:
		position, err = a.Store.Workspace.GetBranchPosition(ctx, tableName, taskID, access, filter, sortSQL)
	}

	if err != nil || position <= 0 {
		return 1, nil
	}

	if limit < 1 {
		limit = 100
	}

	return (position-1)/limit + 1, nil
}

// GetTableStatusTypes returns a table's status options and the ids of those
// that count as Done or Closed, to a user who may read the table.
func (a *App) GetTableStatusTypes(ctx context.Context, workspaceID, tableID string, user model.User) ([]string, []map[string]string, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	failed := model.NewAppError("workspace.status_types_retrieval_failed", http.StatusInternalServerError)

	doneIDs, err := a.doneStatusIDs(tableID)
	if err != nil {
		tlog.Errorw("Failed to get status types", "table_id", tableID, "error", err)
		return nil, nil, failed
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	options, err := a.Store.Workspace.GetStatusOptions(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to get status options", "table_id", tableID, "error", err)
		return nil, nil, failed
	}

	if options == nil {
		options = []map[string]string{}
	}

	return doneIDs, options, nil
}

func (a *App) GetItemForTableByID(ctx context.Context, workspaceID, tableID, itemID string, user model.User) (map[string]interface{}, []model.WorkspaceHeaders, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, itemID); appErr != nil {
		return nil, nil, appErr
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, nil, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	item, err := a.Store.Workspace.GetTableRowByID(tableName, itemID)
	if err != nil {
		return nil, nil, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	if item == nil {
		return nil, nil, model.NewAppError("workspace.item_not_found", http.StatusNotFound)
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, nil, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	headers := a.buildTableHeaders(tableID, colTypes, false, true)
	a.withCalculatedValues(a.withRollupViewer(ctx, user, workspaceID), tableID, headers, []map[string]interface{}{item})

	// hydrate single item
	id, _ := item["id"].(string)
	for _, header := range headers {
		if !header.SingleSelect && header.LinkedID != "" && id != "" {
			if linkedIDs, err := a.Store.Workspace.GetLinkedIDs(header.LinkedID, id); err == nil {
				item[header.Name] = linkedIDs
			}
		}
	}

	for _, header := range headers {
		if header.SingleSelect {
			var itemName string
			if name, ok := item[header.Name].(string); ok {
				itemName = name
			} else {
				continue
			}

			if linkedName, err := a.Store.Workspace.GetSingleSelectValues(header.LinkedID, itemName); err == nil {
				item[header.Name] = linkedName
			}
		}
	}

	a.restrictLinkedItems(ctx, []map[string]interface{}{item}, headers, user, workspaceID)
	a.hydrateFileAttachments(ctx, []map[string]interface{}{item}, headers, tableID)
	a.hydrateLockedFields(ctx, []map[string]interface{}{item}, tableID)

	restricted := a.restrictedFieldsFor(user, workspaceID, tableID)
	hidden := hiddenOnly(restricted)
	stripHiddenValues([]map[string]interface{}{item}, hidden)

	return item, a.markLinesParent(ctx, tableID, a.markKeptHeaders(ctx, tableID, withoutHiddenHeaders(headers, hidden), restricted)), nil
}

// GetSubtasks returns the subtasks of a task that the user may see, shaped
// like the grid's rows. The task panel reads them here because each view
// loads a different part of the table.
func (a *App) GetSubtasks(ctx context.Context, workspaceID, tableID, parentID string, user model.User) ([]map[string]interface{}, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, parentID); appErr != nil {
		return nil, appErr
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	filter := model.SQLFilter{
		SQL:  "main.parent_task_id = ? AND main.id <> main.parent_task_id",
		Args: []any{parentID},
	}.And(a.rowScope(user, workspaceID, tableID))

	subtasks, err := a.Store.Workspace.GetTableRowsFiltered(ctx, tableName, filter)
	if err != nil {
		tlog.Errorw("Failed to get subtasks",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	}

	headers := a.buildTableHeaders(tableID, colTypes, false, true)
	a.withCalculatedValues(a.withRollupViewer(ctx, user, workspaceID), tableID, headers, subtasks)
	a.hydrateLinkedAndSingleSelect(ctx, subtasks, headers)
	a.restrictLinkedItems(ctx, subtasks, headers, user, workspaceID)

	stripHiddenValues(subtasks, a.hiddenFieldsFor(user, workspaceID, tableID))

	return subtasks, nil
}

// GetTaskCompletion returns how many subtasks below a task are still open
// and, when the task has a parent the user may see, how the parent stands,
// so that closing a task can offer to close what belongs with it.
func (a *App) GetTaskCompletion(ctx context.Context, workspaceID, tableID, taskID string, user model.User) (*model.TaskCompletion, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	failed := model.NewAppError("workspace.item_retrieval_failed", http.StatusInternalServerError)
	completion := &model.TaskCompletion{}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, failed
	}

	hasStatus, err := a.Store.Workspace.TableHasColumn(tableName, "status")
	if err != nil {
		return nil, failed
	}

	if !hasStatus {
		return completion, nil
	}

	done, err := a.doneStatusIDs(tableID)
	if err != nil {
		return nil, failed
	}

	access := a.rowScope(user, workspaceID, tableID)

	open, err := a.Store.Workspace.GetSubtaskIDs(ctx, tableName, taskID, done, access)
	if err != nil {
		tlog.Errorw("Failed to count open subtasks", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, failed
	}

	completion.OpenSubtasks = len(open)

	parentID, err := a.Store.Workspace.GetTaskParentID(tableName, taskID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (parentID == "" || parentID == taskID)) {
		return completion, nil
	}

	if err != nil {
		return nil, failed
	}

	parents, err := a.Store.Workspace.GetTableRowsFiltered(ctx, tableName, model.SQLFilter{
		SQL:  "main.id = ?",
		Args: []any{parentID},
	}.And(access))
	if err != nil {
		return nil, failed
	}

	if len(parents) == 0 {
		return completion, nil
	}

	parentOpen, err := a.Store.Workspace.GetSubtaskIDs(ctx, tableName, parentID, done, access)
	if err != nil {
		return nil, failed
	}

	status, _ := parents[0]["status"].(string)
	name, _ := parents[0]["name"].(string)
	completion.Parent = &model.TaskCompletionParent{
		ID:           parentID,
		Name:         name,
		Open:         !slices.Contains(done, status),
		OpenSubtasks: len(parentOpen),
	}

	return completion, nil
}

// CompleteSubtasks gives every open subtask below a task status, which must
// be a Done or Closed one, each changed as if by hand, and returns how many
// it changed.
func (a *App) CompleteSubtasks(ctx context.Context, workspaceID, tableID, taskID, status string, user model.User) (int, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return 0, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return 0, appErr
	}

	if appErr := a.requireEditableField(user, workspaceID, tableID, "status"); appErr != nil {
		return 0, appErr
	}

	failed := model.NewAppError("workspace.task_update_failed", http.StatusInternalServerError)

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return 0, failed
	}

	done, err := a.doneStatusIDs(tableID)
	if err != nil {
		return 0, failed
	}

	if !slices.Contains(done, status) {
		return 0, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	open, err := a.Store.Workspace.GetSubtaskIDs(ctx, tableName, taskID, done, a.rowScope(user, workspaceID, tableID))
	if err != nil {
		tlog.Errorw("Failed to find open subtasks", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return 0, failed
	}

	batch := model.NewID()
	ctx = model.WithAutomationBatch(ctx, batch)
	defer a.releaseAutomationBatch(ctx, batch)

	completed := 0
	for _, id := range open {
		if _, appErr := a.UpdateWorkspaceTask(ctx, workspaceID, tableID, id, "status", status, user, "", false); appErr != nil {
			return completed, appErr
		}

		completed++
	}

	return completed, nil
}

// doneStatusIDs returns the ids of a table's status options that count as
// Done or Closed.
func (a *App) doneStatusIDs(tableID string) ([]string, error) {
	statusMap, err := a.Store.Workspace.GetStatusTypeMap(tableID)
	if err != nil {
		return nil, err
	}

	ids := []string{}
	for id, statusType := range statusMap {
		if statusType == "Done" || statusType == "Closed" {
			ids = append(ids, id)
		}
	}

	return ids, nil
}

// canEditTable is what changing a table itself asks for: its name or its icon.
func (a *App) canEditTable(user model.User, workspaceID, tableID string) bool {
	return a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) ||
		a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateFields, model.PermissionCreateFields)
}

func (a *App) UpdateWorkspaceTable(ctx context.Context, workspaceID, tableID, name string, user model.User) (*string, *model.AppError) {
	if !a.canEditTable(user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if strings.TrimSpace(name) == "" {
		return nil, model.NewAppError("workspace.table_name_empty", http.StatusBadRequest)
	}

	data, err := a.Store.Workspace.UpdateTable(workspaceID, tableID, name)
	if err != nil {
		tlog.Errorw("Failed to update workspace table",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.table_update_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "UPDATE_TABLE_NAME", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": map[string]any{"id": tableID, "name": name}}})
	return data, nil
}

func (a *App) UpdateTableIcon(ctx context.Context, workspaceID, tableID, icon string, user model.User) *model.AppError {
	if !a.canEditTable(user, workspaceID, tableID) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if icon != "" && !model.TableIcons[icon] {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	if err := a.Store.Workspace.UpdateTableIcon(ctx, workspaceID, tableID, icon); err != nil {
		tlog.Errorw("Failed to update table icon",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)

		return model.NewAppError("workspace.table_update_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "UPDATE_TABLE_ICON", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": map[string]any{"id": tableID, "icon": icon}}})

	return nil
}

// UpdateWorkspace renames a workspace and, when description is not nil,
// replaces its description.
func (a *App) UpdateWorkspace(workspaceID, name string, description *string, user model.User) (*string, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspace) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, model.NewAppError("workspace.workspace_name_empty", http.StatusBadRequest)
	}

	data, err := a.Store.Workspace.Update(workspaceID, name, description)
	if err != nil {
		tlog.Errorw("Failed to update workspace",
			"workspace_id", workspaceID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.workspace_update_failed", http.StatusInternalServerError)
	}

	return data, nil
}

func (a *App) UpdateWorkspaceFilter(ctx context.Context, workspaceID, tableID, viewID, filterID, savedFilterID, name string, filters model.FilterPayload, isPrivate bool, user model.User, isActive bool) *model.AppError {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return appErr
	}

	if filterID == "" || savedFilterID == "" {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	ownerPrivate, createdBy, err := a.Store.Workspace.GetSavedFilterOwner(savedFilterID, workspaceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.NewAppError("workspace.filter_not_found", http.StatusNotFound)
		}

		tlog.Errorw("Failed to get saved filter owner",
			"workspace_id", workspaceID,
			"saved_filter_id", savedFilterID,
			"error", err,
		)
		return model.NewAppError("workspace.filter_update_failed", http.StatusInternalServerError)
	}

	if ownerPrivate {
		if createdBy != user.ID {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
	} else {
		if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
	}

	if err := a.Store.Workspace.UpdateFilter(filterID, workspaceID, tableID, filters, name, isPrivate, user.ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.NewAppError("workspace.filter_not_found", http.StatusNotFound)
		}

		tlog.Errorw("Failed to update filter",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return model.NewAppError("workspace.filter_update_failed", http.StatusInternalServerError)
	}

	if isActive {
		if err := a.Store.Workspace.DeactivateFiltersForView(workspaceID, tableID, viewID); err != nil {
			tlog.Errorw("Failed to deactivate filters for view",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"view_id", viewID,
				"error", err,
			)
			return model.NewAppError("workspace.filter_update_failed", http.StatusInternalServerError)
		}
	}

	found, err := a.Store.Workspace.UpdateSavedFilter(savedFilterID, workspaceID, tableID, viewID, isActive)
	if err != nil {
		tlog.Errorw("Failed to update saved filter",
			"workspace_id", workspaceID,
			"saved_filter_id", savedFilterID,
			"error", err,
		)
		return model.NewAppError("workspace.filter_update_failed", http.StatusInternalServerError)
	}

	if !found {
		return model.NewAppError("workspace.filter_not_found", http.StatusNotFound)
	}

	a.publishSavedFilter(ctx, "FILTER_UPDATED", workspaceID, tableID, viewID, savedFilterID, filterID, name, filters, isPrivate, isActive, createdBy)

	return nil
}

func (a *App) DeleteSavedFilter(user model.User, workspaceID, savedFilterID string) *model.AppError {
	if savedFilterID == "" {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	isPrivate, createdBy, err := a.Store.Workspace.GetSavedFilterOwner(savedFilterID, workspaceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.NewAppError("workspace.filter_not_found", http.StatusNotFound)
		}

		tlog.Errorw("Failed to get saved filter owner",
			"workspace_id", workspaceID,
			"saved_filter_id", savedFilterID,
			"error", err,
		)
		return model.NewAppError("workspace.filter_delete_failed", http.StatusInternalServerError)
	}

	if isPrivate {
		if createdBy != user.ID {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
	} else {
		if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
			return model.NewAppError("workspace.forbidden", http.StatusForbidden)
		}
	}

	if err := a.Store.Workspace.DeleteSavedFilter(savedFilterID, workspaceID); err != nil {
		tlog.Errorw("Failed to delete saved filter",
			"workspace_id", workspaceID,
			"saved_filter_id", savedFilterID,
			"error", err,
		)
		return model.NewAppError("workspace.filter_delete_failed", http.StatusInternalServerError)
	}

	return nil
}

func (a *App) SaveWorkspaceFilter(ctx context.Context, workspaceID, tableID, viewID, name, filterType string, filters model.FilterPayload, isPrivate bool, user model.User) (savedFilterID string, filterID string, appErr *model.AppError) {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return "", "", appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
		return "", "", model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if workspaceID == "" || tableID == "" {
		return "", "", model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	filterID, err := a.Store.Workspace.CreateFilter(workspaceID, tableID, filters, name, isPrivate, user.ID, model.NewID())
	if err != nil {
		tlog.Errorw("Failed to save filter",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return "", "", model.NewAppError("workspace.filter_save_failed", http.StatusInternalServerError)
	}

	savedFilterID, err = a.Store.Workspace.CreateSavedFilter(workspaceID, tableID, viewID, filterID, user.ID, model.NewID())
	if err != nil {
		tlog.Errorw("Failed to save filter association",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"filter_id", filterID,
			"error", err,
		)
		return "", "", model.NewAppError("workspace.filter_save_failed", http.StatusInternalServerError)
	}

	a.publishSavedFilter(ctx, "FILTER_CREATED", workspaceID, tableID, viewID, savedFilterID, filterID, name, filters, isPrivate, false, user.ID)

	return savedFilterID, filterID, nil
}

// publishSavedFilter publishes a saved filter as the view's filter list holds
// it. A private filter goes only to its owner, and a filter on a private view
// only to those who may see the view.
func (a *App) publishSavedFilter(ctx context.Context, kind, workspaceID, tableID, viewID, savedFilterID, filterID, name string, filters model.FilterPayload, isPrivate, isActive bool, ownerID string) {
	change := projectChange{kind: kind, workspaceID: workspaceID, tableID: tableID, data: map[string]any{
		"view_id": viewID,
		"filter": map[string]any{
			"id":         savedFilterID,
			"filter_id":  filterID,
			"name":       name,
			"is_private": isPrivate,
			"table_id":   tableID,
			"view_id":    viewID,
			"filters":    filters,
			"is_active":  isActive,
		},
	}}
	if isPrivate {
		change.onlyUsers = map[string]bool{ownerID: true}
	} else if audience, err := a.viewAudience(ctx, viewID); err == nil {
		change.onlyUsers = audience
	}

	a.publishProjectChange(ctx, change)
}

func (a *App) UpdateWorkspaceFilterActive(workspaceID, tableID, viewID, filterID string, isActive bool, user model.User) *model.AppError {
	if appErr := a.requireViewAccess(context.Background(), user.ID, viewID); appErr != nil {
		return appErr
	}

	if filterID == "" {
		return model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if isActive {
		if err := a.Store.Workspace.DeactivateFiltersForView(workspaceID, tableID, viewID); err != nil {
			tlog.Errorw("Failed to deactivate filters for view",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"view_id", viewID,
				"error", err,
			)
			return model.NewAppError("workspace.filter_active_update_failed", http.StatusInternalServerError)
		}
	}

	found, err := a.Store.Workspace.UpdateFilterActiveStatus(workspaceID, tableID, viewID, filterID, isActive)
	if err != nil {
		tlog.Errorw("Failed to update filter active status",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"view_id", viewID,
			"error", err,
		)
		return model.NewAppError("workspace.filter_active_update_failed", http.StatusInternalServerError)
	}

	if !found {
		return model.NewAppError("workspace.filter_not_found", http.StatusNotFound)
	}

	return nil
}

// TaskShownByFilter reports whether the grid, filtered by filters, shows the
// task, so a client can drop a row that an edit took out of the filter.
func (a *App) TaskShownByFilter(ctx context.Context, workspaceID, tableID, taskID string, filters model.FilterPayload, user model.User) (bool, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	filters = withoutHiddenFilters(filters, a.hiddenFieldsFor(user, workspaceID, tableID))

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve table name", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return false, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	filter, err := a.taskFilterSQL(ctx, workspaceID, tableID, tableName, filters, user)
	if err != nil {
		tlog.Errorw("Failed to build filter", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return false, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	shown, err := a.Store.Workspace.TaskOrParentMatches(ctx, tableName, taskID, filter.And(a.rowScope(user, workspaceID, tableID)))
	if err != nil {
		tlog.Errorw("Failed to check task against filter", "workspace_id", workspaceID, "table_id", tableID, "task_id", taskID, "error", err)
		return false, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	return shown, nil
}

// gridQuery is what a grid's page and its count are read with.
type gridQuery struct {
	tableName string
	headers   []model.WorkspaceHeaders
	hidden    map[string]bool
	isColumn  func(string) bool
	access    model.SQLFilter
	filter    model.SQLFilter
	sort      []model.SortParam

	// byStatus is the filter as a status filter, nil for none; onlyStatus
	// is whether it picks rows by their status alone.
	byStatus   *model.StatusFilter
	onlyStatus bool

	linkedSort map[string]string
}

// GetFilteredTableData returns one page of a grid, and how many branches the
// filter shows when withCount is set.
func (a *App) GetFilteredTableData(ctx context.Context, workspaceID, tableID, viewID string, filters model.FilterPayload, user model.User, withCount bool) (*model.WorkspaceTable, *model.AppError) {
	q, appErr := a.prepareGridQuery(ctx, workspaceID, tableID, viewID, filters, user)
	if appErr != nil {
		return nil, appErr
	}

	// A page without a limit would read every task of the table.
	const defaultGridPage, maxGridPage = 100, 500
	limit := filters.Limit
	if limit <= 0 {
		limit = defaultGridPage
	}

	limit = min(limit, maxGridPage)
	page := filters.Page
	if page < 1 {
		page = 1
	}

	offset := (page - 1) * limit

	sortSQL := a.gridOrder(ctx, tableID, q.sort, headerSet(q.headers), calculatedSet(q.headers), q.linkedSort, sortOrders(q.headers))

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	items, total, sortedHere, err := a.pageSortedHere(a.withRollupViewer(dbCtx, user, workspaceID), tableID, q, sortSQL, limit, offset)
	rootTotal := total
	if err == nil && !sortedHere {
		items, total, rootTotal, err = a.Store.Workspace.GetRootTasksPagedWithSubtasks(dbCtx, q.tableName, q.access, q.filter, sortSQL, limit, offset, withCount)
	}

	if !withCount {
		total, rootTotal = 0, 0
	}

	if err != nil {
		if !clientLeft(ctx) {
			tlog.Errorw("Failed to retrieve filtered table data",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"error", err,
			)
		}

		return nil, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	// The page is already limited to the user's tasks, but the subtasks
	// appended beneath them are not.
	items = a.keepVisibleRows(dbCtx, items, q.tableName, q.access)

	a.withCalculatedValues(a.withRollupViewer(dbCtx, user, workspaceID), tableID, q.headers, items)
	a.hydrateLinkedAndSingleSelect(dbCtx, items, q.headers)
	a.restrictLinkedItems(dbCtx, items, q.headers, user, workspaceID)
	a.hydrateFileAttachments(dbCtx, items, q.headers, tableID)
	a.hydrateLockedFields(dbCtx, items, tableID)
	stripHiddenValues(items, q.hidden)

	data := &model.WorkspaceTable{
		ID:        tableID,
		DataBase:  items,
		Headers:   q.headers,
		Total:     total,
		RootTotal: rootTotal,
	}

	return data, nil
}

// maxRowsSortedHere is the most rows a grid sorts here, rather than in the
// database, by a column withRollupSQL gave no SQL; with more, the column is
// left out of the sort.
var maxRowsSortedHere = 5000

// pageSortedHere reads the page of a grid sorted by a column whose value the
// viewer under ctx sees differently from what is stored, such as a
// calculation over a rollup their row rules limit: it works the column out
// for each of their rows and sorts them here. It reports false, and reads
// nothing, when no sorted column needs it or there are too many rows.
func (a *App) pageSortedHere(ctx context.Context, tableID string, q *gridQuery, sortSQL string, limit, offset int) ([]map[string]any, int, bool, error) {
	roots, count, sortedHere, err := a.rootsSortedHere(ctx, tableID, q, sortSQL)
	if err != nil || !sortedHere {
		return nil, 0, false, err
	}

	var ids []string
	for _, row := range roots[min(offset, len(roots)):min(offset+limit, len(roots))] {
		ids = append(ids, fmt.Sprint(row["id"]))
	}

	if len(ids) == 0 {
		return []map[string]any{}, count, true, nil
	}

	onPage := model.SQLFilter{SQL: "main.id IN (" + placeholders(len(ids)) + ")", Args: stringArgs(ids)}
	page, _, _, err := a.Store.Workspace.GetRootTasksPagedWithSubtasks(ctx, q.tableName, q.access, q.filter.And(onPage), "ORDER BY main.id ASC", len(ids), 0, false)
	if err != nil {
		return nil, 0, false, err
	}

	place := make(map[string]int, len(ids))
	for i, id := range ids {
		place[id] = i
	}

	slices.SortStableFunc(page, func(x, y map[string]any) int {
		px, inX := place[fmt.Sprint(x["id"])]
		py, inY := place[fmt.Sprint(y["id"])]
		switch {
		case inX && inY:
			return px - py
		case inX:
			return -1
		case inY:
			return 1
		}

		return 0
	})

	return page, count, true, nil
}

// rootsSortedHere reads every branch root of a grid in the order
// pageSortedHere shows them, and how many there are. It reports false, and
// reads nothing, when no sorted column needs it or there are too many rows.
func (a *App) rootsSortedHere(ctx context.Context, tableID string, q *gridQuery, sortSQL string) ([]map[string]any, int, bool, error) {
	known := headerSet(q.headers)
	if !slices.ContainsFunc(q.sort, func(s model.SortParam) bool { return known(s.Field) && heldBackSort(q.headers, s.Field) }) {
		return nil, 0, false, nil
	}

	count, err := a.Store.Workspace.CountBranches(ctx, q.tableName, q.access, q.filter)
	if err != nil || count > maxRowsSortedHere {
		return nil, 0, false, err
	}

	roots, err := a.Store.Workspace.GetBranchRoots(ctx, q.tableName, q.access, q.filter, sortSQL, maxRowsSortedHere)
	if err != nil {
		return nil, 0, false, err
	}

	a.withCalculatedValues(ctx, tableID, q.headers, roots)
	slices.SortStableFunc(roots, func(x, y map[string]any) int { return compareSortedRows(x, y, q.sort, known) })

	return roots, count, true, nil
}

// branchPlace is the 1-based place among sorted roots of the branch that
// holds taskID, the root itself or the nearest of its parents that is one,
// or 0 when none is.
func (a *App) branchPlace(roots []map[string]any, tableName, taskID string) int {
	place := make(map[string]int, len(roots))
	for i, row := range roots {
		place[fmt.Sprint(row["id"])] = i + 1
	}

	seen := map[string]bool{}
	for id := taskID; id != "" && !seen[id]; {
		if p, ok := place[id]; ok {
			return p
		}

		seen[id] = true

		parent, err := a.Store.Workspace.GetTaskParentID(tableName, id)
		if err != nil {
			return 0
		}

		id = parent
	}

	return 0
}

// heldBackSort is whether withRollupSQL left a sorted field without the SQL
// it would be ordered by.
func heldBackSort(headers []model.WorkspaceHeaders, field string) bool {
	i := slices.IndexFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == field })

	return i >= 0 && headers[i].Rollup != nil && cmp.Or(headers[i].Rollup.Number, headers[i].Rollup.Expr) == ""
}

// compareSortedRows orders two rows as the sort asks, the id breaking ties the
// way the last field runs, as buildSortSQL does.
func compareSortedRows(x, y map[string]any, sort []model.SortParam, known func(string) bool) int {
	last := 1
	for _, s := range sort {
		if !known(s.Field) {
			continue
		}

		last = 1
		if strings.EqualFold(s.Direction, "desc") {
			last = -1
		}

		if c := compareCells(x[s.Field], y[s.Field]); c != 0 {
			return c * last
		}
	}

	return last * strings.Compare(fmt.Sprint(x["id"]), fmt.Sprint(y["id"]))
}

// compareCells orders two cells as a sort by a number does: numbers by their
// value, after any blank or text, which the database puts first as it puts
// NULL first.
func compareCells(x, y any) int {
	nx, numberX := rollupNumber(cellText(x))
	ny, numberY := rollupNumber(cellText(y))
	switch {
	case numberX && numberY:
		return cmp.Compare(nx, ny)
	case numberX:
		return 1
	case numberY:
		return -1
	}

	return strings.Compare(strings.ToLower(cellText(x)), strings.ToLower(cellText(y)))
}

func cellText(v any) string {
	if v == nil {
		return ""
	}

	return fmt.Sprint(v)
}

// GetFilteredTableCount returns how many branches a grid's filter shows. The
// grid reads it beside its page, so the rows need not wait for it.
func (a *App) GetFilteredTableCount(ctx context.Context, workspaceID, tableID, viewID string, filters model.FilterPayload, user model.User) (int, *model.AppError) {
	q, appErr := a.prepareGridQuery(ctx, workspaceID, tableID, viewID, filters, user)
	if appErr != nil {
		return 0, appErr
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	count, err := a.Store.Workspace.CountBranches(dbCtx, q.tableName, q.access, q.filter)
	if err != nil {
		if !clientLeft(ctx) {
			tlog.Errorw("Failed to count filtered table data",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"error", err,
			)
		}

		return 0, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	return count, nil
}

// prepareGridQuery checks the user may read the grid and builds its filter.
func (a *App) prepareGridQuery(ctx context.Context, workspaceID, tableID, viewID string, filters model.FilterPayload, user model.User) (*gridQuery, *model.AppError) {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return nil, appErr
	}

	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	filters = normalizeStatusFilters(filters)

	timezoneStr := filters.Timezone
	if timezoneStr == "" {
		timezoneStr = a.resolveUserTimezone(user.ID)
	}

	loc, err := time.LoadLocation(timezoneStr)
	if err != nil || timezoneStr == "" {
		loc = time.UTC
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to retrieve table name",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		tlog.Errorw("Failed to retrieve table column types",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	restricted := a.restrictedFieldsFor(user, workspaceID, tableID)
	hidden := hiddenOnly(restricted)
	headers := a.markLinesParent(ctx, tableID, a.markKeptHeaders(ctx, tableID, withoutHiddenHeaders(a.buildTableHeaders(tableID, colTypes, false, true), hidden), restricted))
	filters = a.withoutUnseenLinkNames(ctx, user, workspaceID, headers, filters)
	if bad := filters.CheckFilters(headers); bad != nil {
		return nil, filterConditionAppError(bad)
	}

	a.markTypedHeaders(ctx, tableID, tableName, headers)
	a.withRollupSQL(ctx, a.rollupViewerOf(user, workspaceID), tableID, headers, filters)
	tableIDs := collectLinkedTableIDs(headers)
	tableNames, err := a.Store.Workspace.GetTableNamesByIDs(tableIDs)
	if err != nil {
		tlog.Errorw("Failed to resolve linked table names for filter",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.filtered_table_data_failed", http.StatusInternalServerError)
	}

	filter := a.Store.Workspace.BuildFilterSQLInline(filters, headers, loc, tableNames)
	byStatus, onlyStatus := statusOnlyFilter(filters, filter)

	var picks []pickField
	if filters.PickFor != nil {
		picks = []pickField{{filters.PickFor.TableID, filters.PickFor.Field}}
	}

	return &gridQuery{
		tableName: tableName,
		headers:   headers,
		hidden:    hidden,
		isColumn:  columnSet(colTypes),
		access:    a.pickScope(user, workspaceID, tableID, picks),
		filter:    filter,
		sort:      filters.Sort,

		byStatus:   byStatus,
		onlyStatus: onlyStatus,

		linkedSort: linkSortExprs(headers, tableNames),
	}, nil
}

// linkSortExprs gives, for each link or file field of the table, what a grid
// is ordered by to sort on it: the name of the record it links to, or of the
// file it holds, which is stored apart from the row.
func linkSortExprs(headers []model.WorkspaceHeaders, tableNames map[string]string) map[string]string {
	exprs := map[string]string{}
	for _, h := range headers {
		if h.HeaderUsage == "file" {
			if expr := model.FileSortSQL(h.ID); expr != "" {
				exprs[h.Name] = expr
			}

			continue
		}

		if h.ParentTableID == "" || h.SingleSelect {
			continue
		}

		if expr := model.LinkSortSQL(tableNames[h.LinkedID], tableNames[h.ParentTableID]); expr != "" {
			exprs[h.Name] = expr
		}
	}

	return exprs
}

// filterConditionAppError answers a condition the table's field cannot be
// filtered by with a 400 that names the field and what is wrong.
func filterConditionAppError(bad *model.FilterConditionError) *model.AppError {
	id := "workspace.filter_operator_invalid"
	if bad.Value {
		id = "workspace.filter_value_invalid"
	}

	return model.NewAppErrorWithParams(id, http.StatusBadRequest, map[string]any{"Field": bad.Field, "Operator": bad.Operator})
}

// gridOrder is gridSortSQL, except that a table of lines with no sort chosen
// shows each parent's lines together, in their places.
func (a *App) gridOrder(ctx context.Context, tableID string, sort []model.SortParam, known, calculated func(string) bool, linked, rollups map[string]string) string {
	if buildSortSQL(sort, known, nil, nil, nil) == buildSortSQL(nil, nil, nil, nil, nil) && known("created_at") {
		if order, err := a.Store.Workspace.LinesOrderSQL(ctx, tableID); err == nil && order != "" {
			return order
		} else if err != nil {
			tlog.Errorw("Failed to read the order of a table of lines", "table_id", tableID, "error", err)
		}
	}

	return gridSortSQL(sort, known, calculated, linked, rollups)
}

// gridSortSQL orders a grid by the sort asked for or, without one, newest
// first, so that a task just made is on the first page.
func gridSortSQL(sort []model.SortParam, known, calculated func(string) bool, linked, rollups map[string]string) string {
	sortSQL := buildSortSQL(sort, known, calculated, linked, rollups)
	if sortSQL == buildSortSQL(nil, nil, nil, nil, nil) && known("created_at") {
		return buildSortSQL([]model.SortParam{{Field: "created_at", Direction: "desc"}}, known, nil, nil, nil)
	}

	return sortSQL
}

// buildSortSQL orders by the fields a request asks for that are among the
// table's columns, as known tells; any other is left out. A calculated field
// is stored as text, so one holding numbers is ordered by their value first,
// and a link field is ordered by the expression linked holds for it.
// A rollup is ordered by what rollups gives for it, and left out when that is
// empty.
func buildSortSQL(sort []model.SortParam, known, calculated func(string) bool, linked, rollups map[string]string) string {
	validField := regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
	parts := make([]string, 0, len(sort))
	dir := "ASC"
	for _, s := range sort {
		if !validField.MatchString(s.Field) || !known(s.Field) {
			continue
		}

		dir = "ASC"
		if strings.EqualFold(s.Direction, "desc") {
			dir = "DESC"
		}

		if expr, ok := rollups[s.Field]; ok {
			if expr != "" {
				parts = append(parts, expr+" "+dir)
			}

			continue
		}

		if expr := linked[s.Field]; expr != "" {
			parts = append(parts, expr+" "+dir)
		}

		if calculated != nil && calculated(s.Field) {
			parts = append(parts, fmt.Sprintf("CAST(NULLIF(main.`%s`, '') AS DECIMAL(30,6)) %s", s.Field, dir))
		}

		parts = append(parts, fmt.Sprintf("main.`%s` %s", s.Field, dir))
	}

	if len(parts) == 0 {
		return "ORDER BY main.id ASC"
	}
	// The id breaks ties so that pages do not overlap. It runs the way the
	// last field does: an index on that field holds the id too, and is read
	// in order only when both run the same way.
	return "ORDER BY " + strings.Join(parts, ", ") + ", main.id " + dir
}

func columnSet(colTypes []*sql.ColumnType) func(string) bool {
	names := make(map[string]bool, len(colTypes))
	for _, ct := range colTypes {
		names[ct.Name()] = true
	}

	return func(name string) bool { return names[name] }
}

func calculatedSet(headers []model.WorkspaceHeaders) func(string) bool {
	names := map[string]bool{}
	for _, h := range headers {
		if h.HeaderUsage == "calculations" && !holdsTextFormula(h.Formula) {
			names[h.Name] = true
		}
	}

	return func(name string) bool { return names[name] }
}

func holdsTextFormula(f *model.FormulaSpec) bool {
	if f == nil {
		return false
	}

	return f.Name == "JOIN" || (f.Type == "expression" && expressionReturnsText(f.Source))
}

func headerSet(headers []model.WorkspaceHeaders) func(string) bool {
	names := make(map[string]bool, len(headers))
	for _, h := range headers {
		names[h.Name] = true
	}

	return func(name string) bool { return names[name] }
}

// maxLinkChanges caps how many links one request may add and remove.
const maxLinkChanges = 1000

var linkIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,36}$`)

func validLinkID(id string) bool {
	return linkIDPattern.MatchString(id)
}

// linkFieldHeader returns what the table's link field links to, or nil when
// the table has no such link field.
func (a *App) linkFieldHeader(tableID, field string) (*model.WorkspaceHeaders, error) {
	meta, err := a.Store.Workspace.GetTableHeaderMeta(context.Background(), tableID)
	if err != nil || meta == nil {
		return nil, err
	}

	linkedID, ok := meta.Links[field]
	linked := meta.LinkedTables[linkedID]
	if !ok || linked.SingleSelect {
		return nil, nil
	}

	return &model.WorkspaceHeaders{
		Name:               field,
		LinkedID:           linkedID,
		ParentTableID:      linked.ParentTableID,
		LinkBothDirections: linked.BothDirections,
		SingleLink:         meta.SingleLinkFields[field],
	}, nil
}

// requireEditableBackLinks holds a link both ways to what a direct edit of
// the other rows' back-link would need, as the link writes that field too.
func (a *App) requireEditableBackLinks(ctx context.Context, user model.User, workspaceID string, header *model.WorkspaceHeaders, ids []string, override bool) *model.AppError {
	otherTableID := header.ParentTableID
	if !a.CanPerformRowAction(user, workspaceID, otherTableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	backField, err := a.Store.Workspace.GetBackLinkField(ctx, workspaceID, header.LinkedID)
	if err != nil {
		tlog.Errorw("Failed to find the back-link of a link both ways", "workspace_id", workspaceID, "link_table_id", header.LinkedID, "error", err)
		return model.NewAppError("workspace.task_link_update_failed", http.StatusInternalServerError)
	}

	if appErr := a.requireEditableField(user, workspaceID, otherTableID, backField); appErr != nil {
		return appErr
	}

	locked, err := a.Store.Workspace.GetLockedFieldsForRows(ctx, otherTableID, ids)
	if err != nil {
		tlog.Errorw("Failed to check the locks of linked rows", "workspace_id", workspaceID, "table_id", otherTableID, "error", err)
		return model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	for _, fields := range locked {
		if slices.Contains(fields, backField) && (!override || !a.canEditLockedFields(user, workspaceID, otherTableID)) {
			return model.NewAppError("workspace.field_locked", http.StatusForbidden)
		}
	}

	return nil
}

// ChangeTaskLinks adds and removes links in a task's link field. Links the
// request does not name are never touched, so a client that saw only part of
// them cannot remove the rest.
func (a *App) ChangeTaskLinks(ctx context.Context, workspaceID, tableID, taskID, field string, add, remove []string, user model.User, override bool) (*map[string]interface{}, *model.AppError) {
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireEditableField(user, workspaceID, tableID, field); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireAllowedRecords(user, workspaceID, tableID, field, add); appErr != nil {
		return nil, appErr
	}

	locked, lerr := a.Store.Workspace.IsFieldLocked(ctx, tableID, taskID, field)
	if lerr != nil {
		tlog.Errorw("Failed to check field lock", "table_id", tableID, "task_id", taskID, "field", field, "error", lerr)
		return nil, model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	if locked && (!override || !a.canEditLockedFields(user, workspaceID, tableID)) {
		return nil, model.NewAppError("workspace.field_locked", http.StatusForbidden)
	}

	invalid := model.NewAppError("workspace.task_link_invalid_id", http.StatusBadRequest)
	if !validLinkID(taskID) || field == "" || len(add)+len(remove) > maxLinkChanges {
		return nil, invalid
	}

	adding := make(map[string]bool, len(add))
	for _, id := range add {
		if !validLinkID(id) {
			return nil, invalid
		}

		adding[id] = true
	}

	for _, id := range remove {
		if !validLinkID(id) || adding[id] {
			return nil, invalid
		}
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	header, err := a.linkFieldHeader(tableID, field)
	if err != nil {
		tlog.Errorw("Failed to read the link field", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
		return nil, model.NewAppError("workspace.task_link_update_failed", http.StatusInternalServerError)
	}

	if header != nil {
		if appErr := a.requirePickable(ctx, user, workspaceID, tableID, field, header.ParentTableID, add); appErr != nil {
			return nil, appErr
		}
	}

	if header != nil && header.SingleLink && len(add) > 0 {
		current, err := a.Store.Workspace.GetLinkedIDsBatch(ctx, header.LinkedID, []string{taskID})
		if err != nil {
			tlog.Errorw("Failed to read the task's links", "workspace_id", workspaceID, "table_id", tableID, "field", field, "error", err)
			return nil, model.NewAppError("workspace.task_link_update_failed", http.StatusInternalServerError)
		}

		linked := maps.Clone(adding)
		for _, item := range current[taskID] {
			if !slices.Contains(remove, item.ID) {
				linked[item.ID] = true
			}
		}

		if len(linked) > 1 {
			return nil, model.NewAppError("workspace.task_link_single", http.StatusBadRequest)
		}
	}

	if header != nil {
		if appErr := a.requireRuleLinksKept(ctx, user, workspaceID, tableID, taskID, header.LinkedID, field, add, remove); appErr != nil {
			return nil, appErr
		}
	}

	if header != nil && header.LinkBothDirections {
		if appErr := a.requireEditableBackLinks(ctx, user, workspaceID, header, slices.Concat(add, remove), override); appErr != nil {
			return nil, appErr
		}
	}

	rollupsBefore := []map[string][]string{a.rollupParentsOf(ctx, tableID, []string{taskID})}
	var linkedRowsBefore map[string]map[string]any
	if header != nil && header.LinkBothDirections {
		linkedRowsBefore = a.storedRows(header.ParentTableID, append(slices.Clone(add), remove...))
	}

	viewersBefore := a.scopedViewers(ctx, workspaceID, tableID, []string{taskID})[taskID]
	var linkedViewersBefore map[string]map[string]bool
	if header != nil && header.LinkBothDirections {
		linkedViewersBefore = a.scopedViewers(ctx, workspaceID, header.ParentTableID, append(slices.Clone(add), remove...))
	}

	workspaceTask, err := a.Store.Workspace.ChangeTaskLinks(ctx, workspaceID, tableID, taskID, field, add, remove, user.ID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	case errors.Is(err, model.ErrLinkTargetMissing):
		return nil, invalid
	case errors.Is(err, model.ErrSingleBackLink):
		return nil, model.NewAppError("workspace.task_back_link_single", http.StatusBadRequest)
	case errors.Is(err, model.ErrSingleLink):
		return nil, model.NewAppError("workspace.task_link_single", http.StatusBadRequest)
	case errors.Is(err, model.ErrLineParentFixed):
		return nil, model.NewAppError("workspace.line_parent_fixed", http.StatusConflict)
	case errors.Is(err, model.ErrDocumentClosed):
		return nil, model.NewAppError("workspace.document_closed", http.StatusConflict)
	case errors.Is(err, model.ErrValueRejected):
		return nil, invalid
	case err != nil:
		tlog.Errorw("Failed to update task link",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"field", field,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_link_update_failed", http.StatusInternalServerError)
	}

	a.publishTaskUpdate(ctx, workspaceID, tableID, taskID, viewersBefore)
	a.publishDocuments(ctx, workspaceID, tableID, []string{taskID})
	rollupsBefore = append(rollupsBefore, a.rollupParentsOf(ctx, tableID, []string{taskID}))
	if header != nil && header.LinkBothDirections {
		rollupsBefore = append(rollupsBefore, a.rollupParentsOfChanged(ctx, header.ParentTableID, linkedRowsBefore))
	}

	a.publishRollupParents(ctx, workspaceID, rollupsBefore...)
	if workspaceTask != nil {
		published := map[string]bool{}
		for _, key := range []string{"secondLinkedItemsToAdd", "secondLinkedItemsToDelete"} {
			items, _ := (*workspaceTask)[key].([]map[string]string)
			for _, item := range items {
				otherTable, otherTask := item["secondTableID"], item["linkedItemID"]
				if otherTable == "" || otherTask == "" || published[otherTable+"/"+otherTask] {
					continue
				}

				published[otherTable+"/"+otherTask] = true
				a.publishTaskUpdate(ctx, workspaceID, otherTable, otherTask, linkedViewersBefore[otherTask])
			}
		}
	}

	return workspaceTask, nil
}

func (a *App) UpdateDisplayName(ctx context.Context, workspaceID string, tableID string, viewID string, displayName string, tableFieldName string, visible bool, user model.User) (*map[string]interface{}, *model.AppError) {
	if tableFieldName == "name" && !visible {
		return nil, nameColumnRequired()
	}

	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return nil, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) &&
		!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionEditFields, model.PermissionEditFields) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	itemOrderJSON, err := a.Store.Workspace.GetGridViewItemOrder(workspaceID, tableID, viewID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
		}

		tlog.Errorw("Failed to get view item order",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.display_name_update_failed", http.StatusInternalServerError)
	}

	var items []map[string]interface{}
	if err := json.Unmarshal(itemOrderJSON, &items); err != nil {
		tlog.Errorw("Failed to parse view item order",
			"workspace_id", workspaceID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.display_name_update_failed", http.StatusInternalServerError)
	}

	updated := false
	for _, item := range items {
		if name, ok := item["name"].(string); ok && name == tableFieldName {
			item["display_name"] = displayName
			item["visible"] = visible
			updated = true
			break
		}
	}

	if !updated {
		// A column some paths added to the table without the view's order
		// shows in the grid all the same, so it is put in the order now.
		meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
		if err != nil {
			tlog.Errorw("Failed to read a table's fields to rename one",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.display_name_update_failed", http.StatusInternalServerError)
		}

		if _, ok := meta.Fields[tableFieldName]; !ok {
			return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
		}

		items = append(items, map[string]interface{}{
			"name":         tableFieldName,
			"display_name": displayName,
			"visible":      visible,
			"width":        "100",
		})
	}

	updatedJSON, err := json.Marshal(items)
	if err != nil {
		tlog.Errorw("Failed to marshal view item order",
			"workspace_id", workspaceID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.display_name_update_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.UpdateViewItemOrder(workspaceID, tableID, viewID, updatedJSON); err != nil {
		tlog.Errorw("Failed to update view item order",
			"workspace_id", workspaceID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.display_name_update_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.UpdateFieldDisplayName(workspaceID, tableID, tableFieldName, displayName); err != nil {
		tlog.Errorw("Failed to update field display name",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"field_name", tableFieldName,
			"error", err,
		)
		return nil, model.NewAppError("workspace.display_name_update_failed", http.StatusInternalServerError)
	}

	result := map[string]interface{}{
		"workspace_id":  workspaceID,
		"table_id":      tableID,
		"updated_field": tableFieldName,
		"display_name":  displayName,
		"visible":       visible,
		"view_id":       viewID,
	}

	a.publishViewChange(ctx, viewID, projectChange{kind: "DISPLAY_NAME_UPDATE", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": result, "view_id": viewID}, revealsField: tableFieldName})
	// The field's own name is the table's, shown by every view that has not
	// named the column itself, so all who see the table hear of it.
	a.publishProjectChange(ctx, projectChange{kind: "field_renamed", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"field_name": tableFieldName, "display_name": displayName}, revealsField: tableFieldName})
	return &result, nil
}

// maxTaskDescription is what a TEXT column holds.
const maxTaskDescription = 65535

// CreateWorkspaceTask creates a task named name. singleSelect puts it in the
// option of the section field a Kanban column stands for; fields sets the
// rest of what the task starts with.
func (a *App) CreateWorkspaceTask(ctx context.Context, workspaceID string, tableID string, name string, singleSelect string, section string, fields model.NewTaskFields, user model.User, parentTaskID string) (*map[string]interface{}, *model.AppError) {
	parentID, _, err := a.optionTableField(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to check the option table", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.task_create_failed", http.StatusInternalServerError)
	}

	isOption := parentID != ""

	if isOption && !a.canManageOptions(user, workspaceID, parentID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	// A choice is added to its field, not as a task: an option table has no
	// task columns to write.
	if isOption {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	// create_task on a table the role hides lets it add only through apps.
	if !isOption && (!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateTask, model.PermissionCreateTask) ||
		!a.canReadTable(ctx, user, workspaceID, tableID)) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	initialStatus := fields.Status
	if singleSelect != "" && section == "status" {
		initialStatus = singleSelect
	}

	locksRow := false
	if initialStatus != "" && initialStatus != "0" {
		allowed, locks := a.statusMoveAllowed(user, workspaceID, tableID, "", initialStatus)
		if !allowed {
			return nil, model.NewAppError("workspace.status_move_not_allowed", http.StatusForbidden)
		}

		locksRow = locks
	}

	if restricted := a.restrictedFieldsFor(user, workspaceID, tableID); len(restricted) > 0 {
		starting := map[string]bool{
			"status":      fields.Status != "",
			"assignee":    fields.Assignee != "",
			"start_date":  fields.StartDate != "",
			"due_date":    fields.DueDate != "",
			"description": fields.Description != "",
		}

		if singleSelect != "" && section != "" {
			starting[section] = true
		}

		for field, set := range starting {
			if _, limited := restricted[field]; set && limited {
				return nil, model.NewAppError("workspace.field_not_editable", http.StatusForbidden)
			}
		}
	}

	name = strings.TrimSpace(name)
	if name == "" && !a.rulesNameRows(ctx, tableID) {
		return nil, model.NewAppError("workspace.task_name_empty", http.StatusBadRequest)
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	}

	if parentTaskID != "" {
		if _, err := a.Store.Workspace.GetTaskFieldValue(tableName, parentTaskID, "id"); err != nil {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}

		if appErr := a.requireTaskAccess(user, workspaceID, tableID, parentTaskID); appErr != nil {
			return nil, appErr
		}
	}

	selects := map[string]string{}
	if singleSelect != "" {
		if appErr := a.checkSingleSelect(ctx, tableID, tableName, section, singleSelect); appErr != nil {
			return nil, appErr
		}

		selects[section] = singleSelect
	}

	if fields.Status != "" && fields.Status != "0" {
		if chosen, ok := selects["status"]; ok && chosen != fields.Status {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}

		if appErr := a.checkSingleSelect(ctx, tableID, tableName, "status", fields.Status); appErr != nil {
			return nil, appErr
		}

		selects["status"] = fields.Status
	}

	values, appErr := a.newTaskValues(ctx, workspaceID, tableName, fields)
	if appErr != nil {
		return nil, appErr
	}

	for field, option := range selects {
		values[field] = option
	}

	taskID := model.NewID()
	workspaceTask, err := a.Store.Workspace.CreateTask(ctx, workspaceID, tableID, name, user.ID, parentTaskID, taskID, time.Now().Unix(), values)
	if err != nil {
		tlog.Errorw("Failed to create task",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_create_failed", http.StatusInternalServerError)
	}

	if locksRow {
		a.lockRowOnArrival(ctx, workspaceID, tableID, taskID)
	}

	if parentTaskID == "" {
		// The task is already stored, so the Kanban sync finishes even if the
		// client has gone; otherwise the task would be left out of its boards.
		if err := a.Store.Workspace.SyncTaskKanban(context.WithoutCancel(ctx), workspaceID, tableID, taskID, selects, *workspaceTask); err != nil {
			tlog.Errorw("Failed to sync task kanban",
				"workspace_id", workspaceID,
				"table_id", tableID,
				"task_id", taskID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.task_create_failed", http.StatusInternalServerError)
		}
	}

	a.publishTaskRow(ctx, "task_created", workspaceID, tableID, taskID)

	if appErr := a.announceTaskCreated(workspaceID, tableID, taskID, name, fields.Assignee, user); appErr != nil {
		return nil, appErr
	}

	if workspaceTask != nil {
		a.withViewerCalculations(ctx, user, workspaceID, tableID, []map[string]any{*workspaceTask})
	}

	stripHiddenTaskValues(workspaceTask, a.hiddenFieldsFor(user, workspaceID, tableID))

	return workspaceTask, nil
}

// announceTaskCreated notifies the workspace of a new row and records it, the
// same for a row added in the grid as for one sent by a form.
func (a *App) announceTaskCreated(workspaceID, tableID, taskID, name, assignee string, user model.User) *model.AppError {
	mainViewID, err := a.Store.Workspace.GetMainViewByTableID(workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to get main view for notification",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return model.NewAppError("workspace.task_main_view_failed", http.StatusInternalServerError)
	}

	a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_TASK_CREATED, map[string]interface{}{
		"taskName": name,
		"tableID":  tableID,
		"taskID":   taskID,
		"viewID":   mainViewID,
	})

	a.RecordActivity(user.ID, model.AppProjects, model.ActivityTaskCreated, tableID, taskID, map[string]any{
		"name":        name,
		"workspaceID": workspaceID,
		"tableID":     tableID,
		"taskID":      taskID,
		"viewID":      mainViewID,
	})

	if assignee != "" {
		a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_TASK_ASSIGNED, map[string]interface{}{
			"userID":   assignee,
			"taskName": name,
			"tableID":  tableID,
			"taskID":   taskID,
			"viewID":   mainViewID,
		})

		a.RecordActivity(user.ID, model.AppProjects, model.ActivityTaskAssigned, tableID, taskID, map[string]any{
			"workspaceID": workspaceID,
			"AddedUser":   assignee,
			"taskName":    name,
			"tableID":     tableID,
			"taskID":      taskID,
			"viewID":      mainViewID,
		})
	}

	return nil
}

// checkSingleSelect refuses a value for field unless field is one of the
// table's single-select columns and value one of its options, or "0" for
// none.
func (a *App) checkSingleSelect(ctx context.Context, tableID, tableName, field, value string) *model.AppError {
	invalid := model.NewAppError("request.invalid", http.StatusBadRequest)
	if !a.writableColumn(ctx, tableName, field) {
		return invalid
	}

	optionTableID, err := a.Store.Workspace.GetLinkedTableID(tableID, field)
	if err != nil || optionTableID == "" {
		return invalid
	}

	if value == "0" {
		return nil
	}

	options, err := a.Store.Workspace.GetSingleSelectOptions(ctx, optionTableID, []string{value})
	if err != nil || options[value] == nil {
		return invalid
	}

	return nil
}

// newTaskValues checks the plain fields a task is created with and returns
// them by column.
func (a *App) newTaskValues(ctx context.Context, workspaceID, tableName string, fields model.NewTaskFields) (map[string]any, *model.AppError) {
	invalid := model.NewAppError("request.invalid", http.StatusBadRequest)
	values := map[string]any{}

	set := func(column string, value any) bool {
		if !a.writableColumn(ctx, tableName, column) {
			return false
		}

		values[column] = value
		return true
	}

	if fields.Assignee != "" {
		members, err := a.Store.Workspace.GetMemberUserIDs(ctx, workspaceID, []string{fields.Assignee})
		if err != nil {
			tlog.Errorw("Failed to check the assignee's membership", "workspace_id", workspaceID, "user_id", fields.Assignee, "error", err)
			return nil, model.NewAppError("workspace.task_create_failed", http.StatusInternalServerError)
		}

		if len(members) == 0 || !set("assignee", fields.Assignee) {
			return nil, invalid
		}
	}

	startDate, startOK := taskDay(string(fields.StartDate))
	dueDate, dueOK := taskDay(string(fields.DueDate))
	if !startOK || !dueOK {
		return nil, invalid
	}

	if startDate != "" && dueDate != "" && startDate > dueDate {
		return nil, model.NewAppError("workspace.task_dates_reversed", http.StatusBadRequest)
	}

	if startDate != "" && !set("start_date", startDate) {
		return nil, invalid
	}

	if dueDate != "" && !set("due_date", dueDate) {
		return nil, invalid
	}

	if fields.Description != "" {
		if len(fields.Description) > maxTaskDescription || !set("description", fields.Description) {
			return nil, invalid
		}
	}

	return values, nil
}

func (a *App) buildGridViewOrder(workspaceID, tableID string) (string, *model.AppError) {
	defaultColumns := []model.TaskOrderField{
		{Name: "id", DisplayName: "ID", Width: "150", Visible: false},
		{Name: "name", DisplayName: "Name", Width: "150", Visible: true},
		{Name: "start_date", DisplayName: "Start Date", Width: "150", Visible: false},
		{Name: "due_date", DisplayName: "Due Date", Width: "150", Visible: true},
		{Name: "assignee", DisplayName: "Assignee", Width: "150", Visible: true},
		{Name: "status", DisplayName: "Status", Width: "150", Visible: true},
		{Name: "description", DisplayName: "Description", Width: "150", Visible: true},
		{Name: "updated_at", DisplayName: "Updated At", Width: "150", Visible: true},
		{Name: "created_at", DisplayName: "Created At", Width: "150", Visible: false},
		{Name: "deleted_at", DisplayName: "Deleted At", Width: "150", Visible: true},
		{Name: "created_by", DisplayName: "Created By", Width: "150", Visible: false},
	}

	customFields, err := a.Store.Workspace.GetCustomFields(workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to fetch custom fields for grid view",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return "", model.NewAppError("workspace.grid_view_create_failed", http.StatusInternalServerError)
	}

	existing := make(map[string]bool)
	for _, f := range defaultColumns {
		existing[f.Name] = true
	}

	for _, field := range customFields {
		if existing[field.Name] {
			continue
		}

		defaultColumns = append(defaultColumns, model.TaskOrderField{
			Name:        field.Name,
			DisplayName: field.DisplayName,
			Width:       "150",
			Visible:     true,
		})
	}

	taskOrderJSON, _ := json.Marshal(defaultColumns)

	return string(taskOrderJSON), nil
}

func (a *App) UpdateColumnWidth(ctx context.Context, workspaceID, tableID, viewID, columnName string, width int, user model.User) (*model.TaskOrderField, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) &&
		!a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	err := a.Store.Workspace.UpdateColumnWidth(workspaceID, tableID, viewID, columnName, width)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.NewAppError("workspace.column_not_found", http.StatusNotFound)
		}

		tlog.Errorw("Failed to update column width",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.column_width_update_failed", http.StatusInternalServerError)
	}

	a.publishViewChange(ctx, viewID, projectChange{kind: "GRID_HEADER_UPDATE", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"column_name": columnName, "width": width, "view_id": viewID}})

	return nil, nil
}

// idNameFirst puts the id and name columns first, in that order, keeping the
// rest as given. The grid's sticky columns and row controls assume this layout.
func idNameFirst(headers []model.WorkspaceHeaders) []model.WorkspaceHeaders {
	out := make([]model.WorkspaceHeaders, 0, len(headers))
	for _, n := range []string{"id", "name"} {
		for _, h := range headers {
			if h.Name == n {
				out = append(out, h)
			}
		}
	}
	for _, h := range headers {
		if h.Name != "id" && h.Name != "name" {
			out = append(out, h)
		}
	}

	return out
}

func (a *App) UpdateGridHeaders(ctx context.Context, workspaceID string, tableID string, headers []model.WorkspaceHeaders, user model.User, viewID string) ([]model.WorkspaceHeaders, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceView) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	itemOrderRaw, err := a.Store.Workspace.GetViewItemOrder(workspaceID, tableID, viewID)
	if err != nil {
		tlog.Errorw("Failed to get view item order",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.grid_headers_update_failed", http.StatusInternalServerError)
	}

	var itemOrder []map[string]interface{}
	if err := json.Unmarshal(itemOrderRaw, &itemOrder); err != nil {
		tlog.Errorw("Failed to parse view item order",
			"workspace_id", workspaceID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.grid_headers_update_failed", http.StatusInternalServerError)
	}

	var headerObjects []map[string]interface{}
	var headerOrderEntry map[string]interface{}
	var otherItems []map[string]interface{}

	for _, item := range itemOrder {
		if name, ok := item["name"].(string); ok {
			if name == "headerOrder" {
				headerOrderEntry = item
			} else {
				headerObjects = append(headerObjects, item)
			}
		} else {
			otherItems = append(otherItems, item)
		}
	}

	headerMap := make(map[string]map[string]interface{})
	for _, h := range headerObjects {
		if name, ok := h["name"].(string); ok {
			headerMap[name] = h
		}
	}

	if !slices.ContainsFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == "name" }) {
		return nil, nameColumnRequired()
	}

	headers = idNameFirst(headers)

	var newHeaderObjects []map[string]interface{}
	var newHeaderOrderNames []string

	for _, h := range headers {
		name := h.Name
		newHeaderOrderNames = append(newHeaderOrderNames, name)
		if existing, ok := headerMap[name]; ok {
			if name == "name" {
				existing["visible"] = true
			}

			newHeaderObjects = append(newHeaderObjects, existing)
		} else {
			newHeaderObjects = append(newHeaderObjects, map[string]interface{}{
				"name":         name,
				"display_name": "",
				"width":        "150",
				"visible":      true,
			})
		}
	}

	if headerOrderEntry != nil {
		headerOrderEntry["value"] = newHeaderOrderNames
	} else {
		headerOrderEntry = map[string]interface{}{
			"name":  "headerOrder",
			"value": newHeaderOrderNames,
		}
	}

	var newItemOrder []map[string]interface{}
	newItemOrder = append(newItemOrder, newHeaderObjects...)
	newItemOrder = append(newItemOrder, headerOrderEntry)
	newItemOrder = append(newItemOrder, otherItems...)

	updatedItemOrder, err := json.Marshal(newItemOrder)
	if err != nil {
		tlog.Errorw("Failed to marshal updated item order",
			"workspace_id", workspaceID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.grid_headers_update_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.UpdateViewItemOrder(workspaceID, tableID, viewID, updatedItemOrder); err != nil {
		tlog.Errorw("Failed to save updated grid headers",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"view_id", viewID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.grid_headers_update_failed", http.StatusInternalServerError)
	}

	a.publishViewChange(ctx, viewID, projectChange{kind: "UPDATE_GRD_HEADER_ORDER", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"value": headers, "view_id": viewID}})

	return headers, nil
}

func (a *App) UpdateCalculationsField(ctx context.Context, workspaceID, tableID, fieldName string, formula *model.FormulaSpec, user model.User) *model.AppError {
	// A formula is part of the field, so changing it is editing the field,
	// not a task.
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionEditFields, model.PermissionEditFields) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if !formula.IsValid() {
		return model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	if appErr := a.checkRollupFormula(ctx, workspaceID, tableID, formula); appErr != nil {
		return appErr
	}

	if appErr := a.checkExpressionFormula(ctx, tableID, formula); appErr != nil {
		return appErr
	}

	if err := a.Store.Workspace.UpdateFieldFormula(ctx, workspaceID, tableID, fieldName, formula); err != nil {
		tlog.Errorw("Failed to update field formula", "workspace_id", workspaceID, "table_id", tableID, "field", fieldName, "error", err)
		return model.NewAppError("workspace.field_formula_update_failed", http.StatusInternalServerError)
	}

	a.forgetRowFormulas(tableID)
	if err := a.ensureTypedColumns(ctx, tableID); err != nil {
		tlog.Warnw("Failed to add a table's typed number columns; a later read tries again", "table_id", tableID, "error", err)
	}

	a.publishProjectChange(ctx, projectChange{kind: "field_formula_updated", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"field_name": fieldName, "formula": formula}, revealsField: fieldName})

	if engine := a.tableCalculationsOf(ctx, tableID); engine != nil && (engine.has(fieldName) || engine.rollupOf(fieldName) != nil) {
		fields := engine.readers(fieldName)
		a.refreshStoredValues(ctx, workspaceID, tableID, append(fields, a.setFieldsReading(ctx, tableID, fields)...))
	}

	return nil
}

// isPersonField reports whether a table's column holds a user.
func (a *App) isPersonField(tableID, field string) (bool, error) {
	if field == "assignee" {
		return true, nil
	}

	names, err := a.Store.Workspace.GetPersonFieldNamesForTable(tableID)
	return slices.Contains(names, field), err
}

// writableColumn reports whether a request may set the column: it has to be
// one of the table's own columns, spelled exactly as the table spells it,
// since MySQL would also accept ID for id, and not one the server keeps.
func (a *App) writableColumn(ctx context.Context, tableName, column string) bool {
	if column == "" || model.IsServerKeptColumn(column) {
		return false
	}

	names, err := a.Store.Workspace.GetColumnNames(ctx, tableName)
	return err == nil && slices.Contains(names, column)
}

func (a *App) AddMemberToTask(ctx context.Context, workspaceID string, tableID string, taskID string, userID string, fieldName string, user model.User) (*model.User, *model.AppError) {
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireEditableField(user, workspaceID, tableID, fieldName); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireUnlockedField(ctx, user, workspaceID, tableID, taskID, fieldName); appErr != nil {
		return nil, appErr
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
	}

	if !a.writableColumn(ctx, tableName, fieldName) {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	if userID != "" {
		members, err := a.Store.Workspace.GetMemberUserIDs(ctx, workspaceID, []string{userID})
		if err != nil {
			tlog.Errorw("Failed to check the assignee's membership", "workspace_id", workspaceID, "user_id", userID, "error", err)
			return nil, model.NewAppError("workspace.member_to_task_add_failed", http.StatusInternalServerError)
		}

		if len(members) == 0 {
			return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
		}
	}

	var viewersBefore map[string]bool
	if fieldName == "assignee" {
		viewersBefore = a.scopedViewers(ctx, workspaceID, tableID, []string{taskID})[taskID]
	}

	err = a.Store.Workspace.CreateMemberToTask(ctx, workspaceID, tableID, taskID, userID, fieldName)
	if errors.Is(err, model.ErrDocumentClosed) {
		return nil, model.NewAppError("workspace.document_closed", http.StatusConflict)
	}

	if err != nil {
		tlog.Errorw("Failed to add member to task",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.member_to_task_add_failed", http.StatusInternalServerError)
	}

	if fieldName == "assignee" {
		a.publishTaskUpdate(ctx, workspaceID, tableID, taskID, viewersBefore)
	} else {
		a.publishTaskRow(ctx, "task_updated", workspaceID, tableID, taskID)
	}

	var workspaceTaskMember *model.User
	if userID != "" {
		var err error
		workspaceTaskMember, err = a.Store.User.Get(userID)
		if err != nil {
			tlog.Errorw("Failed to fetch assigned user",
				"user_id", userID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.member_to_task_add_failed", http.StatusInternalServerError)
		}
	}

	workspaceTaskName, err := a.Store.Workspace.GetTaskNameByID(workspaceID, tableID, taskID)
	if err != nil {
		tlog.Errorw("Failed to get task name for notification",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_name_failed", http.StatusInternalServerError)
	}

	mainViewID, err := a.Store.Workspace.GetMainViewByTableID(workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to get main view for notification",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.task_main_view_failed", http.StatusInternalServerError)
	}

	a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_TASK_ASSIGNED, map[string]interface{}{
		"userID":   userID,
		"taskName": *workspaceTaskName,
		"tableID":  tableID,
		"taskID":   taskID,
		"viewID":   mainViewID,
	})

	a.RecordActivity(user.ID, model.AppProjects, model.ActivityTaskAssigned, tableID, taskID, map[string]any{
		"workspaceID": workspaceID,
		"AddedUser":   userID,
		"taskName":    *workspaceTaskName,
		"tableID":     tableID,
		"taskID":      taskID,
		"viewID":      mainViewID,
	})

	return workspaceTaskMember, nil
}

func (a *App) AddWorkspaceFolder(ctx context.Context, workspaceID string, name string, parentFolderID string, user model.User) (*model.WorkspaceFolder, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspace) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	workspaceFolder, err := a.Store.Workspace.CreateFolder(dbCtx, workspaceID, name, parentFolderID, model.NewID())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, model.NewAppError("workspace.folder_not_found", http.StatusNotFound)
	case err != nil:
		tlog.Errorw("Failed to add workspace folder",
			"workspace_id", workspaceID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.folder_add_failed", http.StatusInternalServerError)
	}

	parent := workspaceFolder.ParentFolderID
	if parent == "" {
		parent = workspaceID
	}

	a.publishProjectChange(ctx, projectChange{kind: "CREATE_FOLDER", workspaceID: workspaceID,
		data: map[string]any{"data": map[string]any{"id": workspaceFolder.ID, "name": workspaceFolder.Name, "parent_folder_id": parent, "workspace_id": workspaceID}}})
	return workspaceFolder, nil
}

func (a *App) DeleteWorkspaceTableSingleField(ctx context.Context, workspaceID string, tableID string, fieldID string, linkedTableID string, user model.User) (bool, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) &&
		!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateFields, model.PermissionCreateFields) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	// The option table comes from the request, and the row is deleted from it
	// outright, so it must be one of this table's.
	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()
	isOption, err := a.Store.Workspace.IsOptionTableOf(dbCtx, tableID, linkedTableID)
	if err != nil {
		tlog.Errorw("Failed to check the option table", "table_id", tableID, "linked_table_id", linkedTableID, "error", err)
		return false, model.NewAppError("workspace.single_field_delete_failed", http.StatusInternalServerError)
	}

	if !isOption {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	linkedTableName, err := a.Store.Workspace.GetTableName(linkedTableID)
	if err != nil {
		tlog.Errorw("Failed to get linked table name",
			"linked_table_id", linkedTableID,
			"error", err,
		)
		return false, model.NewAppError("workspace.single_field_delete_failed", http.StatusInternalServerError)
	}

	ok, err := a.Store.Workspace.DeleteTableSingleField(dbCtx, workspaceID, tableID, fieldID, linkedTableID, linkedTableName)
	if err != nil {
		tlog.Errorw("Failed to delete single select field",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"field_id", fieldID,
			"error", err,
		)
		return false, model.NewAppError("workspace.single_field_delete_failed", http.StatusInternalServerError)
	}

	a.storeOptionReadersAgain(ctx, workspaceID, linkedTableID)
	a.publishProjectChange(ctx, projectChange{kind: "DELETE_SINGLE_FIELD", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"delete_id": fieldID, "linked_table_id": linkedTableID}})

	return ok, nil
}

func (a *App) DeleteWorkspaceTableField(ctx context.Context, workspaceID string, tableID string, fieldID string, linkBothDirections bool, linkedID string, user model.User) (map[string]interface{}, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) &&
		!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateFields, model.PermissionCreateFields) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if fieldID == "name" {
		return nil, model.NewAppError("workspace.name_field_required", http.StatusConflict)
	}

	var parentFieldID, parentTableID string
	if linkBothDirections {
		var err error
		parentFieldID, parentTableID, err = a.Store.Workspace.GetFieldParentInfo(fieldID)
		if err != nil {
			tlog.Errorw("Failed to get field parent info",
				"workspace_id", workspaceID,
				"field_id", fieldID,
				"error", err,
			)
			return nil, model.NewAppError("workspace.table_field_delete_failed", http.StatusInternalServerError)
		}
	}

	if err := a.Store.Workspace.DeleteTableField(ctx, workspaceID, tableID, fieldID, parentFieldID); err != nil {
		if errors.Is(err, model.ErrFieldNotFound) {
			return nil, model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
		}

		if errors.Is(err, model.ErrFieldUsedByRules) {
			return nil, model.NewAppError("workspace.field_used_by_rules", http.StatusConflict)
		}

		tlog.Errorw("Failed to delete table field",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"field_id", fieldID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.table_field_delete_failed", http.StatusInternalServerError)
	}

	a.forgetRowFormulas(tableID, parentTableID)
	a.publishProjectChange(ctx, projectChange{kind: "DELETE_FIELD", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"field_id": fieldID, "linked_data": map[string]any{"parent_field_id": parentFieldID, "table_id": parentTableID}}})

	// Rollups and lookups over the field now show nothing, so the screens of
	// the tables that hold them read their rows again.
	a.publishStoredValuesRefreshed(ctx, workspaceID, tableID, nil)

	return map[string]interface{}{
		"parent_field_id": parentFieldID,
		"table_id":        parentTableID,
	}, nil
}

func (a *App) DeleteWorkspaceTableView(ctx context.Context, workspaceID string, tableID string, viewID string, user model.User) (bool, *model.AppError) {
	if appErr := a.requireViewAccess(ctx, user.ID, viewID); appErr != nil {
		return false, appErr
	}

	if !a.canChangeTableViews(user, workspaceID, tableID, model.PermissionDeleteTableView) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	deleted := projectChange{kind: "DELETE_VIEW", workspaceID: workspaceID, tableID: tableID, data: map[string]any{"delete_id": viewID}}
	if audience, err := a.viewAudience(ctx, viewID); err == nil {
		deleted.onlyUsers = audience
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	formImages, appErr := a.viewFormImages(dbCtx, workspaceID, tableID, viewID)
	if appErr != nil {
		return false, appErr
	}

	ok, err := a.Store.Workspace.DeleteTableView(dbCtx, workspaceID, tableID, viewID)
	if err != nil {
		tlog.Errorw("Failed to delete table view",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"view_id", viewID,
			"error", err,
		)
		return false, model.NewAppError("workspace.table_view_delete_failed", http.StatusInternalServerError)
	}

	if formImages != nil {
		a.removeFormImageFiles(ctx, formImages)
		a.removePendingFormFiles(ctx, viewID)
	}

	a.publishProjectChange(ctx, deleted)

	return ok, nil
}

func (a *App) taskDeleteCascades(tableID string, isSingleSelect bool) []model.DeleteCascade {
	var cascades []model.DeleteCascade
	if isSingleSelect {
		parentTable, fieldName, e := a.Store.Workspace.GetSingleSelectCascadeInfo(tableID)
		if e != nil {
			tlog.Warnw("Failed to get single-select cascade info", "table_id", tableID, "error", e)
		} else if parentTable != "" && fieldName != "" {
			cascades = append(cascades, model.DeleteCascade{TableName: parentTable, FieldName: fieldName})
		}
	} else {
		// As parent side (parent_table_item_id): junction tables where this table's items are linked TO
		parentJunctions, e := a.Store.Workspace.GetJunctionTablesForLinkedTable(tableID)
		if e != nil {
			tlog.Warnw("Failed to get parent-side junction tables", "table_id", tableID, "error", e)
		}

		for _, jt := range parentJunctions {
			cascades = append(cascades, model.DeleteCascade{TableName: jt, JunctionColumn: "parent_table_item_id"})
		}
		// As main side (table_item_id): junction tables where this table's items are the linker
		mainJunctions, e2 := a.Store.Workspace.GetJunctionTablesForMainTable(tableID)
		if e2 != nil {
			tlog.Warnw("Failed to get main-side junction tables", "table_id", tableID, "error", e2)
		}

		for _, jt := range mainJunctions {
			cascades = append(cascades, model.DeleteCascade{TableName: jt, JunctionColumn: "table_item_id"})
		}
	}

	return cascades
}

func (a *App) hiddenFieldsFor(user model.User, workspaceID, tableID string) map[string]bool {
	return hiddenOnly(a.restrictedFieldsFor(user, workspaceID, tableID))
}

func hiddenOnly(restricted map[string]string) map[string]bool {
	hidden := make(map[string]bool)
	for field, access := range restricted {
		if access == model.FieldAccessHidden {
			hidden[field] = true
		}
	}

	return hidden
}

// withoutHiddenLinkedNames leaves out the name of the field on the other
// table that a link pairs with when the user may not see that field, as
// hiddenIn tells for each table.
func withoutHiddenLinkedNames(headers []model.WorkspaceHeaders, hiddenIn func(tableID string) map[string]bool) []model.WorkspaceHeaders {
	for i, h := range headers {
		if h.LinkedName != "" && hiddenIn(h.ParentTableID)[h.LinkedName] {
			headers[i].LinkedName = ""
		}
	}

	return headers
}

// Filters and sorts are built from the headers, so this keeps them off
// hidden fields too.
func withoutHiddenHeaders(headers []model.WorkspaceHeaders, hidden map[string]bool) []model.WorkspaceHeaders {
	if len(hidden) == 0 {
		return headers
	}

	kept := make([]model.WorkspaceHeaders, 0, len(headers))
	for _, h := range headers {
		if !hidden[h.Name] {
			kept = append(kept, h)
		}
	}

	return kept
}

// A grid view's column order names every field with its label, so the
// hidden ones are left out of it too.
func withoutHiddenColumns(views []model.WorkspaceView, hidden map[string]bool) []model.WorkspaceView {
	out := make([]model.WorkspaceView, len(views))
	for i, v := range views {
		out[i] = v
		if v.ViewType != "grid" {
			continue
		}

		var columns []map[string]interface{}
		if json.Unmarshal([]byte(v.TaskOrder), &columns) != nil || columns == nil {
			continue
		}

		kept := make([]map[string]interface{}, 0, len(columns))
		for _, c := range columns {
			name, _ := c["name"].(string)
			if hidden[name] {
				continue
			}

			if names, ok := c["value"].([]interface{}); ok && name == "headerOrder" {
				c["value"] = slices.DeleteFunc(names, func(n interface{}) bool { s, _ := n.(string); return hidden[s] })
			}

			kept = append(kept, c)
		}

		if order, err := json.Marshal(kept); err == nil {
			out[i].TaskOrder = string(order)
		}
	}

	return out
}

func markReadOnlyHeaders(headers []model.WorkspaceHeaders, restricted map[string]string) []model.WorkspaceHeaders {
	if len(restricted) == 0 {
		return headers
	}

	marked := slices.Clone(headers)
	for i := range marked {
		if restricted[marked[i].Name] == model.FieldAccessReadOnly {
			marked[i].ReadOnly = true
		}
	}

	return marked
}

func stripHiddenValues(rows []map[string]interface{}, hidden map[string]bool) {
	if len(hidden) == 0 {
		return
	}

	for _, row := range rows {
		for field := range hidden {
			delete(row, field)
		}

		if locked, ok := row["locked_fields"].([]string); ok {
			row["locked_fields"] = slices.DeleteFunc(slices.Clone(locked), func(field string) bool { return hidden[field] })
		}
	}
}

func stripHiddenTaskValues(task *map[string]interface{}, hidden map[string]bool) {
	if task != nil {
		stripHiddenValues([]map[string]interface{}{*task}, hidden)
	}
}

// They would let the user guess the hidden values.
func withoutHiddenFilters(filters model.FilterPayload, hidden map[string]bool) model.FilterPayload {
	if len(hidden) == 0 {
		return filters
	}

	keep := func(fs []model.Filter) []model.Filter {
		kept := make([]model.Filter, 0, len(fs))
		for _, f := range fs {
			if !hidden[f.Field] {
				kept = append(kept, f)
			}
		}

		return kept
	}

	filters.FlatFilters = keep(filters.FlatFilters)
	groups := make([]model.FilterGroup, 0, len(filters.Groups))
	for _, g := range filters.Groups {
		g.Filters = keep(g.Filters)
		groups = append(groups, g)
	}

	filters.Groups = groups

	sorts := make([]model.SortParam, 0, len(filters.Sort))
	for _, s := range filters.Sort {
		if !hidden[s.Field] {
			sorts = append(sorts, s)
		}
	}

	filters.Sort = sorts

	return filters
}

// withoutUnseenLinkNames leaves out the filters and sorts on a link field
// whose linked table the user may not see, or whose names they may not read,
// as ordering by those names would show how they compare.
func (a *App) withoutUnseenLinkNames(ctx context.Context, user model.User, workspaceID string, headers []model.WorkspaceHeaders, filters model.FilterPayload) model.FilterPayload {
	asked := map[string]bool{}
	for _, f := range filters.FlatFilters {
		asked[f.Field] = true
	}

	for _, g := range filters.Groups {
		for _, f := range g.Filters {
			asked[f.Field] = true
		}
	}

	for _, s := range filters.Sort {
		asked[s.Field] = true
	}

	unseen := map[string]bool{}
	for _, h := range headers {
		if !asked[h.Name] || h.ParentTableID == "" || h.SingleSelect {
			continue
		}

		if !a.canReadTable(ctx, user, workspaceID, h.ParentTableID) || a.hiddenFieldsFor(user, workspaceID, h.ParentTableID)["name"] {
			unseen[h.Name] = true
		}
	}

	return withoutHiddenFilters(filters, unseen)
}

// A new row has no status yet, so only a move listed from any status can
// start it at one.
func (a *App) statusMoveAllowed(user model.User, workspaceID, tableID, from, to string) (allowed, locks bool) {
	if from == to {
		return true, false
	}

	moves, limited := a.resolveAccess(a.buildAccessInput(user, workspaceID)).StatusMoves(tableID)
	if !limited {
		return true, false
	}

	return statusMovesAllow(moves, from, to)
}

func statusMovesAllow(moves []model.StatusMove, from, to string) (allowed, locks bool) {
	for _, m := range moves {
		if (m.FromStatus == "" || m.FromStatus == from) && m.ToStatus == to {
			allowed = true
			locks = locks || m.LocksRow
		}
	}

	return allowed, locks
}

// newRowStatuses are the statuses a new row may start in, as
// statusMoveAllowed judges a move from no status; nil when the user's roles
// do not limit status moves on the table.
func (a *App) newRowStatuses(user model.User, workspaceID, tableID string) *[]string {
	moves, limited := a.resolveAccess(a.buildAccessInput(user, workspaceID)).StatusMoves(tableID)
	if !limited {
		return nil
	}

	statuses := []string{}
	for _, m := range moves {
		if allowed, _ := statusMovesAllow(moves, "", m.ToStatus); allowed && !slices.Contains(statuses, m.ToStatus) {
			statuses = append(statuses, m.ToStatus)
		}
	}

	return &statuses
}

// The status stays editable so the row keeps moving through the workflow.
func (a *App) lockRowOnArrival(ctx context.Context, workspaceID, tableID, taskID string) {
	fields := a.rowLockFields(tableID)
	if err := a.Store.Workspace.LockRowFields(ctx, workspaceID, tableID, taskID, fields); err != nil {
		tlog.Warnw("Failed to lock a row on its status move", "task_id", taskID, "error", err)
	}
}

// rowLockFields are the fields a status move that locks the row locks: all
// but the status, so the row keeps moving through the workflow.
func (a *App) rowLockFields(tableID string) []string {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil
	}

	var fields []string
	for _, h := range a.buildTableHeaders(tableID, colTypes, false, true) {
		if h.Name == "status" || (unlimitableFields[h.Name] && h.Name != "name") {
			continue
		}

		fields = append(fields, h.Name)
	}

	return fields
}

func (a *App) fieldNameByID(tableID, fieldID string) string {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return ""
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return ""
	}

	for _, h := range a.buildTableHeaders(tableID, colTypes, false, true) {
		if h.ID == fieldID {
			return h.Name
		}
	}

	return ""
}

// Roles that could not be read hide every field of the table.
func (a *App) restrictedFieldsFor(user model.User, workspaceID, tableID string) map[string]string {
	in := a.buildAccessInput(user, workspaceID)
	if !in.Unread {
		return a.resolveAccess(in).RestrictedFields(tableID)
	}

	hidden := map[string]string{}
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return hidden
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return hidden
	}

	for _, c := range colTypes {
		hidden[c.Name()] = model.FieldAccessHidden
	}

	return hidden
}

func (a *App) requireEditableField(user model.User, workspaceID, tableID, field string) *model.AppError {
	if _, limited := a.restrictedFieldsFor(user, workspaceID, tableID)[field]; limited {
		return model.NewAppError("workspace.field_not_editable", http.StatusForbidden)
	}

	return nil
}

// An explicit grant only: the workspace-wide permission or, under a
// per-table role, that table's own edit_locked_fields entry.
func (a *App) canEditLockedFields(user model.User, workspaceID, tableID string) bool {
	// The workspace's admin role always may, without a stored grant.
	if a.holdsProjectWorkspaceAdmin(user, workspaceID) || a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionEditLockedFields) {
		return true
	}

	// Without enterprise roles every row action resolves to allowed, which is
	// no grant at all.
	if a.WorkspaceRoles == nil {
		return false
	}

	in := a.buildAccessInput(user, workspaceID)
	if onlyWorkspaceLevelRoles(in.Roles) || len(in.Roles) == 0 {
		return false
	}

	return a.resolveAccess(in).CanPerformRowAction(tableID, model.PermissionEditLockedFields, model.PermissionEditLockedFields)
}

// requireUnlockedField refuses a change to a field locked on the task, unless
// the user holds the grant to edit locked fields. It serves the paths that
// have no override for the user to confirm.
func (a *App) requireUnlockedField(ctx context.Context, user model.User, workspaceID, tableID, taskID, field string) *model.AppError {
	locked, err := a.Store.Workspace.IsFieldLocked(ctx, tableID, taskID, field)
	if err != nil {
		tlog.Errorw("Failed to check field lock", "table_id", tableID, "task_id", taskID, "field", field, "error", err)
		return model.NewAppError("workspace.field_update_failed", http.StatusInternalServerError)
	}

	if locked && !a.canEditLockedFields(user, workspaceID, tableID) {
		return model.NewAppError("workspace.field_locked", http.StatusForbidden)
	}

	return nil
}

func (a *App) DeleteWorkspaceTask(ctx context.Context, workspaceID string, tableID string, taskID string, user model.User) (bool, *model.AppError) {
	parentID, optionField, err := a.optionTableField(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to check the option table", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
	}

	isOption := parentID != ""

	if isOption && !a.canManageOptions(user, workspaceID, parentID) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if !isOption && !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionDeleteTask, model.PermissionDeleteTask) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if isOption {
		builtIn, err := a.isBuiltInStatus(tableID, optionField, taskID)
		if err != nil {
			tlog.Errorw("Failed to get option name", "table_id", tableID, "option_id", taskID, "error", err)
			return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
		}

		if builtIn {
			return false, model.NewAppError("workspace.task_delete_protected", http.StatusBadRequest)
		}
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return false, appErr
	}

	tableName, isSingleSelect, metaErr := a.Store.Workspace.GetTableMeta(tableID)
	if metaErr != nil {
		tlog.Errorw("Failed to get table meta for delete",
			"workspace_id", workspaceID, "table_id", tableID, "error", metaErr)
		return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
	}

	cascades := a.taskDeleteCascades(tableID, isSingleSelect)

	deleted := projectChange{kind: "task_deleted", workspaceID: workspaceID, tableID: tableID}
	if isSingleSelect {
		deleted.data = map[string]any{"row_id": taskID}
	} else {
		deleted.task = a.taskRef(tableID, taskID)
	}

	// A subtask is part of its parent's work, so it goes with it.
	taskIDs := []string{taskID}
	var subtasksDeleted []projectChange
	if !isSingleSelect {
		subtasks, err := a.Store.Workspace.GetSubtaskIDs(ctx, tableName, taskID, nil, model.SQLFilter{})
		if err != nil {
			tlog.Errorw("Failed to find the subtasks of a deleted task", "workspace_id", workspaceID, "table_id", tableID, "error", err)
			return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
		}

		// A user who sees only their own tasks may not delete, with theirs,
		// subtasks assigned to others that they cannot see.
		if access := a.rowScope(user, workspaceID, tableID); access.SQL != "" {
			visible, err := a.Store.Workspace.GetSubtaskIDs(ctx, tableName, taskID, nil, access)
			if err != nil {
				tlog.Errorw("Failed to find the subtasks of a deleted task", "workspace_id", workspaceID, "table_id", tableID, "error", err)
				return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
			}

			if len(visible) != len(subtasks) {
				return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
			}
		}

		for _, id := range subtasks {
			taskIDs = append(taskIDs, id)
			subtasksDeleted = append(subtasksDeleted, projectChange{
				kind:        "task_deleted",
				workspaceID: workspaceID,
				tableID:     tableID,
				task:        a.taskRef(tableID, id),
			})
		}

		// A locked subtask goes with its parent, so it blocks the parent too.
		locked, err := a.Store.Workspace.AnyRowLocked(ctx, tableID, taskIDs)
		if err != nil {
			tlog.Errorw("Failed to check the locks of a deleted task", "workspace_id", workspaceID, "table_id", tableID, "error", err)
			return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
		}

		if locked && !a.canEditLockedFields(user, workspaceID, tableID) {
			return false, model.NewAppError("workspace.row_locked", http.StatusForbidden)
		}
	}

	lines, appErr := a.linesDeletedWith(ctx, user, workspaceID, tableID, taskIDs, isSingleSelect)
	if appErr != nil {
		return false, appErr
	}

	for _, l := range lines {
		for _, id := range l.TaskIDs {
			subtasksDeleted = append(subtasksDeleted, projectChange{kind: "task_deleted", workspaceID: workspaceID, tableID: l.TableID, task: a.taskRef(l.TableID, id)})
		}
	}

	// Who sees a task under a row rule is read from the row, which is gone
	// once deleted, so those users are found first.
	scopedBefore := map[string]map[string]map[string]bool{tableID: a.scopedViewers(ctx, workspaceID, tableID, taskIDs)}
	for _, l := range lines {
		scopedBefore[l.TableID] = a.scopedViewers(ctx, workspaceID, l.TableID, l.TaskIDs)
	}

	// The lines' own rollup parents change too, but the rows deleted with
	// them are no parents to tell.
	gone := map[string]bool{}
	for _, id := range taskIDs {
		gone[tableID+"/"+id] = true
	}

	for _, l := range lines {
		for _, id := range l.TaskIDs {
			gone[l.TableID+"/"+id] = true
		}
	}

	rollupsBefore := []map[string][]string{a.rollupParentsOf(ctx, tableID, taskIDs)}
	for _, l := range lines {
		parents := a.rollupParentsOf(ctx, l.TableID, l.TaskIDs)
		for table, ids := range parents {
			parents[table] = slices.DeleteFunc(ids, func(id string) bool { return gone[table+"/"+id] })
		}

		rollupsBefore = append(rollupsBefore, parents)
	}

	ok, err := a.Store.Workspace.DeleteTaskTx(ctx, tableID, tableName, user.ID, isSingleSelect, taskIDs, cascades, lines...)
	if errors.Is(err, model.ErrDocumentClosed) {
		return false, model.NewAppError("workspace.document_closed", http.StatusConflict)
	}

	if err != nil {
		tlog.Errorw("Failed to delete task",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"error", err,
		)
		return false, model.NewAppError("workspace.task_delete_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, deleted)
	for _, change := range subtasksDeleted {
		a.publishProjectChange(ctx, change)
	}

	// The row is gone, so the scope check of the deletion above leaves out
	// the users who saw it under a row rule. They are told here, with only
	// its id, so that other tables' links to it drop it too.
	for table, viewers := range scopedBefore {
		for id, users := range viewers {
			a.publishProjectChange(ctx, projectChange{kind: "task_deleted", workspaceID: workspaceID, tableID: table,
				data: map[string]any{"task": map[string]any{"id": id}}, onlyUsers: users})
		}
	}

	a.publishDocuments(ctx, workspaceID, tableID, taskIDs)
	a.publishRollupParents(ctx, workspaceID, rollupsBefore...)

	// The cells that held the option are emptied in the table it belongs to,
	// whose viewers hear of the option table only if their role shows it.
	if isOption {
		a.storeOptionReadersAgain(ctx, workspaceID, tableID)
		a.publishStoredValuesRefreshed(ctx, workspaceID, parentID, []string{optionField})

		return ok, nil
	}

	workspaceTaskName, err := a.Store.Workspace.GetTaskNameByID(workspaceID, tableID, taskID)
	if err != nil {
		tlog.Errorw("Failed to get task name for notification",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"task_id", taskID,
			"error", err,
		)
		return ok, nil
	}

	mainViewID, err := a.Store.Workspace.GetMainViewByTableID(workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to get main view for notification",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return ok, nil
	}

	a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_TASK_DELETED, map[string]interface{}{
		"taskName": *workspaceTaskName,
		"tableID":  tableID,
		"taskID":   taskID,
		"viewID":   mainViewID,
	})

	a.RecordActivity(user.ID, model.AppProjects, model.ActivityTaskDeleted, tableID, taskID, map[string]any{
		"workspaceID": workspaceID,
		"taskName":    *workspaceTaskName,
		"tableID":     tableID,
		"taskID":      taskID,
		"viewID":      mainViewID,
	})

	return ok, nil
}

func (a *App) DeleteTable(ctx context.Context, workspaceID string, tableID string, user model.User) ([]map[string]interface{}, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionDeleteWorkspaceTable) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	table, err := a.Store.Workspace.DeleteTable(ctx, workspaceID, tableID, time.Now().Unix())
	if used := (*model.TableUsedByRulesError)(nil); errors.As(err, &used) {
		params := map[string]any{"table": used.Table, "field": used.Field}
		return nil, model.NewAppErrorWithParams("workspace.table_used_by_rules", http.StatusConflict, params)
	}

	if err != nil {
		tlog.Errorw("Failed to delete table",
			"workspace_id", workspaceID,
			"table_id", tableID,
			"error", err,
		)
		return nil, model.NewAppError("workspace.table_delete_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "DELETE_TABLE", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"delete_id": tableID}})
	a.publishLinkedFieldsGone(ctx, workspaceID, table)
	a.turnOffTableAutomations(ctx, tableID)
	return table, nil
}

// GetLinkingTables returns the tables whose link columns would go with a
// table, or with the tables in a folder when folderID is set, so the delete
// can warn about them first.
func (a *App) GetLinkingTables(ctx context.Context, workspaceID, tableID, folderID string, user model.User) ([]model.LinkingTable, *model.AppError) {
	permission := model.PermissionDeleteWorkspaceTable
	if folderID != "" {
		permission = model.PermissionDeleteWorkspaceFolder
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, permission) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	dbCtx, cancel := a.dbCtx(ctx)
	defer cancel()

	tableIDs := []string{tableID}
	if folderID != "" {
		var err error
		tableIDs, err = a.Store.Workspace.GetFolderTableIDs(dbCtx, workspaceID, folderID)
		if err != nil {
			tlog.Errorw("Failed to get folder tables", "workspace_id", workspaceID, "folder_id", folderID, "error", err)
			return nil, model.NewAppError("workspace.linking_tables_failed", http.StatusInternalServerError)
		}
	}

	tables, err := a.Store.Workspace.GetLinkingTables(dbCtx, workspaceID, tableIDs)
	if err != nil {
		tlog.Errorw("Failed to get linking tables", "workspace_id", workspaceID, "table_id", tableID, "folder_id", folderID, "error", err)
		return nil, model.NewAppError("workspace.linking_tables_failed", http.StatusInternalServerError)
	}

	return tables, nil
}

// The deleting tab is told too, as nothing else takes those columns off its
// grid.
func (a *App) publishLinkedFieldsGone(ctx context.Context, workspaceID string, linkedFields []map[string]interface{}) {
	ctx = WithOriginClient(ctx, "")
	for _, group := range linkedFields {
		tableID, _ := group["table_id"].(string)
		fieldIDs, _ := group["field_ids"].([]string)
		for _, fieldID := range fieldIDs {
			a.publishProjectChange(ctx, projectChange{kind: "DELETE_FIELD", workspaceID: workspaceID, tableID: tableID,
				data: map[string]any{"field_id": fieldID}})
		}
	}
}

func (a *App) GetWorkspaceCurrentUser(user model.User, workspaceID string) (*model.WorkspaceMember, *model.AppError) {
	workspaceUser, err := a.Store.Workspace.GetUserByUserID(user.ID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace user", "workspace_id", workspaceID, "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.current_user_retrieval_failed", http.StatusInternalServerError)
	}

	// Group-only users have no workspace_members row, so build a synthetic one from group roles.
	if workspaceUser == nil {
		groupRoles, _ := a.Store.Workspace.GetGroupRolesForUser(user.ID, workspaceID)
		if len(groupRoles) == 0 {
			return nil, model.NewAppError("workspace.forbidden", http.StatusNotFound)
		}

		workspaceUser = &model.WorkspaceMember{
			UserID:      user.ID,
			WorkspaceID: workspaceID,
			Role:        strings.Join(groupRoles, " "),
		}
	}

	roleNames, _ := a.effectiveWorkspaceRoleNames(user.ID, workspaceID)
	workspaceUser.Role = strings.Join(roleNames, " ")

	roles, err := a.Store.Workspace.GetRolesByName(roleNames, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace roles", "workspace_id", workspaceID, "user_id", user.ID, "error", err)
		return nil, model.NewAppError("workspace.current_user_retrieval_failed", http.StatusInternalServerError)
	}

	var roleIDs []string
	hasWorkspaceLevelRole := false
	hasPerTableRole := false
	for _, role := range roles {
		workspaceUser.Permissions = append(workspaceUser.Permissions, role.Permissions...)
		roleIDs = append(roleIDs, role.ID)
		if role.PerTableMode {
			hasPerTableRole = true
		} else {
			hasWorkspaceLevelRole = true
		}
	}
	// Per-table gating only applies when user has no workspace-level role.
	// A workspace-level role grants full access regardless of any per-table roles.
	workspaceUser.PerTableMode = hasPerTableRole && !hasWorkspaceLevelRole

	if hasPerTableRole {
		tablePerms, err := a.Store.Workspace.GetTablePermissionsForRoles(roleIDs, workspaceID)
		if err != nil {
			tlog.Errorw("Failed to get table permissions", "workspace_id", workspaceID, "user_id", user.ID, "error", err)
			return nil, model.NewAppError("workspace.current_user_retrieval_failed", http.StatusInternalServerError)
		}

		workspaceUser.TablePermissions = tablePerms
	}

	return workspaceUser, nil
}

func (a *App) GetRoleTablePermissions(user model.User, workspaceID, roleID string) ([]model.TablePermission, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	perms, err := a.Store.Workspace.GetTablePermissionsForRole(roleID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get table permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return nil, model.NewAppError("workspace.table_permissions_retrieval_failed", http.StatusInternalServerError)
	}

	return perms, nil
}

func (a *App) UpdateRoleTablePermissions(user model.User, workspaceID, roleID string, perms []model.TablePermission) *model.AppError {
	if appErr := a.RequireWorkspaceRoles(); appErr != nil {
		return appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectRoleEdit(user, workspaceID, roleID); appErr != nil {
		return appErr
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if repeats(perms, func(p model.TablePermission) [2]string { return [2]string{p.TableID, p.Action} }) {
		return model.NewAppError("workspace.table_permissions_invalid", http.StatusBadRequest)
	}

	if err := a.Store.Workspace.UpdateTablePermissionsForRole(roleID, workspaceID, perms); err != nil {
		tlog.Errorw("Failed to set table permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return model.NewAppError("workspace.table_permissions_update_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return nil
}

// repeats reports whether two of the items share a key.
func repeats[T any, K comparable](items []T, key func(T) K) bool {
	seen := make(map[K]bool, len(items))
	for _, item := range items {
		k := key(item)
		if seen[k] {
			return true
		}

		seen[k] = true
	}

	return false
}

type RoleRuleField struct {
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	LinkedTableID string `json:"linked_table_id"`
}

func (a *App) linkFieldsOf(tableID string) ([]RoleRuleField, error) {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, err
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, err
	}

	fields := []RoleRuleField{}
	for _, h := range a.buildTableHeaders(tableID, colTypes, false, true) {
		if h.LinkedID == "" || h.ParentTableID == "" || h.SingleSelect {
			continue
		}

		display := h.DisplayName
		if display == "" {
			display = h.Name
		}

		fields = append(fields, RoleRuleField{Name: h.Name, DisplayName: display, LinkedTableID: h.ParentTableID})
	}

	return fields, nil
}

func (a *App) GetTableLinkFieldsForRoleEditor(ctx context.Context, user model.User, workspaceID, tableID string) ([]RoleRuleField, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	fields, err := a.linkFieldsOf(tableID)
	if err != nil {
		tlog.Errorw("Failed to list link fields for role editor", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.row_rules_retrieval_failed", http.StatusInternalServerError)
	}

	return fields, nil
}

type RoleFieldInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// unlimitableFields are kept for every role: the row's own name, since every
// view shows the row by it, and the columns the server keeps.
var unlimitableFields = map[string]bool{
	"name": true, "id": true, "created_by": true, "created_at": true,
	"updated_at": true, "deleted_at": true, "parent_task_id": true,
}

func (a *App) limitableFieldsOf(tableID string) ([]RoleFieldInfo, error) {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, err
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, err
	}

	fields := []RoleFieldInfo{}
	for _, h := range a.buildTableHeaders(tableID, colTypes, false, true) {
		if unlimitableFields[h.Name] {
			continue
		}

		display := h.DisplayName
		if display == "" {
			display = h.Name
		}

		fields = append(fields, RoleFieldInfo{Name: h.Name, DisplayName: display})
	}

	return fields, nil
}

func (a *App) GetTableFieldsForRoleEditor(ctx context.Context, user model.User, workspaceID, tableID string) ([]RoleFieldInfo, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	fields, err := a.limitableFieldsOf(tableID)
	if err != nil {
		tlog.Errorw("Failed to list fields for role editor", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.field_permissions_retrieval_failed", http.StatusInternalServerError)
	}

	return fields, nil
}

func (a *App) GetRoleFieldPermissions(ctx context.Context, user model.User, workspaceID, roleID string) ([]model.FieldPermission, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	perms, err := a.Store.Workspace.GetFieldPermissionsForRole(ctx, roleID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get field permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return nil, model.NewAppError("workspace.field_permissions_retrieval_failed", http.StatusInternalServerError)
	}

	return perms, nil
}

func (a *App) UpdateRoleFieldPermissions(ctx context.Context, user model.User, workspaceID, roleID string, perms []model.FieldPermission) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectRoleEdit(user, workspaceID, roleID); appErr != nil {
		return appErr
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	invalid := model.NewAppError("workspace.field_permissions_invalid", http.StatusBadRequest)
	if repeats(perms, func(p model.FieldPermission) [2]string { return [2]string{p.TableID, p.FieldName} }) {
		return invalid
	}
	fieldsByTable := make(map[string]map[string]bool)
	for _, p := range perms {
		if p.Access != model.FieldAccessReadOnly && p.Access != model.FieldAccessHidden {
			return invalid
		}

		fields, ok := fieldsByTable[p.TableID]
		if !ok {
			if a.CheckTableInWorkspace(ctx, workspaceID, p.TableID) != nil {
				return invalid
			}

			limitable, err := a.limitableFieldsOf(p.TableID)
			if err != nil {
				tlog.Errorw("Failed to list fields for field permissions", "table_id", p.TableID, "error", err)
				return model.NewAppError("workspace.field_permissions_update_failed", http.StatusInternalServerError)
			}

			fields = make(map[string]bool, len(limitable))
			for _, f := range limitable {
				fields[f.Name] = true
			}

			fieldsByTable[p.TableID] = fields
		}

		if !fields[p.FieldName] {
			return invalid
		}
	}

	if err := a.Store.Workspace.UpdateFieldPermissionsForRole(ctx, roleID, workspaceID, perms); err != nil {
		tlog.Errorw("Failed to set field permissions for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return model.NewAppError("workspace.field_permissions_update_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return nil
}

type RoleStatusOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *App) statusOptionsOf(ctx context.Context, tableID string) ([]RoleStatusOption, error) {
	rows, err := a.Store.Workspace.GetStatusOptions(ctx, tableID)
	if err != nil {
		return nil, err
	}

	options := make([]RoleStatusOption, 0, len(rows))
	for _, r := range rows {
		options = append(options, RoleStatusOption{ID: r["id"], Name: r["name"]})
	}

	return options, nil
}

func (a *App) GetTableStatusesForRoleEditor(ctx context.Context, user model.User, workspaceID, tableID string) ([]RoleStatusOption, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(ctx, workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	options, err := a.statusOptionsOf(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to list statuses for role editor", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.status_moves_retrieval_failed", http.StatusInternalServerError)
	}

	return options, nil
}

func (a *App) GetRoleStatusMoves(ctx context.Context, user model.User, workspaceID, roleID string) ([]model.StatusMove, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	moves, err := a.Store.Workspace.GetStatusMovesForRole(ctx, roleID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get status moves for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return nil, model.NewAppError("workspace.status_moves_retrieval_failed", http.StatusInternalServerError)
	}

	return moves, nil
}

// An empty from means any status.
func (a *App) UpdateRoleStatusMoves(ctx context.Context, user model.User, workspaceID, roleID string, moves []model.StatusMove) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectRoleEdit(user, workspaceID, roleID); appErr != nil {
		return appErr
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	invalid := model.NewAppError("workspace.status_moves_invalid", http.StatusBadRequest)
	if repeats(moves, func(m model.StatusMove) [3]string { return [3]string{m.TableID, m.FromStatus, m.ToStatus} }) {
		return invalid
	}
	statusesByTable := make(map[string]map[string]bool)
	for _, m := range moves {
		statuses, ok := statusesByTable[m.TableID]
		if !ok {
			if a.CheckTableInWorkspace(ctx, workspaceID, m.TableID) != nil {
				return invalid
			}

			options, err := a.statusOptionsOf(ctx, m.TableID)
			if err != nil {
				tlog.Errorw("Failed to list statuses for status moves", "table_id", m.TableID, "error", err)
				return model.NewAppError("workspace.status_moves_update_failed", http.StatusInternalServerError)
			}

			statuses = make(map[string]bool, len(options))
			for _, o := range options {
				statuses[o.ID] = true
			}

			statusesByTable[m.TableID] = statuses
		}

		if !statuses[m.ToStatus] || (m.FromStatus != "" && !statuses[m.FromStatus]) || m.FromStatus == m.ToStatus {
			return invalid
		}
	}

	if err := a.Store.Workspace.UpdateStatusMovesForRole(ctx, roleID, workspaceID, moves); err != nil {
		tlog.Errorw("Failed to set status moves for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return model.NewAppError("workspace.status_moves_update_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return nil
}

func (a *App) GetRoleRowRules(ctx context.Context, user model.User, workspaceID, roleID string) ([]model.RowRule, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	rules, err := a.Store.Workspace.GetRowRulesForRole(ctx, roleID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get row rules for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return nil, model.NewAppError("workspace.row_rules_retrieval_failed", http.StatusInternalServerError)
	}

	return rules, nil
}

func (a *App) UpdateRoleRowRules(ctx context.Context, user model.User, workspaceID, roleID string, rules []model.RowRule) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.guardProjectRoleEdit(user, workspaceID, roleID); appErr != nil {
		return appErr
	}

	if _, err := a.Store.Workspace.GetRoleByID(workspaceID, roleID); err != nil {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	invalid := model.NewAppError("workspace.row_rules_invalid", http.StatusBadRequest)
	if repeats(rules, func(r model.RowRule) [3]string { return [3]string{r.TableID, r.FieldName, r.RecordID} }) {
		return invalid
	}
	fieldsByTable := make(map[string]map[string]bool)
	for _, r := range rules {
		if r.RecordID == "" {
			return invalid
		}

		// A rule without a field names records of its own table.
		if r.FieldName == "" {
			if a.CheckTableInWorkspace(ctx, workspaceID, r.TableID) != nil {
				return invalid
			}

			continue
		}

		fields, ok := fieldsByTable[r.TableID]
		if !ok {
			if a.CheckTableInWorkspace(ctx, workspaceID, r.TableID) != nil {
				return invalid
			}

			linkFields, err := a.linkFieldsOf(r.TableID)
			if err != nil {
				tlog.Errorw("Failed to list link fields for row rules", "table_id", r.TableID, "error", err)
				return model.NewAppError("workspace.row_rules_update_failed", http.StatusInternalServerError)
			}

			fields = make(map[string]bool, len(linkFields))
			for _, f := range linkFields {
				fields[f.Name] = true
			}

			fieldsByTable[r.TableID] = fields
		}

		if !fields[r.FieldName] {
			return invalid
		}
	}

	if err := a.Store.Workspace.UpdateRowRulesForRole(ctx, roleID, workspaceID, rules); err != nil {
		tlog.Errorw("Failed to set row rules for role", "workspace_id", workspaceID, "role_id", roleID, "error", err)
		return model.NewAppError("workspace.row_rules_update_failed", http.StatusInternalServerError)
	}

	a.roleRulesChanged()

	return nil
}

// GetWorkspaceTablesForRoleEditor returns all non-linked, non-single-select tables and
// folders for a workspace without any visibility filtering. Requires update_roles permission.
func (a *App) GetWorkspaceTablesForRoleEditor(workspaceID string, user model.User) ([]model.WorkspaceTable, []model.WorkspaceFolder, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateRoles) {
		return nil, nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	all, err := a.Store.Workspace.GetAllTablesBasic(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace tables for role editor", "workspace_id", workspaceID, "error", err)
		return nil, nil, model.NewAppError("workspace.tables_retrieval_failed", http.StatusInternalServerError)
	}

	tables := make([]model.WorkspaceTable, 0, len(all))
	for _, t := range all {
		if !t.Linked && !t.SingleSelect {
			tables = append(tables, t)
		}
	}

	rawFolders, err := a.Store.Workspace.GetFolders(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace folders for role editor", "workspace_id", workspaceID, "error", err)
		return nil, nil, model.NewAppError("workspace.details_retrieval_failed", http.StatusInternalServerError)
	}

	folders := buildFolderStructure(rawFolders, tables)
	return tables, folders, nil
}

func (a *App) DeleteWorkspaceAttachment(ctx context.Context, fileID, workspaceID string, user model.User) *model.AppError {
	attachment, appErr := a.workspaceAttachment(fileID, workspaceID, user)
	if appErr != nil {
		return appErr
	}

	if !a.CanPerformRowAction(user, workspaceID, attachment.TableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	field := a.fieldNameByID(attachment.TableID, attachment.FieldID)
	if restricted := a.restrictedFieldsFor(user, workspaceID, attachment.TableID); len(restricted) > 0 {
		if _, limited := restricted[field]; limited {
			return model.NewAppError("workspace.field_not_editable", http.StatusForbidden)
		}
	}

	if appErr := a.requireUnlockedField(ctx, user, workspaceID, attachment.TableID, attachment.TaskID, field); appErr != nil {
		return appErr
	}

	fileExt := filepath.Ext(attachment.Name)
	if attachment.StorageID != "" {
		subPath := attachment.WorkspaceID + "/" + attachment.TableID + "/" + attachment.TaskID + "/" + attachment.ID + fileExt
		filePath, err := a.BuildFilePath(attachment.StorageID, subPath, model.AppProjects)
		if err != nil {
			tlog.Errorw("Failed to build project file path for delete", "file_id", fileID, "error", err)
			return model.NewAppError("workspace.attachment_delete_failed", http.StatusInternalServerError)
		}

		backend, exists := a.FileStorageObjects[attachment.StorageID]
		if !exists {
			tlog.Errorw("Storage backend not available for delete", "storage_id", attachment.StorageID)
			return model.NewAppError("storage.not_available", http.StatusInternalServerError)
		}

		if err := backend.RemoveFile(ctx, filePath); err != nil {
			tlog.Errorw("Failed to delete file from storage", "filepath", filePath, "error", err)
			return model.NewAppError("workspace.attachment_delete_failed", http.StatusInternalServerError)
		}
	} else {
		filePath := path.Join("data", "projects",
			attachment.WorkspaceID,
			attachment.TableID,
			attachment.TaskID,
			attachment.ID+fileExt)
		if _, err := os.Stat(filePath); err == nil {
			if err := os.Remove(filePath); err != nil {
				tlog.Errorw("Failed to delete file from storage", "filepath", filePath, "error", err)
				return model.NewAppError("workspace.attachment_delete_failed", http.StatusInternalServerError)
			}
		} else if os.IsNotExist(err) {
			tlog.Warnw("File not found in storage, deleting DB record", "filepath", filePath)
		} else {
			tlog.Errorw("Failed to check file existence", "filepath", filePath, "error", err)
			return model.NewAppError("workspace.attachment_delete_failed", http.StatusInternalServerError)
		}
	}

	err := a.Store.Workspace.DeleteAttachment(fileID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to delete workspace attachment", "file_id", fileID, "workspace_id", workspaceID, "error", err)
		return model.NewAppError("workspace.attachment_delete_failed", http.StatusInternalServerError)
	}

	if attachment.TableID != "" && attachment.TaskID != "" {
		a.publishTaskRow(ctx, "task_updated", workspaceID, attachment.TableID, attachment.TaskID)
	}

	return nil
}

func (a *App) GetWorkspaceAttachment(ctx context.Context, fileID, workspaceID string, user model.User) (*model.WorkspaceAttachment, *model.AppError) {
	isMember, appErr := a.IsWorkspaceMember(workspaceID, user.ID)
	if appErr != nil {
		return nil, appErr
	}

	if !isMember && !a.IsWorkspaceMemberOrGroupMember(workspaceID, user.ID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	attachment, appErr := a.getAttachment(fileID, workspaceID)
	if appErr != nil {
		return nil, appErr
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	// A form's cover and logo are shown to whoever may open the form, which
	// includes members through a group and members who see only their own
	// tasks.
	form, appErr := a.formOfImage(ctx, attachment)
	if appErr != nil {
		return nil, appErr
	}

	if form != nil {
		if appErr := a.requireFormOpen(ctx, user, form); appErr != nil {
			return nil, appErr
		}

		return attachment, nil
	}

	// An app's cover and logo are shown to whoever may open the app.
	app, appErr := a.appOfImage(ctx, attachment)
	if appErr != nil {
		return nil, appErr
	}

	if app != nil {
		if appErr := a.enforceAppAccess(ctx, app, &user); appErr != nil {
			return nil, appErr
		}

		return attachment, nil
	}

	if !isMember {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireAttachmentAccess(ctx, user, workspaceID, attachment); appErr != nil {
		return nil, appErr
	}

	return attachment, nil
}

func (a *App) workspaceAttachment(fileID, workspaceID string, user model.User) (*model.WorkspaceAttachment, *model.AppError) {
	isMember, appErr := a.IsWorkspaceMember(workspaceID, user.ID)
	if appErr != nil {
		return nil, appErr
	}

	if !isMember {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	attachment, appErr := a.getAttachment(fileID, workspaceID)
	if appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireAttachmentAccess(context.Background(), user, workspaceID, attachment); appErr != nil {
		return nil, appErr
	}

	return attachment, nil
}

func (a *App) getAttachment(fileID, workspaceID string) (*model.WorkspaceAttachment, *model.AppError) {
	attachment, err := a.Store.Workspace.GetAttachment(fileID, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace attachment", "file_id", fileID, "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.attachment_retrieval_failed", http.StatusInternalServerError)
	}

	if attachment == nil {
		return nil, model.NewAppError("workspace.attachment_not_found", http.StatusNotFound)
	}

	return attachment, nil
}

func (a *App) SaveGridSort(workspace_id, table_id, view_id, sortData string, user model.User) (bool, *model.AppError) {
	if appErr := a.requireViewAccess(context.Background(), user.ID, view_id); appErr != nil {
		return false, appErr
	}

	if !a.ProjectWorkspaceHasPermission(user, workspace_id, model.PermissionUpdateWorkspaceView) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	success, err := a.Store.Workspace.UpdateGridSort(workspace_id, table_id, view_id, sortData, model.NewID())
	if err != nil {
		tlog.Errorw("Failed to save grid sort", "workspace_id", workspace_id, "table_id", table_id, "view_id", view_id, "error", err)
		return false, model.NewAppError("workspace.grid_sort_save_failed", http.StatusInternalServerError)
	}

	return success, nil
}

func (a *App) DeleteProjectWorkspace(ctx context.Context, workspaceID string, user model.User) (bool, *model.AppError) {
	if !a.holdsProjectWorkspaceAdmin(user, workspaceID) {
		return false, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return a.deleteProjectWorkspace(ctx, workspaceID, user)
}

func (a *App) deleteProjectWorkspace(ctx context.Context, workspaceID string, user model.User) (bool, *model.AppError) {
	workspace, err := a.Store.Workspace.Delete(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to delete workspace", "workspace_id", workspaceID, "error", err)
		return false, model.NewAppError("workspace.delete_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "DELETE_WORKSPACE", workspaceID: workspaceID})

	workspaceName, err := a.Store.Workspace.GetNameByID(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace name for notification", "workspace_id", workspaceID, "error", err)
		return workspace, nil
	}

	a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_DELETED, map[string]interface{}{
		"workspaceName": *workspaceName,
		"workspaceID":   workspaceID,
	})

	a.RecordActivity(user.ID, model.AppProjects, model.ActivityProjectDeleted, "workspace", workspaceID, map[string]any{
		"workspaceID":   workspaceID,
		"workspaceName": *workspaceName,
	})

	return workspace, nil
}

func (a *App) IsWorkspaceMember(workspaceID, userID string) (bool, *model.AppError) {
	isMember, err := a.Store.Workspace.IsMember(workspaceID, userID)
	if err != nil {
		tlog.Errorw("Failed to check workspace membership", "workspace_id", workspaceID, "user_id", userID, "error", err)
		return false, model.NewAppError("workspace.membership_check_failed", http.StatusInternalServerError)
	}

	return isMember, nil
}

// CreateWorkspaceTableField adds a field. The names given are only what it is
// called; its column, and the linked table's for a two-way link, are named
// from the field's own id.
func (a *App) CreateWorkspaceTableField(ctx context.Context, workspaceID string, tableID string, fieldType string, linkedTableID string, user model.User, selectedType string, linkBothDirections bool, fieldNameDisplay string, fieldNameInSecondTableDisplay string, headerUsage string, formula *model.FormulaSpec) (*model.WorkspaceHeaders, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionUpdateWorkspaceTable) &&
		!a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionCreateFields, model.PermissionCreateFields) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	fieldNameDisplay = strings.TrimSpace(fieldNameDisplay)
	if fieldNameDisplay == "" {
		return nil, model.NewAppError("workspace.field_name_empty", http.StatusBadRequest)
	}

	var sqlFieldType string
	switch fieldType {
	case "single select", "text", "assignee", "link", "calculations", "master link", "url", "file":
		sqlFieldType = "TEXT"
	case "bool":
		sqlFieldType = "BOOLEAN"
	case "number":
		sqlFieldType = "NUMERIC"
	case "date":
		sqlFieldType = "DATE"
	case "decimal":
		sqlFieldType = "DECIMAL(20,2)"
	default:
		return nil, model.NewAppError("workspace.field_type_invalid", http.StatusBadRequest)
	}

	// The UI always sends it; a request written by hand may not, and the
	// field would be stored with no type.
	if selectedType == "" {
		selectedType = fieldType
	}

	switch selectedType {
	case "", "single select", "text", "assignee", "link", "calculations", "master link", "url", "file", "bool", "number", "date", "decimal":
	default:
		return nil, model.NewAppError("workspace.field_type_invalid", http.StatusBadRequest)
	}

	if fieldType == "link" && linkedTableID == "" {
		return nil, model.NewAppError("workspace.link_table_id_empty", http.StatusBadRequest)
	}

	if fieldType == "calculations" && formula != nil && !formula.IsValid() {
		return nil, model.NewAppError("workspace.field_formula_invalid", http.StatusBadRequest)
	}

	if fieldType == "calculations" && formula != nil {
		if appErr := a.checkRollupFormula(ctx, workspaceID, tableID, formula); appErr != nil {
			return nil, appErr
		}

		if appErr := a.checkExpressionFormula(ctx, tableID, formula); appErr != nil {
			return nil, appErr
		}
	}

	// Only a link points at another table. Given to a single select, the
	// table would be saved as its options' parent.
	if fieldType != "link" {
		linkedTableID = ""
	}

	if linkedTableID != "" {
		if appErr := a.CheckTableInWorkspace(ctx, workspaceID, linkedTableID); appErr != nil {
			return nil, appErr
		}
	}

	fieldNameInSecondTableDisplay = strings.TrimSpace(fieldNameInSecondTableDisplay)
	if linkBothDirections && fieldNameInSecondTableDisplay == "" {
		return nil, model.NewAppError("workspace.field_name_second_invalid", http.StatusBadRequest)
	}

	mainFieldID := model.NewID()
	secondFieldID := model.NewID()
	fieldName := physicalName("c", mainFieldID)
	fieldNameInSecondTable := physicalName("c", secondFieldID)

	workspaceTableField, err := a.Store.Workspace.CreateTableField(model.CreateFieldParams{
		WorkspaceID:                   workspaceID,
		TableID:                       tableID,
		FieldName:                     fieldName,
		FieldType:                     fieldType,
		SQLFieldType:                  sqlFieldType,
		LinkedTableID:                 linkedTableID,
		UserID:                        user.ID,
		SelectedType:                  selectedType,
		LinkBothDirections:            linkBothDirections,
		FieldNameInSecondTable:        fieldNameInSecondTable,
		FieldNameDisplay:              fieldNameDisplay,
		FieldNameInSecondTableDisplay: fieldNameInSecondTableDisplay,
		HeaderUsage:                   headerUsage,
		Formula:                       formula,
		MainFieldID:                   mainFieldID,
		SecondFieldID:                 secondFieldID,
		LinkTableID:                   model.NewID(),
		SecondLinkID:                  model.NewID(),
		LinkTablePhysicalName:         "t" + strings.ReplaceAll(model.NewID(), "-", ""),
		SecondLinkTablePhysicalName:   "t" + strings.ReplaceAll(model.NewID(), "-", ""),
		SingleSelectTableID:           model.NewID(),
		SingleSelectPhysicalName:      "t" + strings.ReplaceAll(model.NewID(), "-", ""),
		LinkViewID:                    model.NewID(),
		SecondLinkViewID:              model.NewID(),
	})
	if err != nil {
		tlog.Errorw("Failed to create workspace table field", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_field_create_failed", http.StatusInternalServerError)
	}

	if err := a.Store.Workspace.UpdateTaskOrderGridField(workspaceID, tableID, *workspaceTableField); err != nil {
		tlog.Errorw("Failed to update grid field order", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.table_field_create_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{kind: "NEW_FIELD", workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{
			"fieldData":              workspaceTableField,
			"fieldName":              fieldName,
			"fieldType":              fieldType,
			"linkedTableID":          linkedTableID,
			"fieldNameInSecondTable": fieldNameInSecondTable,
			"linkBothDirections":     linkBothDirections,
			"formula":                formula,
		}, revealsField: fieldName})

	a.forgetRowFormulas(tableID, linkedTableID)
	if fieldType == "calculations" {
		if err := a.ensureTypedColumns(ctx, tableID); err != nil {
			tlog.Warnw("Failed to add a table's typed number columns; a later read tries again", "table_id", tableID, "error", err)
		}
	}

	if fieldType == "calculations" && slices.Contains(a.rowFormulasOf(ctx, tableID), fieldName) {
		a.refreshStoredValues(ctx, workspaceID, tableID, []string{fieldName})
	} else if fieldType == "calculations" {
		a.publishProjectChange(ctx, projectChange{kind: "stored_values_refreshed", workspaceID: workspaceID, tableID: tableID,
			data: map[string]any{"fields": []string{}}})
	}

	return workspaceTableField, nil
}

// assignedOnlyTables maps tableID → true for tables that should show only rows assigned to the user.
// va holds view-access state: inPerTableMode, per-table view flags, and the union of all
// explicitly-allowed view IDs (role view:{id} perms + direct user shares).
// navOnly skips the rows of task tables; use for navigation/sidebar where only
// table structure (headers, views, options, filters) is needed. Otherwise each
// task table sends one page of its tasks. Option tables are small and
// always sent whole; link tables never send their rows.
// viewVisibleTo reports whether a user is shown a view: a public one, or a
// private one they made or that was shared with them. A private view is
// theirs alone, so roles that manage views or open its type do not show it
// to anyone else.
func viewVisibleTo(v model.WorkspaceView, userID string, sharedViews map[string]bool) bool {
	return v.IsPublic || v.CreatedBy == userID || sharedViews[v.ID]
}

// requireViewAccess answers for a private view the user is not shown as
// though it did not exist, so its id cannot open what the listing hides.
func (a *App) requireViewAccess(ctx context.Context, userID, viewID string) *model.AppError {
	if viewID == "" {
		return nil
	}

	isPublic, createdBy, err := a.Store.Workspace.GetViewVisibility(ctx, viewID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		tlog.Errorw("Failed to check the view's visibility", "view_id", viewID, "error", err)
		return model.NewAppError("workspace.view_access_failed", http.StatusInternalServerError)
	}

	if isPublic || createdBy == userID {
		return nil
	}

	shared, err := a.Store.Workspace.GetViewSharedUserIDs(viewID)
	if err != nil {
		tlog.Errorw("Failed to check who the view is shared with", "view_id", viewID, "error", err)
		return model.NewAppError("workspace.view_access_failed", http.StatusInternalServerError)
	}

	if slices.Contains(shared, userID) {
		return nil
	}

	return model.NewAppError("workspace.view_or_field_not_found", http.StatusNotFound)
}

func (a *App) hydrateWorkspaceTables(ctx context.Context, workspaceID, userID string, assignedOnlyTables map[string]bool, va interfaces.WorkspaceAccess, navOnly bool, pageNum, pageLimit int) ([]model.WorkspaceTable, error) {
	rawTables, err := a.Store.Workspace.GetTableList(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}

	tableIDs := make([]string, len(rawTables))
	for i, rt := range rawTables {
		tableIDs[i] = rt.ID
	}

	metadata, err := a.Store.Workspace.GetTableViewMetadata(workspaceID, userID, tableIDs)
	if err != nil {
		return nil, err
	}

	sharedIDs, err := a.Store.Workspace.GetSharedViewIDsForUser(userID, workspaceID)
	if err != nil {
		return nil, err
	}

	sharedViews := make(map[string]bool, len(sharedIDs))
	for _, id := range sharedIDs {
		sharedViews[id] = true
	}

	hiddenIn := func(tableID string) map[string]bool { return hiddenOnly(va.RestrictedFields(tableID)) }

	tables := make([]model.WorkspaceTable, len(rawTables))
	var wg sync.WaitGroup
	errChan := make(chan error, len(rawTables))
	sem := make(chan struct{}, 5)

	for i, rt := range rawTables {
		wg.Add(1)
		go func(i int, rt model.WorkspaceTable) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			table := rt
			rawName := rt.Name
			if idx := strings.Index(rawName, "_"); idx >= 0 {
				table.Name = rawName[idx+1:]
			}

			if (navOnly || rt.ParentTableID != "") && !rt.SingleSelect {
				table.DataBase = []map[string]any{}
				if colTypes, err := a.Store.Workspace.GetTableColumnTypes(rawName); err == nil {
					restricted := va.RestrictedFields(table.ID)
					headers := withoutHiddenLinkedNames(a.buildTableHeaders(rt.ID, colTypes, true, true), hiddenIn)
					table.Headers = a.markLinesParent(ctx, table.ID, a.markKeptHeaders(ctx, table.ID, withoutHiddenHeaders(headers, hiddenOnly(restricted)), restricted))
				} else {
					table.Headers = []model.WorkspaceHeaders{}
				}
			} else if !rt.SingleSelect {
				// Paginated path: fetch only needed rows from DB using SQL-level filter.
				colTypes, err := a.Store.Workspace.GetTableColumnTypes(rawName)
				if err != nil {
					errChan <- err
					return
				}

				headers := withoutHiddenLinkedNames(a.buildTableHeaders(rt.ID, colTypes, true, true), hiddenIn)

				sortSQL := "ORDER BY main.id ASC"
				offset := (pageNum - 1) * pageLimit
				items, totalCount, rootCount, err := a.Store.Workspace.GetRootTasksPagedWithSubtasks(context.Background(), rawName, a.rowScopeFilter(va, userID, table.ID), model.SQLFilter{}, sortSQL, pageLimit, offset, true)
				if err != nil {
					errChan <- err
					return
				}

				a.withCalculatedValues(withRollupAccess(context.Background(), va, userID), rt.ID, headers, items)
				a.hydrateLinkedAndSingleSelect(context.Background(), items, headers)
				a.hideUnseenLinks(context.Background(), items, headers, func(tableID string) model.SQLFilter {
					return a.rowScopeFilter(va, userID, tableID)
				})
				if items == nil {
					items = []map[string]any{}
				}

				restricted := va.RestrictedFields(table.ID)
				hidden := hiddenOnly(restricted)
				stripHiddenValues(items, hidden)

				table.Total = totalCount
				table.RootTotal = rootCount
				table.DataBase = items
				table.Headers = a.markLinesParent(ctx, table.ID, a.markKeptHeaders(ctx, table.ID, withoutHiddenHeaders(headers, hidden), restricted))
			} else {
				// An option table's rows, such as the statuses a task picks
				// from, are assigned to no one, so assigned-only leaves them all.
				items, headers, err := a.getTableItems(rawName, rt.ID)
				if err != nil {
					errChan <- err
					return
				}

				sortItemsByDueDate(items)
				if items == nil {
					items = []map[string]any{}
				}

				if headers == nil {
					headers = []model.WorkspaceHeaders{}
				}

				table.Total = len(items)
				table.DataBase = items
				table.Headers = headers
			}

			meta := metadata[rt.ID]
			table.Views = meta.Views
			table.Options = meta.GridSettings
			if hidden := hiddenOnly(va.RestrictedFields(table.ID)); len(hidden) > 0 {
				table.Options = withoutHiddenColumns(table.Options, hidden)
				table.Views = withoutHiddenColumns(table.Views, hidden)
			}

			// Table visibility is enforced by filterTablesByPerTableMode after hydration.
			{
				filtered := table.Views[:0]
				for _, v := range table.Views {
					if viewVisibleTo(v, userID, sharedViews) {
						if v.ViewType == "kanban" {
							v.TaskOrder = withoutPlacedCards(v.TaskOrder)
						}

						filtered = append(filtered, v)
					}
				}

				table.Views = filtered
			}

			filters := meta.SavedFilters
			for i := range filters {
				var payload model.FilterPayload
				if jsonErr := json.Unmarshal([]byte(filters[i].FilterSettings), &payload); jsonErr == nil {
					filters[i].Filters = &payload
				} else {
					filters[i].Filters = &model.FilterPayload{}
				}
			}

			table.Filters = filters

			tables[i] = table
		}(i, rt)
	}

	wg.Wait()
	close(errChan)
	for err := range errChan {
		return nil, err
	}

	return tables, nil
}

// A "*" key means workspace-level assigned-only (applies to all tables).

func (a *App) buildAccessInput(user model.User, workspaceID string) interfaces.AccessInput {
	unread := func(err error) interfaces.AccessInput {
		tlog.Errorw("Failed to load the user's workspace roles", "workspace_id", workspaceID, "user_id", user.ID, "error", err)
		return interfaces.AccessInput{Unread: true}
	}

	roleNames, err := a.workspaceRoleNames(user.ID, workspaceID)
	if err != nil {
		return unread(err)
	}

	if len(roleNames) == 0 {
		return interfaces.AccessInput{}
	}

	roles, err := a.Store.Workspace.GetRolesByName(roleNames, workspaceID)
	if err != nil {
		return unread(err)
	}

	var roleIDs []string
	anyPerTableMode := false
	for _, r := range roles {
		roleIDs = append(roleIDs, r.ID)
		if r.PerTableMode {
			anyPerTableMode = true
		}
	}

	in := interfaces.AccessInput{Roles: roles}
	if !anyPerTableMode {
		return in
	}

	ctx := context.Background()
	if in.TablePerms, err = a.Store.Workspace.GetTablePermissionsForRoles(roleIDs, workspaceID); err != nil {
		return unread(err)
	}

	if in.RowRules, err = a.Store.Workspace.GetRowRulesForRoleIDs(ctx, roleIDs); err != nil {
		return unread(err)
	}

	if in.FieldPerms, err = a.Store.Workspace.GetFieldPermissionsForRoleIDs(ctx, roleIDs); err != nil {
		return unread(err)
	}

	if in.StatusMoves, err = a.Store.Workspace.GetStatusMovesForRoleIDs(ctx, roleIDs); err != nil {
		return unread(err)
	}

	return in
}

// buildAccessInputs builds what buildAccessInput builds for each of the
// users, reading every user's roles, table permissions and shared views
// together, so the number of queries does not grow with the users.
func (a *App) buildAccessInputs(ctx context.Context, users []model.User, workspaceID string) map[string]interfaces.AccessInput {
	inputs := make(map[string]interfaces.AccessInput, len(users))
	var ids []string
	for _, u := range users {
		inputs[u.ID] = interfaces.AccessInput{}
		ids = append(ids, u.ID)
	}

	if len(ids) == 0 {
		return inputs
	}

	unread := func(err error) map[string]interfaces.AccessInput {
		tlog.Errorw("Failed to load workspace roles", "workspace_id", workspaceID, "error", err)
		for id := range inputs {
			inputs[id] = interfaces.AccessInput{Unread: true}
		}

		return inputs
	}

	roleNames, err := a.Store.Workspace.GetRoleNamesForUsers(ctx, workspaceID, ids)
	if err != nil {
		return unread(err)
	}

	seen := map[string]bool{}
	var allNames []string
	for _, names := range roleNames {
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				allNames = append(allNames, n)
			}
		}
	}

	roles, err := a.roleRules.roles(workspaceID, allNames, func() ([]model.ProjectWorkspaceRole, error) {
		return a.Store.Workspace.GetRolesByName(allNames, workspaceID)
	})
	if err != nil {
		return unread(err)
	}

	userRoles := make(map[string][]model.ProjectWorkspaceRole, len(roleNames))
	perTableRoleIDs := map[string]bool{}
	for userID, names := range roleNames {
		has := make(map[string]bool, len(names))
		for _, n := range names {
			has[n] = true
		}

		anyPerTableMode := false
		for _, r := range roles {
			if has[r.Name] {
				userRoles[userID] = append(userRoles[userID], r)
				anyPerTableMode = anyPerTableMode || r.PerTableMode
			}
		}

		if anyPerTableMode {
			for _, r := range userRoles[userID] {
				perTableRoleIDs[r.ID] = true
			}
		}
	}

	var held roleRules
	if len(perTableRoleIDs) > 0 {
		roleIDs := slices.Collect(maps.Keys(perTableRoleIDs))
		if held, err = a.roleRules.rules(workspaceID, roleIDs, func() (roleRules, error) {
			return a.readRoleRules(ctx, workspaceID, roleIDs)
		}); err != nil {
			return unread(err)
		}
	}

	tablePerms, rowRules, fieldPerms, statusMoves := held.tablePerms, held.rowRules, held.fieldPerms, held.statusMoves

	for userID := range roleNames {
		rs := userRoles[userID]
		in := interfaces.AccessInput{Roles: rs}

		perTable := false
		roleIDs := make(map[string]bool, len(rs))
		for _, r := range rs {
			roleIDs[r.ID] = true
			perTable = perTable || r.PerTableMode
		}

		if perTable {
			for _, p := range tablePerms {
				if roleIDs[p.RoleID] {
					in.TablePerms = append(in.TablePerms, p)
				}
			}

			for _, rule := range rowRules {
				if roleIDs[rule.RoleID] {
					in.RowRules = append(in.RowRules, rule)
				}
			}

			for _, fp := range fieldPerms {
				if roleIDs[fp.RoleID] {
					in.FieldPerms = append(in.FieldPerms, fp)
				}
			}

			for _, move := range statusMoves {
				if roleIDs[move.RoleID] {
					in.StatusMoves = append(in.StatusMoves, move)
				}
			}
		}

		inputs[userID] = in
	}

	return inputs
}

func (a *App) readRoleRules(ctx context.Context, workspaceID string, roleIDs []string) (roleRules, error) {
	var rules roleRules
	var err error
	if rules.tablePerms, err = a.Store.Workspace.GetTablePermissionsForRoles(roleIDs, workspaceID); err != nil {
		return rules, err
	}

	if rules.rowRules, err = a.Store.Workspace.GetRowRulesForRoleIDs(ctx, roleIDs); err != nil {
		return rules, err
	}

	if rules.fieldPerms, err = a.Store.Workspace.GetFieldPermissionsForRoleIDs(ctx, roleIDs); err != nil {
		return rules, err
	}

	rules.statusMoves, err = a.Store.Workspace.GetStatusMovesForRoleIDs(ctx, roleIDs)

	return rules, err
}

type basicAccess struct {
	perTableMode       bool
	assignedOnlyAll    bool
	assignedOnlyTables map[string]bool
	workspacePerms     map[string]bool
}

func newBasicAccess(in interfaces.AccessInput) basicAccess {
	access := basicAccess{
		assignedOnlyTables: map[string]bool{},
		workspacePerms:     map[string]bool{},
	}

	hasPerTableRole := false
	hasWorkspaceLevelRole := false

	for _, role := range in.Roles {
		if role.PerTableMode {
			hasPerTableRole = true
		} else {
			hasWorkspaceLevelRole = true
		}

		for _, permission := range role.Permissions {
			if permission == model.PermissionShowAssignedTasksOnly {
				access.assignedOnlyAll = true
			}

			if !role.PerTableMode {
				access.workspacePerms[permission] = true
			}
		}
	}

	access.perTableMode = hasPerTableRole && !hasWorkspaceLevelRole

	for _, permission := range in.TablePerms {
		if permission.Action == model.PermissionShowAssignedTasksOnly {
			access.assignedOnlyTables[permission.TableID] = true
		}
	}

	return access
}

func (b basicAccess) VisibleTables(tables []model.WorkspaceTable) []model.WorkspaceTable {
	if b.perTableMode {
		return []model.WorkspaceTable{}
	}

	return tables
}

func (b basicAccess) AssignedOnlyAll() bool { return b.assignedOnlyAll }

func (b basicAccess) RowScopes(tableID string) []model.RowScope {
	if b.assignedOnlyAll || b.assignedOnlyTables[tableID] {
		return []model.RowScope{{OwnerColumn: "assignee"}}
	}

	return nil
}

func (basicAccess) RecordLimits() map[string][]string               { return nil }
func (basicAccess) RestrictedFields(_ string) map[string]string     { return nil }
func (basicAccess) StatusMoves(_ string) ([]model.StatusMove, bool) { return nil, false }
func (b basicAccess) AppVisible(_ string) bool                      { return !b.perTableMode }

func (b basicAccess) CanPerformRowAction(_, workspacePerm, _ string) bool {
	if b.perTableMode {
		return false
	}

	return b.workspacePerms[workspacePerm]
}

func (b basicAccess) TableHasPermission(_, _ string) bool { return !b.perTableMode }

// closedAccess stands for roles that could not be read: it grants nothing,
// and rowScopeFilter matches no row under it.
type closedAccess struct{}

func (closedAccess) VisibleTables(_ []model.WorkspaceTable) []model.WorkspaceTable { return nil }
func (closedAccess) AssignedOnlyAll() bool                                         { return true }
func (closedAccess) RowScopes(_ string) []model.RowScope                           { return nil }
func (closedAccess) RecordLimits() map[string][]string                             { return nil }
func (closedAccess) RestrictedFields(_ string) map[string]string                   { return nil }
func (closedAccess) StatusMoves(_ string) ([]model.StatusMove, bool)               { return nil, true }
func (closedAccess) CanPerformRowAction(_, _, _ string) bool                       { return false }
func (closedAccess) TableHasPermission(_, _ string) bool                           { return false }
func (closedAccess) AppVisible(_ string) bool                                      { return false }

func (a *App) resolveAccess(in interfaces.AccessInput) interfaces.WorkspaceAccess {
	if in.Unread {
		return closedAccess{}
	}

	if a.WorkspaceRoles != nil {
		return a.withLineParents(a.WorkspaceRoles.Resolve(in))
	}

	return newBasicAccess(in)
}

func (a *App) buildAssignedOnlyMapFromInput(_ model.User, _ string, in interfaces.AccessInput) map[string]bool {
	access := a.resolveAccess(in)
	result := map[string]bool{}
	if access.AssignedOnlyAll() {
		result["*"] = true
	}
	// Per-table assigned-only is queried via access.AssignedOnly() at each table.
	return result
}

func (a *App) buildViewAccessStateFromInput(_ model.User, in interfaces.AccessInput) interfaces.WorkspaceAccess {
	return a.resolveAccess(in)
}

// filterTablesByPerTableModeFromInput removes tables the user cannot see when
// any of their roles has per_table_mode=true. No-op for system admins or when
// all roles are workspace-level (backward compat: all tables remain visible).
// A table's option tables, such as its statuses and the options of its
// select fields, come with it: its select cells pick from them. A select
// field's option table is named only by the field, not by a parent table.
func (a *App) filterTablesByPerTableModeFromInput(in interfaces.AccessInput, tables []model.WorkspaceTable) []model.WorkspaceTable {
	visible := a.resolveAccess(in).VisibleTables(tables)
	shown := make(map[string]bool, len(visible))
	options := map[string]bool{}
	for _, t := range visible {
		shown[t.ID] = true
		for _, h := range t.Headers {
			if h.SingleSelect && h.LinkedID != "" {
				options[h.LinkedID] = true
			}
		}
	}

	out := make([]model.WorkspaceTable, 0, len(visible))
	for _, t := range tables {
		if shown[t.ID] || (t.SingleSelect && ((t.ParentTableID != "" && shown[t.ParentTableID]) || options[t.ID])) {
			out = append(out, t)
		}
	}

	return out
}

func (a *App) GetWorkspaceTables(ctx context.Context, workspaceID string, user model.User, data string, pageNum, pageLimit int) ([]model.WorkspaceTable, *model.AppError) {
	// Only the navigation form or one page of each table: the rows of a whole
	// workspace are too large to send.
	const maxWorkspaceTablesPage = 500
	navOnly := data == "nav"
	if !navOnly && pageLimit <= 0 {
		return nil, model.NewAppError("request.invalid", http.StatusBadRequest)
	}

	pageLimit = min(pageLimit, maxWorkspaceTablesPage)
	pageNum = max(pageNum, 1)

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	in := a.buildAccessInput(user, workspaceID)
	assignedOnlyTables := a.buildAssignedOnlyMapFromInput(user, workspaceID, in)
	va := a.buildViewAccessStateFromInput(user, in)

	tables, err := a.hydrateWorkspaceTables(ctx, workspaceID, user.ID, assignedOnlyTables, va, navOnly, pageNum, pageLimit)
	if err != nil {
		tlog.Errorw("Failed to get workspace tables", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.tables_retrieval_failed", http.StatusInternalServerError)
	}

	tables = a.filterTablesByPerTableModeFromInput(in, tables)
	return tables, nil
}

func (a *App) CreateProjectWorkspace(userID, name, description string) (*model.Workspace, *model.AppError) {
	if strings.TrimSpace(name) == "" {
		return nil, model.NewAppError("workspace.workspace_name_empty", http.StatusBadRequest)
	}

	prefix, err := a.Store.Workspace.GenerateUniquePrefix()
	if err != nil {
		tlog.Errorw("Failed to generate workspace prefix", "user_id", userID, "error", err)
		return nil, model.NewAppError("workspace.create_failed", http.StatusInternalServerError)
	}

	workspaceID := model.NewID()

	defaultRoles := model.MakeDefaultProjectWorkspaceRoles()

	adminRole := *defaultRoles[model.ProjectWorkspaceAdminRoleID]
	adminRole.ID = model.NewID()
	adminRole.WorkspaceID = workspaceID
	adminRole.DisplayName = "Admin"
	adminRole.Description = "Administrator with full access to manage workspace, members, and all features"

	userRole := *defaultRoles[model.ProjectWorkspaceUserRoleID]
	userRole.ID = model.NewID()
	userRole.WorkspaceID = workspaceID
	userRole.DisplayName = "User"
	userRole.Description = "Regular user with basic permissions to create and update tasks"

	member := model.WorkspaceMember{
		ID:          model.NewID(),
		UserID:      userID,
		WorkspaceID: workspaceID,
		Role:        model.ProjectWorkspaceAdminRoleID,
		DateJoined:  time.Now().Unix(),
	}

	if err := a.Store.Workspace.CreateTx(workspaceID, userID, name, description, prefix, adminRole, userRole, member); err != nil {
		tlog.Errorw("Failed to create project workspace", "user_id", userID, "error", err)
		return nil, model.NewAppError("workspace.create_failed", http.StatusInternalServerError)
	}

	workspace, err := a.Store.Workspace.GetRow(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to fetch created workspace", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.create_failed", http.StatusInternalServerError)
	}

	workspace.UserPermissions = adminRole.Permissions
	workspace.UserRoles = []string{adminRole.DisplayName}
	workspace.CanDelete = true
	if members, err := a.Store.Workspace.GetMembers(workspaceID); err == nil {
		workspace.Members = members
	}

	return workspace, nil
}

func (a *App) GetTaskComments(ctx context.Context, workspaceID string, tableID string, taskID string, user model.User) ([]model.TaskComment, *model.AppError) {
	if !a.canReadTable(ctx, user, workspaceID, tableID) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}
	// Comments are stored by task id alone, so the task must be shown to be in
	// the table the caller may read.
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		tlog.Errorw("Failed to get table name for task comments", "table_id", tableID, "error", err)
		return nil, model.NewAppError("workspace.comments_retrieval_failed", http.StatusInternalServerError)
	}

	task, err := a.Store.Workspace.GetTableRowByID(tableName, taskID)
	if err != nil {
		tlog.Errorw("Failed to get task for comments", "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.comments_retrieval_failed", http.StatusInternalServerError)
	}

	if task == nil {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	comments, err := a.Store.Workspace.GetComments(taskID)
	if err != nil {
		tlog.Errorw("Failed to get task comments", "workspace_id", workspaceID, "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.comments_retrieval_failed", http.StatusInternalServerError)
	}

	activities, err := a.Store.Workspace.GetTaskActivities(taskID)
	if err != nil {
		tlog.Errorw("Failed to get task activities", "workspace_id", workspaceID, "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.comments_retrieval_failed", http.StatusInternalServerError)
	}

	for i := range activities {
		if err := json.Unmarshal([]byte(activities[i].ParametersJSON), &activities[i].Parameters); err != nil {
			activities[i].Parameters = make(map[string]interface{})
		}
	}

	for _, activity := range activities {
		var addedUserID string
		if addedUser, ok := activity.Parameters["AddedUser"].(string); ok {
			addedUserID = addedUser
		}

		relevantUserID := activity.UserID
		displayName := activity.UserName

		if activity.Type == model.ActivityTaskAssigned || activity.Type == model.ActivityTaskStatusChanged || activity.Type == model.ActivityProjectInvite {
			if addedUserID != "" {
				relevantUserID = addedUserID
				displayName = "Unknown User"
			}
		}

		comment := model.TaskComment{
			ID:           activity.ID,
			ItemID:       activity.ItemID,
			UserID:       activity.UserID,
			AffectedUser: relevantUserID,
			CreatedAt:    activity.CreatedAt,
			ActivityType: activity.Type,
			Content:      fmt.Sprintf("Activity: %s by %s (App: %s)", activity.Type, displayName, activity.App),
		}

		if activity.Type == model.ActivityTaskChanged {
			comment.Changes = &model.RowChanges{}
			_ = json.Unmarshal([]byte(activity.ParametersJSON), comment.Changes)
		}

		if activity.Type == model.ActivityDocumentAmended || activity.Type == model.ActivityDocumentAmendedInto {
			comment.Document, _ = activity.Parameters["from"].(string)
			if comment.Document == "" {
				comment.Document, _ = activity.Parameters["to"].(string)
			}
		}

		comments = append(comments, comment)
	}

	comments = a.hideUnseenChanges(ctx, user, workspaceID, tableID, comments)
	a.nameChangedFields(ctx, tableID, comments)

	return comments, nil
}

// hideUnseenChanges leaves out of a row's history the fields the user may
// not see, and the names of its lines unless they see every line of it. A
// change left with nothing the user may see is left out whole.
func (a *App) hideUnseenChanges(ctx context.Context, user model.User, workspaceID, tableID string, comments []model.TaskComment) []model.TaskComment {
	hidden := a.hiddenFieldsFor(user, workspaceID, tableID)
	seesLines := a.seesEveryLineOf(ctx, user, workspaceID, tableID)

	for _, c := range comments {
		if c.Changes == nil {
			continue
		}

		c.Changes.Fields = slices.DeleteFunc(c.Changes.Fields, func(f model.FieldChange) bool { return hidden[f.Field] })

		if !seesLines {
			c.Changes.LinesAdded, c.Changes.LinesRemoved = nil, nil
		}
	}

	return slices.DeleteFunc(comments, func(c model.TaskComment) bool {
		return c.Changes != nil && len(c.Changes.Fields) == 0 && len(c.Changes.LinesAdded) == 0 && len(c.Changes.LinesRemoved) == 0
	})
}

// seesEveryLineOf tells whether the user, who sees a row of tableID, sees
// every line of it and their names. A row's history keeps only the names of
// its lines, so they cannot be told apart one by one.
func (a *App) seesEveryLineOf(ctx context.Context, user model.User, workspaceID, tableID string) bool {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Errorw("Failed to find the lines tables of a row's history", "table_id", tableID, "error", err)
		return false
	}

	access := a.resolveAccess(a.buildAccessInput(user, workspaceID))
	ownScope := func(s model.RowScope) bool {
		return s.OwnerColumn != "" || len(s.Conditions) > 0 || len(s.RecordLimits) > 0
	}

	for _, r := range rules {
		if r.LinesOfTableID != tableID {
			continue
		}

		if !a.canReadTable(ctx, user, workspaceID, r.TableID) || slices.ContainsFunc(access.RowScopes(r.TableID), ownScope) {
			return false
		}

		if hiddenOnly(access.RestrictedFields(r.TableID))["name"] {
			return false
		}
	}

	return true
}

// nameChangedFields gives each changed field of a row's history its name,
// and a select field's options theirs, as the table has them now.
func (a *App) nameChangedFields(ctx context.Context, tableID string, comments []model.TaskComment) {
	var changes []*model.FieldChange
	for _, c := range comments {
		if c.Changes == nil {
			continue
		}

		for i := range c.Changes.Fields {
			changes = append(changes, &c.Changes.Fields[i])
		}
	}

	if len(changes) == 0 {
		return
	}

	meta, err := a.Store.Workspace.GetTableHeaderMeta(ctx, tableID)
	if err != nil {
		tlog.Errorw("Failed to load the fields of a row's history", "table_id", tableID, "error", err)
		return
	}

	options := map[string][]string{}
	for _, change := range changes {
		field := meta.Fields[change.Field]
		change.Name = cmp.Or(field.DisplayName, change.Field)
		if field.FieldType != "status" && field.FieldType != "single select" {
			continue
		}

		for _, v := range []any{change.Old, change.New} {
			if id, ok := v.(string); ok && id != "" {
				options[meta.Links[change.Field]] = append(options[meta.Links[change.Field]], id)
			}
		}
	}

	names := map[string]string{}
	for linkedID, ids := range options {
		found, err := a.Store.Workspace.GetSingleSelectOptions(ctx, linkedID, ids)
		if err != nil {
			tlog.Errorw("Failed to name the options of a row's history", "table_id", tableID, "error", err)
			continue
		}

		for id, option := range found {
			names[id] = option.Name
		}
	}

	for _, change := range changes {
		if old, ok := change.Old.(string); ok && names[old] != "" {
			change.Old = names[old]
		}

		if v, ok := change.New.(string); ok && names[v] != "" {
			change.New = names[v]
		}
	}
}

func (a *App) AddTaskComment(ctx context.Context, workspaceID string, tableID string, taskID string, comment string, user model.User, mentionedUsers []string) (*model.TaskComment, *model.AppError) {
	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	if runes := utf8.RuneCountInString(comment); runes > model.MaxTaskCommentRunes {
		tlog.Warnw("Rejected oversized task comment",
			"user_id", user.ID,
			"workspace_id", workspaceID,
			"task_id", taskID,
			"rune_count", runes,
		)
		return nil, model.NewAppError("workspace.comment_too_long", http.StatusBadRequest)
	}

	taskComment, err := a.Store.Workspace.CreateTaskComment(workspaceID, tableID, taskID, comment, user.ID, model.NewID())
	if err != nil {
		tlog.Errorw("Failed to add task comment", "workspace_id", workspaceID, "table_id", tableID, "task_id", taskID, "error", err)
		return nil, model.NewAppError("workspace.comment_add_failed", http.StatusInternalServerError)
	}

	a.publishProjectChange(ctx, projectChange{
		kind:        "comment_added",
		workspaceID: workspaceID,
		tableID:     tableID,
		task:        a.taskRef(tableID, taskID),
		data:        map[string]any{"task_id": taskID, "comment": taskComment},
	})

	mainViewID, err := a.Store.Workspace.GetMainViewByTableID(workspaceID, tableID)
	if err != nil {
		tlog.Errorw("Failed to get main view for notification", "workspace_id", workspaceID, "table_id", tableID, "error", err)
		return taskComment, nil
	}

	workspaceTaskName, err := a.Store.Workspace.GetTaskNameByID(workspaceID, tableID, taskID)
	if err != nil {
		tlog.Errorw("Failed to get task name for notification", "workspace_id", workspaceID, "table_id", tableID, "task_id", taskID, "error", err)
		return taskComment, nil
	}

	if len(mentionedUsers) > 0 {
		for _, mentionedUserID := range mentionedUsers {
			if mentionedUserID == user.ID {
				continue
			}

			isMember, _ := a.Store.Workspace.IsMember(workspaceID, mentionedUserID)
			if !isMember {
				continue
			}

			a.createProjectNotification(workspaceID, user, model.NOTIFICATION_TASK_COMMENT, map[string]interface{}{
				"userID":      mentionedUserID,
				"tableID":     tableID,
				"taskID":      taskID,
				"viewID":      mainViewID,
				"workspaceID": workspaceID,
				"taskName":    *workspaceTaskName,
				"isMention":   true,
				"comment":     comment,
			})
		}
	}

	return taskComment, nil
}

// buildFolderStructure nests the folders and puts each table in its folder.
// A folder whose parent is gone goes to the top, so it stays reachable.
func buildFolderStructure(rawFolders []model.WorkspaceFolder, tables []model.WorkspaceTable) []model.WorkspaceFolder {
	live := make(map[string]bool, len(rawFolders))
	for _, f := range rawFolders {
		live[f.ID] = true
	}

	tablesByFolder := make(map[string][]model.WorkspaceTable)
	for _, table := range tables {
		if live[table.FolderID] {
			tablesByFolder[table.FolderID] = append(tablesByFolder[table.FolderID], table)
		}
	}

	byParent := make(map[string][]model.WorkspaceFolder)
	for _, f := range rawFolders {
		parent := f.ParentFolderID
		if !live[parent] {
			parent = ""
		}

		byParent[parent] = append(byParent[parent], f)
	}

	var build func(parent string) []model.WorkspaceFolder
	build = func(parent string) []model.WorkspaceFolder {
		folders := make([]model.WorkspaceFolder, 0, len(byParent[parent]))
		for _, f := range byParent[parent] {
			f.Tables = append(f.Tables, tablesByFolder[f.ID]...)
			f.Children = build(f.ID)
			folders = append(folders, f)
		}

		return folders
	}

	return build("")
}

func (a *App) GetProjectWorkspaceDetails(ctx context.Context, user model.User, workspaceID string) (*model.Workspace, *model.AppError) {
	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	workspace, err := a.Store.Workspace.GetRow(workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.NewAppError("workspace.workspace_not_found", http.StatusNotFound)
	}

	if err != nil {
		tlog.Errorw("Failed to get workspace row", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.details_retrieval_failed", http.StatusInternalServerError)
	}

	in := a.buildAccessInput(user, workspaceID)
	assignedOnlyTables := a.buildAssignedOnlyMapFromInput(user, workspaceID, in)
	va := a.buildViewAccessStateFromInput(user, in)

	var (
		members               []model.WorkspaceMember
		tables                []model.WorkspaceTable
		membersErr, tablesErr error
		wg                    sync.WaitGroup
	)

	// Group members are NOT included here. Merging thousands of group members
	// into workspace.Members caused performance issues (6000+ reactive objects,
	// connection pool saturation). The assignee picker uses /members/search instead.
	wg.Add(2)
	go func() {
		defer wg.Done()
		m, e := a.Store.Workspace.GetMembers(workspaceID)
		if e != nil {
			membersErr = e
			return
		}

		members = m
	}()
	go func() {
		defer wg.Done()
		tables, tablesErr = a.hydrateWorkspaceTables(ctx, workspaceID, user.ID, assignedOnlyTables, va, true, 0, 0)
	}()
	wg.Wait()

	if membersErr != nil {
		tlog.Errorw("Failed to get workspace members", "workspace_id", workspaceID, "error", membersErr)
		return nil, model.NewAppError("workspace.details_retrieval_failed", http.StatusInternalServerError)
	}

	if tablesErr != nil {
		tlog.Errorw("Failed to get workspace tables", "workspace_id", workspaceID, "error", tablesErr)
		return nil, model.NewAppError("workspace.details_retrieval_failed", http.StatusInternalServerError)
	}

	// Filter tables by per-table view permission (uses merged direct+group roles).
	tables = a.filterTablesByPerTableModeFromInput(in, tables)
	{
	}

	workspace.Members = members
	workspace.Tables = tables

	rawFolders, err := a.Store.Workspace.GetFolders(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace folders", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.details_retrieval_failed", http.StatusInternalServerError)
	}

	folders := buildFolderStructure(rawFolders, tables)

	liveFolders := make(map[string]bool, len(rawFolders))
	for _, f := range rawFolders {
		liveFolders[f.ID] = true
	}

	workspaceFolder := model.WorkspaceFolder{
		ID:       workspace.ID,
		Name:     workspace.Title,
		IsFolder: false,
		Children: folders,
		Tables:   []model.WorkspaceTable{},
	}
	for _, table := range tables {
		if liveFolders[table.FolderID] {
			continue
		}

		workspaceFolder.Tables = append(workspaceFolder.Tables, table)
	}

	workspace.Folders = []model.WorkspaceFolder{workspaceFolder}

	return workspace, nil
}

// GetProjectWorkspaces lists the user's workspaces with what their cards and
// the sidebar show, in the same few queries however many workspaces there are.
func (a *App) GetProjectWorkspaces(ctx context.Context, user model.User) ([]model.Workspace, *model.AppError) {
	failed := model.NewAppError("workspace.workspaces_retrieval_failed", http.StatusInternalServerError)

	workspaces, err := a.Store.Workspace.GetAllForUser(user.ID)
	if err != nil {
		tlog.Errorw("Failed to get project workspaces", "user_id", user.ID, "error", err)
		return nil, failed
	}

	if len(workspaces) == 0 {
		return workspaces, nil
	}

	ctx, cancel := a.dbCtx(ctx)
	defer cancel()

	ids := make([]string, len(workspaces))
	for i, ws := range workspaces {
		ids[i] = ws.ID
	}

	members, err := a.Store.Workspace.GetMembersForWorkspaces(ctx, ids)
	if err != nil {
		tlog.Errorw("Failed to get workspace members", "user_id", user.ID, "error", err)
		return nil, failed
	}

	groupCounts, err := a.Store.Workspace.GetGroupCounts(ctx, ids)
	if err != nil {
		tlog.Errorw("Failed to get workspace group counts", "user_id", user.ID, "error", err)
		return nil, failed
	}

	tables, err := a.Store.Workspace.GetTableMetas(ids)
	if err != nil {
		tlog.Errorw("Failed to get workspace tables", "user_id", user.ID, "error", err)
		return nil, failed
	}

	inputs, err := a.workspaceAccessInputs(ctx, user, ids)
	if err != nil {
		tlog.Errorw("Failed to get workspace roles", "user_id", user.ID, "error", err)
		return nil, failed
	}

	tablesByWorkspace := make(map[string][]model.WorkspaceTable, len(ids))
	for _, t := range tables {
		tablesByWorkspace[t.WorkspaceID] = append(tablesByWorkspace[t.WorkspaceID], t)
	}

	for i := range workspaces {
		ws := &workspaces[i]
		in := inputs[ws.ID]

		ws.Members = members[ws.ID]
		if ws.Members == nil {
			ws.Members = []model.WorkspaceMember{}
		}

		ws.GroupCount = groupCounts[ws.ID]
		ws.TableCount = len(a.resolveAccess(in).VisibleTables(tablesByWorkspace[ws.ID]))

		for _, role := range in.Roles {
			ws.UserPermissions = append(ws.UserPermissions, role.Permissions...)
			ws.UserRoles = append(ws.UserRoles, role.DisplayName)

			if role.Name == model.ProjectWorkspaceAdminRoleID {
				ws.CanDelete = true
			}
		}
	}

	return workspaces, nil
}

// workspaceAccessInputs gives, for each workspace, the roles and table
// permissions that decide what the user sees there.
func (a *App) workspaceAccessInputs(ctx context.Context, user model.User, workspaceIDs []string) (map[string]interfaces.AccessInput, error) {
	inputs := make(map[string]interfaces.AccessInput, len(workspaceIDs))
	roleNames, err := a.Store.Workspace.GetUserRoleNamesByWorkspace(ctx, user.ID, workspaceIDs)
	if err != nil {
		return nil, err
	}

	roles, err := a.Store.Workspace.GetRolesForWorkspaces(ctx, workspaceIDs)
	if err != nil {
		return nil, err
	}

	var perTableRoleIDs []string
	for _, id := range workspaceIDs {
		var held []model.ProjectWorkspaceRole
		for _, role := range roles[id] {
			if slices.Contains(roleNames[id], role.Name) {
				held = append(held, role)
				if role.PerTableMode {
					perTableRoleIDs = append(perTableRoleIDs, role.ID)
				}
			}
		}

		inputs[id] = interfaces.AccessInput{Roles: held}
	}

	perms, err := a.Store.Workspace.GetTablePermissionsForRoleIDs(ctx, perTableRoleIDs)
	if err != nil {
		return nil, err
	}

	for _, p := range perms {
		in := inputs[p.WorkspaceID]
		in.TablePerms = append(in.TablePerms, p)
		inputs[p.WorkspaceID] = in
	}

	rules, err := a.Store.Workspace.GetRowRulesForRoleIDs(ctx, perTableRoleIDs)
	if err != nil {
		return nil, err
	}

	for _, rule := range rules {
		in := inputs[rule.WorkspaceID]
		in.RowRules = append(in.RowRules, rule)
		inputs[rule.WorkspaceID] = in
	}

	fieldPerms, err := a.Store.Workspace.GetFieldPermissionsForRoleIDs(ctx, perTableRoleIDs)
	if err != nil {
		return nil, err
	}

	for _, fp := range fieldPerms {
		in := inputs[fp.WorkspaceID]
		in.FieldPerms = append(in.FieldPerms, fp)
		inputs[fp.WorkspaceID] = in
	}

	moves, err := a.Store.Workspace.GetStatusMovesForRoleIDs(ctx, perTableRoleIDs)
	if err != nil {
		return nil, err
	}

	for _, move := range moves {
		in := inputs[move.WorkspaceID]
		in.StatusMoves = append(in.StatusMoves, move)
		inputs[move.WorkspaceID] = in
	}

	return inputs, nil
}

func (a *App) UploadWorkspaceFiles(workspaceID, tableID, taskID, field, fieldID string, user model.User, r *http.Request) ([]model.ProjectFileMetadata, *model.AppError) {
	isMember, appErr := a.IsWorkspaceMember(workspaceID, user.ID)
	if appErr != nil {
		return nil, appErr
	}

	if !isMember {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.CheckTableInWorkspace(r.Context(), workspaceID, tableID); appErr != nil {
		return nil, appErr
	}

	if !a.CanPerformRowAction(user, workspaceID, tableID, model.PermissionUpdateTask, model.PermissionUpdateTask) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if appErr := a.requireEditableField(user, workspaceID, tableID, field); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireTaskAccess(user, workspaceID, tableID, taskID); appErr != nil {
		return nil, appErr
	}

	if appErr := a.requireUnlockedField(r.Context(), user, workspaceID, tableID, taskID, field); appErr != nil {
		return nil, appErr
	}

	form := r.MultipartForm
	files := form.File["files"]

	if len(files) == 0 {
		return nil, model.NewAppError("workspace.file_no_files", http.StatusBadRequest)
	}

	primary, err := a.Store.Storage.GetPrimary()
	if err != nil {
		tlog.Errorw("Failed to get primary storage", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusInternalServerError)
	}

	uploadedFiles := make([]model.ProjectFileMetadata, 0)
	currentTime := time.Now().Unix()

	for _, fileHeader := range files {
		file, err := fileHeader.Open()
		if err != nil {
			tlog.Errorw("Failed to open uploaded file", "filename", fileHeader.Filename, "error", err)
			continue
		}

		defer file.Close()

		fileID := model.NewID()
		fileExt := filepath.Ext(fileHeader.Filename)
		storageID := ""

		var writeErr error
		if primary != nil {
			backend, exists := a.FileStorageObjects[primary.ID]
			if !exists {
				tlog.Errorw("Primary storage backend not available", "workspace_id", workspaceID, "storage_id", primary.ID)
				continue
			}

			subPath := workspaceID + "/" + tableID + "/" + taskID + "/" + fileID + fileExt
			filePath, pathErr := a.BuildFilePath(primary.ID, subPath, model.AppProjects)
			if pathErr != nil {
				tlog.Errorw("Failed to build project file path", "workspace_id", workspaceID, "error", pathErr)
				continue
			}

			writeErr = backend.WriteFile(context.Background(), filePath, file, fileHeader.Size)
			if writeErr == nil {
				storageID = primary.ID
			}
		} else {
			targetDir := path.Join("data", "projects", workspaceID, tableID, taskID)
			if mkErr := os.MkdirAll(targetDir, 0o700); mkErr != nil {
				tlog.Errorw("Failed to create directory for workspace files", "workspace_id", workspaceID, "error", mkErr)
				continue
			}

			filePath := path.Join(targetDir, fileID+fileExt)
			dst, createErr := os.Create(filePath)
			if createErr != nil {
				tlog.Errorw("Failed to create file on disk", "filepath", filePath, "error", createErr)
				continue
			}

			_, writeErr = io.Copy(dst, file)
			dst.Close()
			if writeErr != nil {
				os.Remove(filePath)
			}
		}

		if writeErr != nil {
			tlog.Errorw("Failed to write uploaded file", "file_id", fileID, "workspace_id", workspaceID, "error", writeErr)
			continue
		}

		width := 0
		height := 0
		mimeType := fileHeader.Header.Get("Content-Type")

		if strings.HasPrefix(mimeType, "image/") && storageID != "" {
			subPath := workspaceID + "/" + tableID + "/" + taskID + "/" + fileID + fileExt
			if imgPath, pathErr := a.BuildFilePath(storageID, subPath, model.AppProjects); pathErr == nil {
				if imgFile, openErr := os.Open(imgPath); openErr == nil {
					defer imgFile.Close()
					if config, _, decErr := image.DecodeConfig(imgFile); decErr == nil {
						width = config.Width
						height = config.Height
					}
				}
			}
		} else if strings.HasPrefix(mimeType, "image/") {
			legacyPath := path.Join("data", "projects", workspaceID, tableID, taskID, fileID+fileExt)
			if imgFile, openErr := os.Open(legacyPath); openErr == nil {
				defer imgFile.Close()
				if config, _, decErr := image.DecodeConfig(imgFile); decErr == nil {
					width = config.Width
					height = config.Height
				}
			}
		}

		attachment := &model.WorkspaceAttachment{
			ID:          fileID,
			WorkspaceID: workspaceID,
			TableID:     tableID,
			FieldID:     fieldID,
			TaskID:      taskID,
			UserID:      user.ID,
			Name:        fileHeader.Filename,
			Size:        fileHeader.Size,
			MimeType:    mimeType,
			Width:       width,
			Height:      height,
			StorageID:   storageID,
			CreatedAt:   currentTime,
			UpdatedAt:   currentTime,
			DeletedAt:   0,
		}

		if err := a.Store.Workspace.UpdateAttachment(attachment); err != nil {
			tlog.Errorw("Failed to save file attachment to database", "file_id", fileID, "workspace_id", workspaceID, "error", err)
			continue
		}

		fileMetadata := model.ProjectFileMetadata{
			ID:   fileID,
			Name: fileHeader.Filename,
			Size: fileHeader.Size,
			Type: mimeType,
		}

		uploadedFiles = append(uploadedFiles, fileMetadata)
	}

	if len(uploadedFiles) == 0 {
		return nil, model.NewAppError("workspace.file_upload_failed", http.StatusBadRequest)
	}

	a.publishTaskRow(r.Context(), "task_updated", workspaceID, tableID, taskID)

	return uploadedFiles, nil
}

func (a *App) CreateWorkspaceTable(ctx context.Context, workspaceID string, name string, linked bool, parent_table_id string, user model.User, single_select bool, linkBothDirections bool, secondTableID string, folderID string, create_subtasks bool) (*model.WorkspaceTable, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionCreateTable) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	if strings.TrimSpace(name) == "" {
		return nil, model.NewAppError("workspace.table_name_empty", http.StatusBadRequest)
	}

	defaultTaskOrder := []model.TaskOrderField{
		{Name: "id", DisplayName: "ID", Width: "150", Visible: false},
		{Name: "name", DisplayName: "Name", Width: "150", Visible: true},
		{Name: "start_date", DisplayName: "Start Date", Width: "150", Visible: false},
		{Name: "due_date", DisplayName: "Due Date", Width: "150", Visible: true},
		{Name: "assignee", DisplayName: "Assignee", Width: "150", Visible: true},
		{Name: "status", DisplayName: "Status", Width: "150", Visible: true},
		{Name: "description", DisplayName: "Description", Width: "150", Visible: true},
		{Name: "updated_at", DisplayName: "Updated At", Width: "150", Visible: true},
		{Name: "created_at", DisplayName: "Created At", Width: "150", Visible: false},
		{Name: "deleted_at", DisplayName: "Deleted At", Width: "150", Visible: true},
		{Name: "created_by", DisplayName: "Created By", Width: "150", Visible: false},
	}
	taskOrderJSON, jsonErr := json.Marshal(defaultTaskOrder)
	if jsonErr != nil {
		return nil, model.NewAppError("workspace.table_create_failed", http.StatusInternalServerError)
	}

	defaultStatuses := []model.KanbanStatusOption{
		{ID: model.NewID(), Name: "Cancelled", Color: "#4b5563", StatusType: "Closed"},
		{ID: model.NewID(), Name: "Completed", Color: "#16a34a", StatusType: "Done"},
	}

	tableID := model.NewID()
	safeName := physicalName("t", tableID)
	statusTableID := model.NewID()
	statusTablePhysicalName := "t" + strings.ReplaceAll(model.NewID(), "-", "")

	workspaceTable, err := a.Store.Workspace.CreateTable(tableID, workspaceID, name, safeName, linked, parent_table_id, user.ID, single_select, linkBothDirections, secondTableID, folderID, string(taskOrderJSON), defaultStatuses, statusTableID, statusTablePhysicalName, model.NewID())
	if err != nil {
		tlog.Errorw("Failed to create workspace table", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.table_create_failed", http.StatusInternalServerError)
	}

	if create_subtasks {
		subtaskName := name + "_subtasks"
		subtaskTableID := model.NewID()
		safeSubtaskName := physicalName("t", subtaskTableID)
		subtaskStatusTableID := model.NewID()
		subtaskStatusPhysicalName := "t" + strings.ReplaceAll(model.NewID(), "-", "")
		subtaskStatuses := []model.KanbanStatusOption{
			{ID: model.NewID(), Name: "Cancelled", Color: "#4b5563", StatusType: "Closed"},
			{ID: model.NewID(), Name: "Completed", Color: "#16a34a", StatusType: "Done"},
		}

		subtaskTable, err := a.Store.Workspace.CreateTable(subtaskTableID, workspaceID, subtaskName, safeSubtaskName, false, "", user.ID, false, true, "", folderID, string(taskOrderJSON), subtaskStatuses, subtaskStatusTableID, subtaskStatusPhysicalName, model.NewID())
		if err != nil {
			tlog.Errorw("Failed to create subtask table", "workspace_id", workspaceID, "error", err)
			return nil, model.NewAppError("workspace.table_create_failed", http.StatusInternalServerError)
		}

		_, err = a.Store.Workspace.CreateTableField(model.CreateFieldParams{
			WorkspaceID:                   workspaceID,
			TableID:                       tableID,
			FieldName:                     "subtasks",
			FieldType:                     "link",
			SQLFieldType:                  "TEXT",
			LinkedTableID:                 subtaskTableID,
			UserID:                        user.ID,
			SelectedType:                  "link",
			LinkBothDirections:            true,
			FieldNameInSecondTable:        "parent_task",
			FieldNameDisplay:              "Subtasks",
			FieldNameInSecondTableDisplay: "Tasks",
			MainFieldID:                   model.NewID(),
			SecondFieldID:                 model.NewID(),
			LinkTableID:                   model.NewID(),
			SecondLinkID:                  model.NewID(),
			LinkTablePhysicalName:         "t" + strings.ReplaceAll(model.NewID(), "-", ""),
			SecondLinkTablePhysicalName:   "t" + strings.ReplaceAll(model.NewID(), "-", ""),
			SingleSelectTableID:           model.NewID(),
			SingleSelectPhysicalName:      "t" + strings.ReplaceAll(model.NewID(), "-", ""),
			LinkViewID:                    model.NewID(),
			SecondLinkViewID:              model.NewID(),
		})
		if err != nil {
			tlog.Errorw("Failed to create subtask link field", "workspace_id", workspaceID, "error", err)
			return nil, model.NewAppError("workspace.table_create_failed", http.StatusInternalServerError)
		}

		workspaceTable.SubtaskProject = subtaskTable
	}

	a.publishProjectChange(ctx, projectChange{kind: "UPDATE_TABLES", workspaceID: workspaceID, tableID: workspaceTable.ID,
		data: map[string]any{"data": workspaceTable}})
	if sub := workspaceTable.SubtaskProject; sub != nil {
		a.publishProjectChange(ctx, projectChange{kind: "UPDATE_TABLES", workspaceID: workspaceID, tableID: sub.ID,
			data: map[string]any{"data": sub}})
	}

	return workspaceTable, nil
}

func (a *App) AddMemberToWorkspace(workspaceID string, userIDs []string, user model.User) ([]model.WorkspaceMember, *model.AppError) {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionAddMemberToWorkspace) {
		return nil, model.NewAppError("workspace.forbidden", http.StatusForbidden)
	}

	return a.addProjectWorkspaceMembers(workspaceID, userIDs, user)
}

func (a *App) addProjectWorkspaceMembers(workspaceID string, userIDs []string, user model.User) ([]model.WorkspaceMember, *model.AppError) {
	now := time.Now().Unix()
	members := make([]model.WorkspaceMember, 0, len(userIDs))
	for _, uid := range userIDs {
		members = append(members, model.WorkspaceMember{
			ID:          model.NewID(),
			UserID:      uid,
			WorkspaceID: workspaceID,
			Role:        "user",
			DateJoined:  now,
		})
	}

	workspaceMembers, err := a.Store.Workspace.AddMember(members)
	if err != nil {
		tlog.Errorw("Failed to add member to workspace", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("workspace.member_add_failed", http.StatusInternalServerError)
	}

	workspaceName, err := a.Store.Workspace.GetNameByID(workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get workspace name for notification", "workspace_id", workspaceID, "error", err)
		return workspaceMembers, nil
	}

	newIDs := make(map[string]bool, len(members))
	for _, m := range members {
		newIDs[m.ID] = true
	}

	for _, added := range workspaceMembers {
		if !newIDs[added.ID] {
			continue
		}

		userID := added.UserID

		a.createProjectNotification(workspaceID, user, model.NOTIFICATION_PROJECT_INVITE, map[string]interface{}{
			"userID":        userID,
			"workspaceName": *workspaceName,
			"workspaceID":   workspaceID,
		})

		a.RecordActivity(user.ID, model.AppProjects, model.ActivityProjectInvite, "workspace", workspaceID, map[string]any{
			"workspaceID":   workspaceID,
			"AddedUser":     userID,
			"WhoAdded":      user.ID,
			"workspaceName": *workspaceName,
		})
	}

	return workspaceMembers, nil
}

// physicalName is the SQL name of a table or column the server creates: its
// kind's letter and the record's own id. What anyone typed is never part of
// it, so it needs no escaping and cannot clash.
func physicalName(kind, id string) string {
	return kind + strings.ReplaceAll(id, "-", "")
}

// collectLinkedTableIDs returns the unique set of LinkedID and ParentTableID values
// from headers that have linked-table relationships. Used to pre-fetch table names
// before building filter SQL.
func collectLinkedTableIDs(headers []model.WorkspaceHeaders) []string {
	seen := make(map[string]struct{})
	for _, h := range headers {
		if h.ParentTableID != "" && !h.SingleSelect {
			if h.LinkedID != "" {
				seen[h.LinkedID] = struct{}{}
			}

			seen[h.ParentTableID] = struct{}{}
		}
	}

	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}

	return ids
}

type LinkedItemsResponse struct {
	Items []map[string]interface{} `json:"items"`
	Total int                      `json:"total"`
	Page  int                      `json:"page"`
	Limit int                      `json:"limit"`
}

func conditionMet(triggerField, operator, value string, fields map[string]interface{}) bool {
	var val string
	if raw, ok := fields[triggerField]; ok && raw != nil {
		val = fmt.Sprintf("%v", raw)
	}

	switch operator {
	case "equals":
		return val == value
	case "not_equals":
		return val != value
	case "contains":
		return strings.Contains(val, value)
	case "is_empty":
		return val == ""
	case "is_not_empty":
		return val != ""
	default:
		return true
	}
}

// A multi-condition rule combines its conditions and ignores the legacy
// single TriggerField.
func visibilityRuleMet(rule *model.AppVisibilityRule, fields map[string]interface{}) bool {
	if rule == nil {
		return true
	}

	if len(rule.Conditions) > 0 {
		or := strings.EqualFold(rule.Combinator, "or")
		for _, c := range rule.Conditions {
			met := conditionMet(c.TriggerField, c.Operator, c.Value, fields)
			if or && met {
				return true
			}

			if !or && !met {
				return false
			}
		}

		return !or // "and": every condition held; "or": none did
	}

	return conditionMet(rule.TriggerField, rule.Operator, rule.Value, fields)
}

func coerceFieldValue(fieldType string, value interface{}) interface{} {
	switch fieldType {
	case "default_date":
		s, ok := value.(string)
		if !ok {
			return value
		}

		if s == "" {
			return nil
		}

		if t, err := time.Parse("2006-01-02", s); err == nil {
			return t.Format("2006-01-02")
		}

		return value
	case "date", "number", "decimal":
		if s, ok := value.(string); ok && s == "" {
			return nil
		}

		return value
	case "bool", "checkbox":
		switch v := value.(type) {
		case string:
			if v == "" || v == "false" || v == "0" {
				return 0
			}

			return 1
		case bool:
			if v {
				return 1
			}

			return 0
		case nil:
			return 0
		}

		return value
	default:
		return value
	}
}

func requiredFieldMissing(rule *model.AppVisibilityRule, fields map[string]interface{}, name string) bool {
	if !visibilityRuleMet(rule, fields) {
		return false
	}

	val, ok := fields[name]
	if text, isText := val.(string); !ok || val == nil || isText && strings.TrimSpace(text) == "" {
		return true
	}

	if slice, isSlice := val.([]interface{}); isSlice && len(slice) == 0 {
		return true
	}

	return false
}
