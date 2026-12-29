// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

type originClientKey struct{}

// WithOriginClient records which browser tab made a request, so that tab can
// recognise the project changes it caused when they come back over the socket.
func WithOriginClient(ctx context.Context, clientID string) context.Context {
	return context.WithValue(ctx, originClientKey{}, clientID)
}

// eventCtx gives publishing its own timeout, apart from the request's: the
// change is already saved, and a client that moved away and cancelled its
// request must not keep everyone else from hearing about it.
func (a *App) eventCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return a.dbCtx(context.WithoutCancel(withPublishAccess(ctx)))
}

func originClient(ctx context.Context) string {
	id, _ := ctx.Value(originClientKey{}).(string)
	return id
}

// projectChange is a saved change in a workspace. task is set for changes to
// a single task; users who are assigned-only for the table receive those only
// when the task is theirs. onlyUsers, when set, limits a change to those
// users, for things only they can see, such as a private view or saved filter.
type projectChange struct {
	kind        string
	workspaceID string
	tableID     string
	task        map[string]any
	data        map[string]any
	onlyUsers   map[string]bool
	// headers are the task's table's, read for the tasks its link cells name.
	headers []model.WorkspaceHeaders
	// revealsField names a field the change gives away the value of, such as
	// the grouping field of a Kanban column, so users kept from it are left out.
	revealsField string
	// optionOf is the table whose field the changed table holds the options
	// of. Who may hear of an option is judged by that table and field, as the
	// option table is in no role.
	optionOf string
	// viewType is the type of the view the change names, so users whose
	// roles show them no tab of that type are left out.
	viewType string
}

// publishProjectChange pushes a change to the connected users who may see it:
// system admins, and members of the workspace, directly or through a group,
// whose roles show them the table.
func (a *App) publishProjectChange(ctx context.Context, change projectChange) {
	a.footers.tableWritten(change.tableID, change.optionOf)

	hub := a.Server.NotificationHub
	if hub == nil {
		return
	}

	if a.publishes != nil {
		ctx = context.WithoutCancel(ctx)
		a.publishes.add(func() { a.sendProjectChange(ctx, hub, change) })

		return
	}

	a.sendProjectChange(ctx, hub, change)
}

func (a *App) sendProjectChange(ctx context.Context, hub *Hub, change projectChange) {
	ctx, cancel := a.eventCtx(ctx)
	defer cancel()

	audience := a.projectChangeRecipients(ctx, change)
	if len(audience.recipients) == 0 {
		return
	}

	data := map[string]any{
		"type":             change.kind,
		"workspace_id":     change.workspaceID,
		"table_id":         change.tableID,
		"origin_client_id": originClient(ctx),
	}
	for k, v := range change.data {
		data[k] = v
	}

	if change.task != nil {
		data["task"] = change.task
	}

	message, err := json.Marshal(model.WebsocketEvent{Event: model.NOTIFICATION_PROJECT_CHANGE, App: model.AppProjects, Data: data})
	if err != nil {
		tlog.Errorw("Failed to encode project change", "type", change.kind, "workspace_id", change.workspaceID, "error", err)
		return
	}

	personal := make(map[string]bool, len(audience.ownTasksOnly)+len(audience.hiddenFields)+len(audience.rollupViews))
	for userID := range audience.ownTasksOnly {
		personal[userID] = true
	}

	for userID := range audience.hiddenFields {
		personal[userID] = true
	}

	for userID := range audience.rollupViews {
		personal[userID] = true
	}

	hub.send(message, func(c *Client) bool { return audience.recipients[c.user] && !personal[c.user] })

	sameCopy := map[string][]string{}
	for userID := range personal {
		key := audience.copyOf[userID]
		sameCopy[key] = append(sameCopy[key], userID)
	}

	// A user who sees only their own tasks in a linked table gets a copy
	// whose links to others' tasks have no names, and one kept from some of
	// the table's fields gets a copy without them. Users whose copies cannot
	// differ share one.
	for _, users := range sameCopy {
		userID := users[0]
		if change.task == nil {
			data["fields"] = withoutHidden(change.data["fields"].([]string), audience.hiddenFields[userID])
			message, err := json.Marshal(model.WebsocketEvent{Event: model.NOTIFICATION_PROJECT_CHANGE, App: model.AppProjects, Data: data})
			if err != nil {
				tlog.Errorw("Failed to encode project change", "type", change.kind, "workspace_id", change.workspaceID, "error", err)
				continue
			}

			hub.send(message, func(c *Client) bool { return slices.Contains(users, c.user) })
			continue
		}

		task := maps.Clone(change.task)
		if seesOwnOnly := audience.ownTasksOnly[userID]; seesOwnOnly != nil {
			a.hideUnseenLinks(ctx, []map[string]interface{}{task}, change.headers, userID, seesOwnOnly)
		}

		// The shared copy counts every linked row; this one counts those the
		// user may see, and works out again the calculations that read them.
		if access := audience.rollupViews[userID]; access != nil {
			a.ownRollups(withRollupAccess(ctx, access, userID), change.tableID, task)
		}

		stripHiddenValues([]map[string]interface{}{task}, audience.hiddenFields[userID])
		data["task"] = task

		message, err := json.Marshal(model.WebsocketEvent{Event: model.NOTIFICATION_PROJECT_CHANGE, App: model.AppProjects, Data: data})
		if err != nil {
			tlog.Errorw("Failed to encode project change", "type", change.kind, "workspace_id", change.workspaceID, "error", err)
			continue
		}

		hub.send(message, func(c *Client) bool { return slices.Contains(users, c.user) })
	}
}

func namesFields(change projectChange) bool {
	_, ok := change.data["fields"].([]string)
	return ok
}

func withoutHidden(fields []string, hidden map[string]bool) []string {
	return slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return hidden[f] })
}

// changeAudience is who may hear of a change and, for the recipients who get
// a copy of their own, what sets it apart: the tables the changed task links
// to where they see only their own tasks, so their copy hides the links to
// others' tasks, the fields kept from them, and the access their rollups are
// worked out with. copyOf is the same for recipients whose copies are alike.
type changeAudience struct {
	recipients   map[string]bool
	ownTasksOnly map[string]func(string) model.SQLFilter
	hiddenFields map[string]map[string]bool
	rollupViews  map[string]interfaces.WorkspaceAccess
	copyOf       map[string]string
}

func (a *App) projectChangeRecipients(ctx context.Context, change projectChange) changeAudience {
	audience := changeAudience{
		recipients:   map[string]bool{},
		ownTasksOnly: map[string]func(string) model.SQLFilter{},
		hiddenFields: map[string]map[string]bool{},
		rollupViews:  map[string]interfaces.WorkspaceAccess{},
		copyOf:       map[string]string{},
	}
	members := a.connectedMembers(ctx, change.workspaceID)

	var candidates []model.User
	for _, user := range members {
		if change.onlyUsers == nil || change.onlyUsers[user.ID] {
			candidates = append(candidates, user)
		}
	}

	if change.tableID == "" {
		for _, user := range candidates {
			audience.recipients[user.ID] = true
		}

		return audience
	}

	var rollups []tableRollup
	if change.task != nil && slices.ContainsFunc(change.headers, func(h model.WorkspaceHeaders) bool { return h.HeaderUsage == "calculations" }) {
		if engine := a.tableCalculationsOf(ctx, change.tableID); engine != nil {
			rollups = engine.rollups
		}
	}

	shownTable := cmp.Or(change.optionOf, change.tableID)
	copyTables := a.readTables(ctx, change.headers, rollups)
	accessOf := a.membersAccess(ctx, candidates, change.workspaceID)
	inScope := map[string]bool{}
	for _, user := range candidates {
		access := accessOf[user.ID]
		if len(access.VisibleTables([]model.WorkspaceTable{{ID: shownTable}})) == 0 {
			continue
		}

		if change.task != nil && !a.taskInScope(ctx, change, access, user.ID, inScope) {
			continue
		}

		hidden := hiddenOnly(access.RestrictedFields(shownTable))
		if hidden[change.revealsField] {
			continue
		}

		if change.viewType != "" && !a.seesViewType(user, change.workspaceID, change.viewType) {
			continue
		}

		audience.recipients[user.ID] = true
		if (change.task != nil || namesFields(change)) && len(hidden) > 0 {
			audience.hiddenFields[user.ID] = hidden
		}

		if len(rollups) > 0 && a.rollupsDiffer(ctx, access, user.ID, rollups) {
			audience.rollupViews[user.ID] = access
		}

		scoped := func(tableID string) bool { return len(access.RowScopes(tableID)) > 0 }
		if change.task != nil && linksToOwnTasksOnly(change.headers, scoped) {
			audience.ownTasksOnly[user.ID] = func(tableID string) model.SQLFilter { return a.rowScopeFilter(access, user.ID, tableID) }
		}

		audience.copyOf[user.ID] = a.copyKey(access, user.ID, copyTables)
	}

	return audience
}

// readTables lists the tables whose rows a task's own copy reads: those its
// links lead to, those its rollups read and those their source fields read.
func (a *App) readTables(ctx context.Context, headers []model.WorkspaceHeaders, rollups []tableRollup) []string {
	var tables []string
	for _, h := range headers {
		if h.LinkedID != "" && !h.SingleSelect && h.ParentTableID != "" {
			tables = append(tables, h.ParentTableID)
		}
	}

	for _, r := range rollups {
		tables = append(tables, r.spec.TableID)
		tables = append(tables, a.rollupSourceTables(ctx, r)...)
	}

	slices.Sort(tables)

	return slices.Compact(tables)
}

// connectedMembers returns the connected users who are members of the
// workspace, directly or through a group.
func (a *App) connectedMembers(ctx context.Context, workspaceID string) []model.User {
	connected := a.Server.NotificationHub.connectedUsers()
	if len(connected) == 0 {
		return nil
	}

	users, err := a.Store.User.GetByIDs(connected)
	if err != nil {
		tlog.Errorw("Failed to load connected users for a project change", "workspace_id", workspaceID, "error", err)
		return nil
	}

	memberIDs, err := a.Store.Workspace.GetMemberUserIDs(ctx, workspaceID, connected)
	if err != nil {
		tlog.Errorw("Failed to load workspace members for a project change", "workspace_id", workspaceID, "error", err)
		return nil
	}

	isMember := make(map[string]bool, len(memberIDs))
	for _, id := range memberIDs {
		isMember[id] = true
	}

	members := make([]model.User, 0, len(memberIDs))
	for _, user := range users {
		if isMember[user.ID] {
			members = append(members, user)
		}
	}

	return members
}

// The assignee travels with the change, so a user who sees only the tasks
// assigned to them is decided from it; any other scope is checked against
// the table, once for each scope in inScope.
func (a *App) taskInScope(ctx context.Context, change projectChange, access interfaces.WorkspaceAccess, userID string, inScope map[string]bool) bool {
	scopes := access.RowScopes(change.tableID)
	if len(scopes) == 0 {
		return true
	}

	if assignedOnly(scopes) {
		assignee, _ := change.task["assignee"].(string)
		return assignee == userID
	}

	scope := a.rowScopeFilter(access, userID, change.tableID)
	if scope.SQL == "" {
		return true
	}

	key := scopeKey(scope)
	if seen, ok := inScope[key]; ok {
		return seen
	}

	inScope[key] = a.rowInScope(ctx, change.tableID, change.task, scope)

	return inScope[key]
}

func (a *App) rowInScope(ctx context.Context, tableID string, task map[string]any, scope model.SQLFilter) bool {
	taskID, _ := task["id"].(string)
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil || taskID == "" {
		return false
	}

	visible, err := a.Store.Workspace.RowsMatching(ctx, tableName, []string{taskID}, scope)
	return err == nil && visible[taskID]
}

// assignedOnly reports whether the user sees only the tasks assigned to them,
// with no rule or record limit beside.
func assignedOnly(scopes []model.RowScope) bool {
	return len(scopes) == 1 && scopes[0].OwnerColumn == "assignee" && len(scopes[0].Conditions) == 0 && len(scopes[0].RecordLimits) == 0 && scopes[0].LinesOf == ""
}

// linksToOwnTasksOnly reports whether a link field among headers leads to a
// table where the user sees only their own tasks.
func linksToOwnTasksOnly(headers []model.WorkspaceHeaders, ownTasksOnly func(tableID string) bool) bool {
	for _, header := range headers {
		if header.LinkedID != "" && !header.SingleSelect && header.ParentTableID != "" && ownTasksOnly(header.ParentTableID) {
			return true
		}
	}

	return false
}

// publishViewChange publishes a change to one view. A private view's changes
// go only to the users who may see it, and are not published when the view is
// unknown.
func (a *App) publishViewChange(ctx context.Context, viewID string, change projectChange) {
	ctx, cancel := a.eventCtx(ctx)
	defer cancel()

	audience, err := a.viewAudience(ctx, viewID)
	if err != nil {
		tlog.Errorw("Failed to load view for a project change", "view_id", viewID, "error", err)
		return
	}

	change.onlyUsers = audience
	a.publishProjectChange(ctx, change)
}

// publishViewAccessChange tells the users who gained or lost a view, when it
// was made public or private or shared differently, as though it had been
// created or deleted. before is the audience the view had before the change.
func (a *App) publishViewAccessChange(ctx context.Context, workspaceID, tableID, viewID string, before map[string]bool) {
	hub := a.Server.NotificationHub
	if hub == nil {
		return
	}

	ctx, cancel := a.eventCtx(ctx)
	defer cancel()

	after, err := a.viewAudience(ctx, viewID)
	if err != nil {
		tlog.Errorw("Failed to load view for a project change", "view_id", viewID, "error", err)
		return
	}

	sees := func(audience map[string]bool, userID string) bool { return audience == nil || audience[userID] }
	gained, lost, kept := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, id := range hub.connectedUsers() {
		switch b, s := sees(before, id), sees(after, id); {
		case !b && s:
			gained[id] = true
		case b && !s:
			lost[id] = true
		case b && s:
			kept[id] = true
		}
	}

	if len(lost) > 0 {
		a.publishProjectChange(ctx, projectChange{kind: "DELETE_VIEW", workspaceID: workspaceID, tableID: tableID,
			data: map[string]any{"delete_id": viewID}, onlyUsers: lost})
	}
	// Those who still see the view are told whether it is now public, which
	// their view menus offer to change.
	if len(kept) > 0 {
		a.publishProjectChange(ctx, projectChange{kind: "VIEW_VISIBILITY", workspaceID: workspaceID, tableID: tableID,
			data: map[string]any{"view_id": viewID, "is_public": after == nil}, onlyUsers: kept})
	}

	if len(gained) == 0 {
		return
	}

	view, err := a.Store.Workspace.GetView(ctx, viewID)
	if err != nil {
		tlog.Errorw("Failed to load view for a project change", "view_id", viewID, "error", err)
		return
	}

	kind := "VIEW_CREATED"
	if view.ViewType == "grid" {
		kind = "CREATE_GRID_VIEW"
	}

	a.publishProjectChange(ctx, projectChange{kind: kind, workspaceID: workspaceID, tableID: tableID,
		data: map[string]any{"data": view}, onlyUsers: gained})
}

// publishViewRenamed tells those who see a view its new name, so their tab
// lists follow without a reload.
func (a *App) publishViewRenamed(ctx context.Context, workspaceID, tableID, viewID, viewType, name string) {
	change := projectChange{kind: "VIEW_RENAMED", workspaceID: workspaceID, tableID: tableID, viewType: viewType,
		data: map[string]any{"view_id": viewID, "name": name}}

	audience, err := a.viewAudience(ctx, viewID)
	if err != nil {
		tlog.Errorw("Failed to load view for a project change", "view_id", viewID, "error", err)
		return
	}

	change.onlyUsers = audience
	a.publishProjectChange(ctx, change)
}

// seesViewType is whether the user's roles show them the tabs of a view
// type, as the tab bar decides: every type for roles that name none, and a
// grid's default tab always, so grids are not judged here.
func (a *App) seesViewType(user model.User, workspaceID, viewType string) bool {
	if viewType == "grid" || user.Role == model.SystemAdminRoleId {
		return true
	}

	names, ok := a.effectiveWorkspaceRoleNames(user.ID, workspaceID)
	if !ok {
		return false
	}

	roles, err := a.Store.Workspace.GetRolesByName(names, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to get roles from database", "user_id", user.ID, "workspace_id", workspaceID, "error", err)
		return false
	}

	namesAny := false
	for _, role := range roles {
		for _, permission := range role.Permissions {
			if permission == "views_"+viewType {
				return true
			}

			namesAny = namesAny || strings.HasPrefix(permission, "views_")
		}
	}

	return !namesAny
}

// viewAudience returns nil for a public view, and otherwise the creator of the
// view and the users it is shared with.
func (a *App) viewAudience(ctx context.Context, viewID string) (map[string]bool, error) {
	isPublic, createdBy, err := a.Store.Workspace.GetViewVisibility(ctx, viewID)
	if err != nil || isPublic {
		return nil, err
	}

	shared, err := a.Store.Workspace.GetViewSharedUserIDs(viewID)
	if err != nil {
		return nil, err
	}

	audience := map[string]bool{createdBy: true}
	for _, id := range shared {
		audience[id] = true
	}

	return audience, nil
}

// publishTaskRow publishes a task as a grid page returns it, so clients can
// put it in place of the row they hold. Rows of single-select tables are
// options, not tasks, so they go to everyone who can see the table.
func (a *App) publishTaskRow(ctx context.Context, kind, workspaceID, tableID, taskID string) {
	ctx = withPublishAccess(ctx)
	a.publishRowChange(ctx, kind, workspaceID, tableID, taskID, nil)
	a.publishRollupParents(ctx, workspaceID, a.rollupParentsOf(ctx, tableID, []string{taskID}))
}

// publishRowChange publishes one row; the rows whose rollups read it are not
// sent, so that a rollup's own update does not start another. onlyUsers, when
// set, limits it to those users.
func (a *App) publishRowChange(ctx context.Context, kind, workspaceID, tableID, taskID string, onlyUsers map[string]bool) {
	a.footers.tableWritten(tableID)

	ctx, cancel := a.eventCtx(ctx)
	defer cancel()

	row, headers, isSingleSelect, ok := a.loadTaskRow(ctx, tableID, taskID)
	if !ok {
		return
	}

	change := projectChange{kind: kind, workspaceID: workspaceID, tableID: tableID, onlyUsers: onlyUsers}
	if isSingleSelect {
		change.data = map[string]any{"row": row}
		change.optionOf, change.revealsField = a.optionOwner(ctx, tableID)
	} else {
		change.task = row
		change.headers = headers
	}

	a.publishProjectChange(ctx, change)
}

// optionOwner returns the table and field an option table holds the options
// of, or nothing when it is not one.
func (a *App) optionOwner(ctx context.Context, optionTableID string) (string, string) {
	tableID, field, err := a.Store.Workspace.GetOptionTableField(ctx, optionTableID)
	if err != nil {
		tlog.Errorw("Failed to find whose options a table holds", "table_id", optionTableID, "error", err)
		return "", ""
	}

	return tableID, field
}

// scopedViewers maps each task to the connected members who see it while
// their roles limit which of the table's rows they see. Members who see every
// row are left out, as they hear of every change to the table anyway.
func (a *App) scopedViewers(ctx context.Context, workspaceID, tableID string, taskIDs []string) map[string]map[string]bool {
	viewers := make(map[string]map[string]bool)
	if a.Server.NotificationHub == nil || len(taskIDs) == 0 {
		return viewers
	}

	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return viewers
	}

	members := a.connectedMembers(ctx, workspaceID)
	accessOf := a.membersAccess(ctx, members, workspaceID)
	matched := map[string]map[string]bool{}
	for _, user := range members {
		access := accessOf[user.ID]
		if len(access.VisibleTables([]model.WorkspaceTable{{ID: tableID}})) == 0 || len(access.RowScopes(tableID)) == 0 {
			continue
		}

		scope := a.rowScopeFilter(access, user.ID, tableID)
		if scope.SQL == "" {
			continue
		}

		visible, ok := matched[scopeKey(scope)]
		if !ok {
			var err error
			visible, err = a.Store.Workspace.RowsMatching(ctx, tableName, taskIDs, scope)
			if err != nil {
				tlog.Warnw("Failed to check who sees a changed task", "table_id", tableID, "user_id", user.ID, "error", err)
				continue
			}

			matched[scopeKey(scope)] = visible
		}

		for id := range visible {
			if viewers[id] == nil {
				viewers[id] = make(map[string]bool)
			}
			viewers[id][user.ID] = true
		}
	}

	return viewers
}

// publishTaskUpdate publishes an update to a task that may have moved into or
// out of what some users see, such as a new assignee or new links. Users whose
// roles limit the rows they see never hear about a task they cannot see, so
// those who saw it before the change, before, are told to drop it, and those
// who see it only now are sent it as a task they have not seen. Both are sent
// again the rows whose rollups read it, as those count only the rows they see.
func (a *App) publishTaskUpdate(ctx context.Context, workspaceID, tableID, taskID string, before map[string]bool) {
	a.footers.tableWritten(tableID)

	ctx, cancel := a.eventCtx(ctx)
	defer cancel()

	row, headers, isSingleSelect, ok := a.loadTaskRow(ctx, tableID, taskID)
	if !ok {
		return
	}

	if isSingleSelect {
		optionOf, field := a.optionOwner(ctx, tableID)
		a.publishProjectChange(ctx, projectChange{kind: "task_updated", workspaceID: workspaceID, tableID: tableID, data: map[string]any{"row": row},
			optionOf: optionOf, revealsField: field})
		return
	}

	a.publishProjectChange(ctx, projectChange{kind: "task_updated", workspaceID: workspaceID, tableID: tableID, task: row, headers: headers})

	after := a.scopedViewers(ctx, workspaceID, tableID, []string{taskID})[taskID]
	lost, gained := map[string]bool{}, map[string]bool{}
	for id := range before {
		if !after[id] {
			lost[id] = true
		}
	}

	for id := range after {
		if !before[id] {
			gained[id] = true
		}
	}

	if len(lost) > 0 {
		a.publishProjectChange(ctx, projectChange{kind: "task_unassigned", workspaceID: workspaceID, tableID: tableID,
			data: map[string]any{"task_id": taskID}, onlyUsers: lost})
	}

	if len(gained) > 0 {
		a.publishProjectChange(ctx, projectChange{kind: "task_created", workspaceID: workspaceID, tableID: tableID, task: row, headers: headers, onlyUsers: gained})
	}

	changedHands := maps.Clone(lost)
	maps.Copy(changedHands, gained)
	if len(changedHands) > 0 {
		a.publishLinesFollowing(ctx, workspaceID, tableID, changedHands)

		parents := []map[string][]string{a.rollupParentsOf(ctx, tableID, []string{taskID})}
		parents = append(parents, a.rollupParentsOfLines(ctx, tableID, taskID)...)
		a.publishRollupParentsTo(ctx, workspaceID, changedHands, parents...)
	}
}

// rollupParentsOfLines finds the rows whose rollups read the lines of taskID,
// as the lines a user sees follow the parents they see.
func (a *App) rollupParentsOfLines(ctx context.Context, tableID, taskID string) []map[string][]string {
	lines, err := a.Store.Workspace.GetLinesOf(ctx, tableID, []string{taskID})
	if err != nil {
		tlog.Warnw("Failed to find the lines of a row that changed hands", "table_id", tableID, "task_id", taskID, "error", err)
		return nil
	}

	var parents []map[string][]string
	for _, l := range lines {
		parents = append(parents, a.rollupParentsOf(ctx, l.TableID, l.TaskIDs))
	}

	return parents
}

// publishLinesFollowing has the users who came to see or stopped seeing a row
// of tableID read its lines tables again, as the lines a user sees may follow
// the parents they see.
func (a *App) publishLinesFollowing(ctx context.Context, workspaceID, tableID string, users map[string]bool) {
	rules, err := a.Store.Workspace.GetTableRules(ctx, []string{tableID})
	if err != nil {
		tlog.Warnw("Failed to find the lines of a table whose row changed hands", "table_id", tableID, "error", err)
		return
	}

	for _, r := range rules {
		if r.LinesOfTableID != tableID || r.TableID == tableID {
			continue
		}

		a.publishProjectChange(ctx, projectChange{kind: "stored_values_refreshed", workspaceID: workspaceID, tableID: r.TableID,
			data: map[string]any{"fields": []string{}}, onlyUsers: users})
	}
}

// ownRollups puts into task, a row as loadTaskRow gives it, its rollups as
// the viewer under ctx sees them, and the calculations that read them worked
// out again from those. A calculation it cannot work out again is left out,
// as it holds the rollup of every row.
func (a *App) ownRollups(ctx context.Context, tableID string, task map[string]interface{}) {
	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return
	}

	a.fillRollups(ctx, tableID, engine.rollups, []map[string]interface{}{task})

	taskID, _ := task["id"].(string)
	own, _, _, ok := a.readTaskRow(ctx, tableID, taskID)
	for _, name := range engine.fromRollups() {
		if ok {
			task[name] = own[name]
		} else {
			delete(task, name)
		}
	}
}

func (a *App) loadTaskRow(ctx context.Context, tableID, taskID string) (map[string]interface{}, []model.WorkspaceHeaders, bool, bool) {
	return a.readTaskRow(withEveryRollupRow(ctx), tableID, taskID)
}

// readTaskRow is loadTaskRow with the rollups worked out for the viewer
// under ctx.
func (a *App) readTaskRow(ctx context.Context, tableID, taskID string) (map[string]interface{}, []model.WorkspaceHeaders, bool, bool) {
	tableName, isSingleSelect, err := a.Store.Workspace.GetTableMeta(tableID)
	if err != nil {
		tlog.Errorw("Failed to load table for a project change", "table_id", tableID, "error", err)
		return nil, nil, false, false
	}

	row, err := a.Store.Workspace.GetTableRowByID(tableName, taskID)
	if err != nil || row == nil {
		tlog.Errorw("Failed to load task for a project change", "table_id", tableID, "task_id", taskID, "error", err)
		return nil, nil, false, false
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		tlog.Errorw("Failed to load columns for a project change", "table_id", tableID, "error", err)
		return nil, nil, false, false
	}

	headers := a.buildTableHeaders(tableID, colTypes, false, true)
	rows := []map[string]interface{}{row}
	a.withCalculatedValues(ctx, tableID, headers, rows)
	a.hydrateLinkedAndSingleSelect(ctx, rows, headers)
	a.hydrateFileAttachments(ctx, rows, headers, tableID)
	if !isSingleSelect {
		a.hydrateLockedFields(ctx, rows, tableID)
	}
	return rows[0], headers, isSingleSelect, true
}

// taskRef identifies a task for a change that does not carry the task itself,
// with enough of it to decide who may hear about it.
func (a *App) taskRef(tableID, taskID string) map[string]any {
	ref := map[string]any{"id": taskID}
	if tableName, err := a.Store.Workspace.GetTableName(tableID); err == nil {
		if assignee, err := a.Store.Workspace.GetTaskAssigneeID(tableName, taskID); err == nil {
			ref["assignee"] = assignee
		}
	}

	return ref
}
