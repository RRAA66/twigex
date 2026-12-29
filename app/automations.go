// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/internal/ratelimit"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const (
	automationPageLimit = 100
	// automationTestsPerMinute caps a member's tests, each a full render and
	// leak check of the channel.
	automationTestsPerMinute = 30
)

func (a *App) canManageAutomations(user model.User, workspaceID string) *model.AppError {
	if !a.ProjectWorkspaceHasPermission(user, workspaceID, model.PermissionManageAutomations) {
		return model.NewAppError("automation.forbidden", http.StatusForbidden)
	}

	return nil
}

func pageBounds(offset, limit int) (int, int) {
	if limit <= 0 || limit > automationPageLimit {
		limit = automationPageLimit
	}

	return max(offset, 0), limit
}

func (a *App) ListAutomations(ctx context.Context, workspaceID, tableID string, offset, limit int, user model.User) (*model.AutomationList, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	hidden, err := a.hiddenTables(user, workspaceID)
	if err != nil {
		tlog.Errorw("Failed to read which tables are hidden for automations", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	offset, limit = pageBounds(offset, limit)
	list, err := a.Store.Automations.List(ctx, workspaceID, tableID, hidden, offset, limit)
	if err != nil {
		tlog.Errorw("Failed to list automations", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	return list, nil
}

func (a *App) GetAutomation(ctx context.Context, workspaceID, id string, user model.User) (*model.Automation, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	return a.loadAutomationWarned(ctx, workspaceID, id, user)
}

// loadAutomation gives an automation of the workspace, as one the user
// may see: one on a table hidden from them is not found.
func (a *App) loadAutomation(ctx context.Context, workspaceID, id string, user model.User) (*model.Automation, *model.AppError) {
	found, err := a.Store.Automations.Get(ctx, workspaceID, id)
	if err != nil {
		tlog.Errorw("Failed to load an automation", "automation_id", id, "error", err)
		return nil, model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	if found == nil || a.tableHiddenFrom(user, workspaceID, found.ScopeID) {
		return nil, model.NewAppError("automation.not_found", http.StatusNotFound)
	}

	return found, nil
}

func (a *App) tableHiddenFrom(user model.User, workspaceID, tableID string) bool {
	access := a.resolveAccess(a.buildAccessInput(user, workspaceID))

	return len(access.VisibleTables([]model.WorkspaceTable{{ID: tableID}})) == 0
}

func (a *App) hiddenTables(user model.User, workspaceID string) ([]string, error) {
	tables, err := a.Store.Workspace.GetAllTablesBasic(workspaceID)
	if err != nil {
		return nil, err
	}

	shown := map[string]bool{}
	for _, t := range a.resolveAccess(a.buildAccessInput(user, workspaceID)).VisibleTables(tables) {
		shown[t.ID] = true
	}

	var hidden []string
	for _, t := range tables {
		if !shown[t.ID] {
			hidden = append(hidden, t.ID)
		}
	}

	return hidden, nil
}

// SaveAutomation creates a draft, or saves the definition of one that
// exists, whose state stays as it is. Messages post as the owner, so who
// saves another's automation becomes its owner, as Take over does.
func (a *App) SaveAutomation(ctx context.Context, workspaceID string, in model.Automation, user model.User) (*model.Automation, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	now := time.Now().Unix()
	seen := in.UpdatedAt
	in.WorkspaceID = workspaceID
	in.UpdatedBy = user.ID
	in.UpdatedAt = now

	var old *model.Automation
	if in.ID != "" {
		found, appErr := a.loadAutomationWarned(ctx, workspaceID, in.ID, user)
		if appErr != nil {
			return nil, appErr
		}

		// A save from a page opened before another save would undo it.
		if seen != 0 && seen != found.UpdatedAt {
			return nil, model.NewAppError("automation.changed", http.StatusConflict)
		}

		old = found
	}

	if appErr := a.validateAutomation(ctx, &in, user); appErr != nil {
		return nil, appErr
	}

	var err error
	action := model.AutomationDidEdit
	in.OwnerID = user.ID
	if in.ID == "" {
		in.ID = model.NewID()
		in.State = model.AutomationStateDraft
		in.CreatedBy = user.ID
		in.CreatedAt = now
		action = model.AutomationDidCreate
		err = a.Store.Automations.Create(ctx, &in)
	} else {
		err = a.Store.Automations.Update(ctx, &in)
	}

	if err != nil {
		tlog.Errorw("Failed to save an automation", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("automation.save_failed", http.StatusInternalServerError)
	}

	a.recordAutomation(ctx, &in, action, user.ID, nil)
	if old != nil && old.OwnerID != user.ID {
		a.recordAutomation(ctx, &in, model.AutomationDidTakeOver, user.ID, map[string]string{"from": old.OwnerName})
	}

	return a.loadAutomationWarned(ctx, workspaceID, in.ID, user)
}

// CheckAutomation validates a definition, saved or not, as saving it
// would, and gives its warnings without saving it, so they can be asked
// about first.
func (a *App) CheckAutomation(ctx context.Context, workspaceID string, in model.Automation, user model.User) ([]model.AutomationWarning, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	in.WorkspaceID = workspaceID
	if in.ID != "" {
		if _, appErr := a.loadAutomation(ctx, workspaceID, in.ID, user); appErr != nil {
			return nil, appErr
		}
	}

	if appErr := a.validateAutomation(ctx, &in, user); appErr != nil {
		return nil, appErr
	}

	return a.automationWarnings(ctx, &in), nil
}

func (a *App) loadAutomationWarned(ctx context.Context, workspaceID, id string, user model.User) (*model.Automation, *model.AppError) {
	found, appErr := a.loadAutomation(ctx, workspaceID, id, user)
	if appErr != nil {
		return nil, appErr
	}

	found.Warnings = a.automationWarnings(ctx, found)
	if owner, err := a.Store.User.Get(found.OwnerID); err == nil && owner != nil {
		found.OwnerName = strings.TrimSpace(owner.Name + " " + owner.LastName)
	}

	found.ChannelType = a.automationChannelType(found)

	return found, nil
}

// automationChannelType gives the type of the channel the automation posts
// to, so the builder can say a public channel takes links only even when
// that channel is not among the few it lists.
func (a *App) automationChannelType(auto *model.Automation) string {
	for _, action := range auto.Actions {
		if action.Type != model.AutomationActionChatPost {
			continue
		}

		var cfg model.AutomationChatPost
		if json.Unmarshal(action.Config, &cfg) != nil || cfg.ChannelID == "" {
			return ""
		}

		channel, err := a.Store.Channels.Get(cfg.ChannelID)
		if err != nil || channel == nil {
			return ""
		}

		return channel.Type
	}

	return ""
}

func (a *App) SetAutomationState(ctx context.Context, workspaceID, id, state string, user model.User) (*model.Automation, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	if state != model.AutomationStateOn && state != model.AutomationStatePaused {
		return nil, model.NewAppError("automation.invalid_state", http.StatusBadRequest)
	}

	found, appErr := a.loadAutomation(ctx, workspaceID, id, user)
	if appErr != nil {
		return nil, appErr
	}

	if state == model.AutomationStateOn {
		owner, err := a.Store.User.Get(found.OwnerID)
		if err != nil || owner == nil {
			return nil, model.NewAppError("automation.owner_gone", http.StatusBadRequest)
		}

		if owner.DeactivatedAt != 0 || a.canManageAutomations(*owner, workspaceID) != nil {
			return nil, model.NewAppError("automation.owner_cannot_run", http.StatusBadRequest)
		}

		if appErr := a.validateAutomation(ctx, found, *owner); appErr != nil {
			if appErr.ID == "automation.field_hidden" && owner.ID != user.ID {
				return nil, model.NewAppError("automation.field_hidden_owner", appErr.Status)
			}

			if appErr.ID == "automation.table_hidden" && owner.ID != user.ID {
				return nil, model.NewAppError("automation.table_hidden_owner", appErr.Status)
			}

			return nil, appErr
		}
	}

	if err := a.Store.Automations.SetState(ctx, id, state, "", user.ID); err != nil {
		tlog.Errorw("Failed to change an automation's state", "automation_id", id, "error", err)
		return nil, model.NewAppError("automation.save_failed", http.StatusInternalServerError)
	}

	action := model.AutomationDidPause
	if state == model.AutomationStateOn {
		action = model.AutomationDidTurnOn
	}

	a.recordAutomation(ctx, found, action, user.ID, nil)
	return a.loadAutomationWarned(ctx, workspaceID, id, user)
}

func (a *App) DeleteAutomation(ctx context.Context, workspaceID, id string, user model.User) *model.AppError {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return appErr
	}

	found, appErr := a.loadAutomation(ctx, workspaceID, id, user)
	if appErr != nil {
		return appErr
	}

	if err := a.Store.Automations.Delete(ctx, id, user.ID); err != nil {
		tlog.Errorw("Failed to delete an automation", "automation_id", id, "error", err)
		return model.NewAppError("automation.save_failed", http.StatusInternalServerError)
	}

	a.recordAutomation(ctx, found, model.AutomationDidDelete, user.ID, nil)
	return nil
}

// TakeOverAutomation makes the user the owner of an automation, so its
// runs post as them from now on. One that is on must still run as they
// own it: they must be able to post to its channel.
func (a *App) TakeOverAutomation(ctx context.Context, workspaceID, id string, user model.User) (*model.Automation, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	found, appErr := a.loadAutomationWarned(ctx, workspaceID, id, user)
	if appErr != nil {
		return nil, appErr
	}

	if found.OwnerID == user.ID {
		return nil, model.NewAppError("automation.already_owner", http.StatusBadRequest)
	}

	if found.State == model.AutomationStateOn {
		check := *found
		if appErr := a.validateAutomation(ctx, &check, user); appErr != nil {
			return nil, appErr
		}
	}

	if err := a.Store.Automations.SetOwner(ctx, id, user.ID, user.ID); err != nil {
		tlog.Errorw("Failed to take over an automation", "automation_id", id, "error", err)
		return nil, model.NewAppError("automation.save_failed", http.StatusInternalServerError)
	}

	a.recordAutomation(ctx, found, model.AutomationDidTakeOver, user.ID, map[string]string{"from": found.OwnerName})
	return a.loadAutomationWarned(ctx, workspaceID, id, user)
}

// RetryAutomationRun queues a failed run of an automation that is on for
// one attempt more, now. It runs as a run does: the owner, the channel and
// the leak check are checked again, and actions already done are not
// done twice.
func (a *App) RetryAutomationRun(ctx context.Context, workspaceID, id, runID string, user model.User) *model.AppError {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return appErr
	}

	found, appErr := a.loadAutomation(ctx, workspaceID, id, user)
	if appErr != nil {
		return appErr
	}

	if found.State != model.AutomationStateOn {
		return model.NewAppError("automation.retry_not_on", http.StatusBadRequest)
	}

	queued, err := a.Store.Automations.RetryRun(ctx, id, runID)
	if err != nil {
		tlog.Errorw("Failed to retry an automation run", "run_id", runID, "error", err)
		return model.NewAppError("automation.save_failed", http.StatusInternalServerError)
	}

	if !queued {
		return model.NewAppError("automation.retry_not_failed", http.StatusConflict)
	}

	a.recordAutomation(ctx, found, model.AutomationDidRetry, user.ID, map[string]string{"run": runID})
	return nil
}

func (a *App) ListAutomationRuns(ctx context.Context, workspaceID, id, status string, offset, limit int, user model.User) (*model.AutomationRunList, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	found, appErr := a.loadAutomation(ctx, workspaceID, id, user)
	if appErr != nil {
		return nil, appErr
	}

	offset, limit = pageBounds(offset, limit)
	list, err := a.Store.Automations.ListRuns(ctx, id, status, offset, limit)
	if err != nil {
		tlog.Errorw("Failed to list automation runs", "automation_id", id, "error", err)
		return nil, model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	a.nameRunRows(found.ScopeID, list.Items)
	a.hideRunsFrom(ctx, found, user, list.Items)
	a.nameRunReasons(ctx, found, user, list.Items)
	return list, nil
}

// hideRunsFrom leaves out of runs what the viewer may not see: the posted
// message and row name of a run about rows or fields hidden from them, by
// the table and fields the run used as well as those used now, and the name
// of a channel they are not in. What cannot be checked is left out.
func (a *App) hideRunsFrom(ctx context.Context, auto *model.Automation, viewer model.User, runs []model.AutomationRun) {
	fields := []string{"name"}
	for _, action := range auto.Actions {
		fields = append(fields, usedFields(auto, action)...)
	}

	member := map[string]bool{}
	for i := range runs {
		run := &runs[i]
		tableID, used := auto.ScopeID, slices.Clone(fields)
		for _, step := range run.Steps {
			tableID = cmp.Or(step.TableID, tableID)
			used = append(used, step.Fields...)
		}

		if len(run.RowIDs) > 0 && !a.runVisibleTo(ctx, auto.WorkspaceID, tableID, run.RowIDs, used, viewer) {
			run.RowName = ""
			run.RowIDs = nil
			for j := range run.Steps {
				run.Steps[j].Output = ""
				for k := range run.Steps[j].Receivers {
					run.Steps[j].Receivers[k].UserID, run.Steps[j].Receivers[k].Name = "", ""
					run.Steps[j].Receivers[k].Reason = nil
				}

				for k := range run.Steps[j].Reasons {
					run.Steps[j].Reasons[k].UserID, run.Steps[j].Reasons[k].Field = "", ""
				}
			}
		}

		for j, step := range run.Steps {
			run.Steps[j].TableID, run.Steps[j].Fields = "", nil
			if step.ChannelID == "" {
				continue
			}

			if _, seen := member[step.ChannelID]; !seen {
				in, err := a.Store.Channels.IsMember(step.ChannelID, viewer.ID)
				member[step.ChannelID] = err == nil && in
			}

			if !member[step.ChannelID] {
				run.ChannelName = ""
			}
		}
	}
}

// nameRunReasons names the people, fields and channels of the runs'
// reasons as they are now, but only those the viewer may see: a field
// hidden from them, a channel they are not in and that channel's members
// stay unnamed, and the UI words such a reason without the name.
func (a *App) nameRunReasons(ctx context.Context, auto *model.Automation, viewer model.User, runs []model.AutomationRun) {
	type found struct {
		reason  *model.AutomationReason
		tableID string
	}

	var reasons []found
	for i := range runs {
		for j := range runs[i].Steps {
			step := &runs[i].Steps[j]
			tableID := cmp.Or(step.TableID, auto.ScopeID)
			for k := range step.Reasons {
				reasons = append(reasons, found{&step.Reasons[k], tableID})
			}

			for k := range step.Receivers {
				if r := step.Receivers[k].Reason; r != nil {
					reasons = append(reasons, found{r, tableID})
				}
			}
		}
	}

	if len(reasons) == 0 {
		return
	}

	member := map[string]bool{}
	channels := map[string]string{}
	var userIDs []string
	for _, f := range reasons {
		r := f.reason
		if _, seen := member[r.ChannelID]; r.ChannelID != "" && !seen {
			in, err := a.Store.Channels.IsMember(r.ChannelID, viewer.ID)
			member[r.ChannelID] = err == nil && in
			if ch, err := a.Store.Channels.Get(r.ChannelID); member[r.ChannelID] && err == nil && ch != nil {
				channels[r.ChannelID] = cmp.Or(ch.DisplayName, ch.Name)
			}
		}

		if r.UserID != "" && (r.ChannelID == "" || member[r.ChannelID]) {
			userIDs = append(userIDs, r.UserID)
		}
	}

	users := map[string]string{}
	if len(userIDs) > 0 {
		list, err := a.Store.User.GetByIDs(slices.Compact(slices.Sorted(slices.Values(userIDs))))
		if err != nil {
			tlog.Warnw("Failed to name the people of automation run reasons", "automation_id", auto.ID, "error", err)
		}

		for _, u := range list {
			users[u.ID] = strings.TrimSpace(u.Name + " " + u.LastName)
		}
	}

	fieldsOf := map[string]map[string]string{}
	for _, f := range reasons {
		r := f.reason
		if r.ChannelID == "" || member[r.ChannelID] {
			r.UserName, r.ChannelName = users[r.UserID], channels[r.ChannelID]
		}

		if r.Field == "" {
			continue
		}

		if _, seen := fieldsOf[f.tableID]; !seen {
			fieldsOf[f.tableID] = a.fieldNamesFor(ctx, viewer, auto.WorkspaceID, f.tableID)
		}

		r.FieldName = fieldsOf[f.tableID][r.Field]
	}
}

func (a *App) fieldNamesFor(_ context.Context, viewer model.User, workspaceID, tableID string) map[string]string {
	headers, appErr := a.automationHeaders(tableID)
	if appErr != nil {
		return nil
	}

	hidden := a.hiddenFieldsFor(viewer, workspaceID, tableID)
	names := map[string]string{}
	for _, h := range headers {
		if !hidden[h.Name] {
			names[h.Name] = cmp.Or(h.DisplayName, h.Name)
		}
	}

	return names
}

func (a *App) runVisibleTo(ctx context.Context, workspaceID, tableID string, rowIDs, fields []string, viewer model.User) bool {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return false
	}

	return len(a.automationBlocked(ctx, workspaceID, tableID, tableName, rowIDs, fields, []model.User{viewer})) == 0
}

func (a *App) nameRunRows(tableID string, runs []model.AutomationRun) {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return
	}

	var receiverIDs []string
	for _, run := range runs {
		for _, step := range run.Steps {
			for _, r := range step.Receivers {
				receiverIDs = append(receiverIDs, r.UserID)
			}
		}
	}

	names := map[string]string{}
	if len(receiverIDs) > 0 {
		users, err := a.Store.User.GetByIDs(slices.Compact(slices.Sorted(slices.Values(receiverIDs))))
		if err != nil {
			tlog.Warnw("Failed to name the receivers of automation runs", "table_id", tableID, "error", err)
		}

		for _, u := range users {
			names[u.ID] = strings.TrimSpace(u.Name + " " + u.LastName)
		}
	}

	channels := map[string]string{}
	for i, run := range runs {
		for j, step := range run.Steps {
			for k, r := range step.Receivers {
				runs[i].Steps[j].Receivers[k].Name = names[r.UserID]
			}

			if step.ChannelID == "" {
				continue
			}

			if _, seen := channels[step.ChannelID]; !seen {
				if ch, err := a.Store.Channels.Get(step.ChannelID); err == nil && ch != nil {
					channels[step.ChannelID] = cmp.Or(ch.DisplayName, ch.Name)
				}
			}

			runs[i].ChannelName = channels[step.ChannelID]
		}

		if run.RowID == "" || run.RowID == model.AutomationBatchRowID {
			continue
		}

		if row, err := a.Store.Workspace.GetTableRowByID(tableName, run.RowID); err == nil && row != nil {
			runs[i].RowName = cellText(row["name"])
		}
	}
}

type AutomationChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// AutomationChannels gives the channels the user is a member of, and could
// post to, whose name holds query.
func (a *App) AutomationChannels(_ context.Context, workspaceID, query string, user model.User) ([]AutomationChannel, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	channels, err := a.Store.Channels.GetAllForUser(user.ID)
	if err != nil {
		tlog.Errorw("Failed to list channels for automations", "user_id", user.ID, "error", err)
		return nil, model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	query = strings.ToLower(strings.TrimSpace(query))
	found := []AutomationChannel{}
	for _, ch := range channels {
		if ch.DeletedAt != 0 || ch.Type == model.ChannelTypeDirect {
			continue
		}

		name := ch.DisplayName
		if name == "" {
			name = ch.Name
		}

		if query != "" && !strings.Contains(strings.ToLower(name), query) {
			continue
		}

		found = append(found, AutomationChannel{ID: ch.ID, Name: name, Type: ch.Type})
		if len(found) == 20 {
			break
		}
	}

	return found, nil
}

func (a *App) validateAutomation(ctx context.Context, in *model.Automation, owner model.User) *model.AppError {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 255 {
		return model.NewAppError("automation.invalid_name", http.StatusBadRequest)
	}

	if in.ScopeType == "" {
		in.ScopeType = model.AutomationScopeTable
	}

	if in.ScopeType != model.AutomationScopeTable {
		return model.NewAppError("automation.invalid_scope", http.StatusBadRequest)
	}

	alive, err := a.Store.Automations.TableAlive(ctx, in.WorkspaceID, in.ScopeID)
	if err != nil {
		return model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	if !alive {
		return model.NewAppError("automation.invalid_table", http.StatusBadRequest)
	}

	if a.tableHiddenFrom(owner, in.WorkspaceID, in.ScopeID) {
		return model.NewAppError("automation.table_hidden", http.StatusForbidden)
	}

	headers, appErr := a.automationHeaders(in.ScopeID)
	if appErr != nil {
		return appErr
	}

	known := func(f string) bool {
		return slices.ContainsFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == f })
	}

	if slices.ContainsFunc(conditionFields(in.Conditions), func(f string) bool { return !known(f) }) {
		return model.NewAppError("automation.deleted_field", http.StatusBadRequest)
	}

	switch in.TriggerType {
	case model.AutomationTriggerRowCreated:
		in.TriggerConfig = json.RawMessage("{}")
	case model.AutomationTriggerFieldChanged:
		var cfg model.AutomationFieldChange
		if json.Unmarshal(in.TriggerConfig, &cfg) != nil || len(cfg.To) == 0 {
			return model.NewAppError("automation.invalid_trigger", http.StatusBadRequest)
		}

		at := slices.IndexFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == cfg.Field })
		if at < 0 {
			return model.NewAppError("automation.invalid_trigger", http.StatusBadRequest)
		}

		if computedField(headers[at]) {
			return model.NewAppError("automation.computed_trigger", http.StatusBadRequest)
		}

		to, ok := storedTriggerValues(headers[at], cfg.To)
		if !ok {
			return model.NewAppError("automation.invalid_trigger_value", http.StatusBadRequest)
		}

		if appErr := a.requireTriggerValues(ctx, owner, in.WorkspaceID, in.ScopeID, headers[at], to); appErr != nil {
			return appErr
		}

		cfg.To = to
		in.TriggerConfig, _ = json.Marshal(cfg)
	default:
		return model.NewAppError("automation.invalid_trigger", http.StatusBadRequest)
	}

	if len(in.Actions) == 0 {
		return model.NewAppError("automation.invalid_action", http.StatusBadRequest)
	}

	hidden := a.hiddenFieldsFor(owner, in.WorkspaceID, in.ScopeID)
	for _, action := range in.Actions {
		if appErr := a.checkAction(ctx, action, owner, headers); appErr != nil {
			return appErr
		}

		if slices.ContainsFunc(usedFields(in, action), func(f string) bool { return hidden[f] }) {
			return model.NewAppError("automation.field_hidden", http.StatusForbidden)
		}
	}

	return nil
}

// requireTriggerValues refuses "changes to" values that are not options of
// the field, for a status or a single select, people for a person field, or
// records the owner sees of the table it links to. A typed field takes any
// value.
func (a *App) requireTriggerValues(ctx context.Context, owner model.User, workspaceID, tableID string, h model.WorkspaceHeaders, to []string) *model.AppError {
	invalid := model.NewAppError("automation.invalid_trigger_value", http.StatusBadRequest)
	failed := model.NewAppError("automation.load_failed", http.StatusInternalServerError)

	if h.HeaderUsage == "status" {
		options, err := a.Store.Workspace.GetStatusOptions(ctx, tableID)
		if err != nil {
			return failed
		}

		for _, id := range to {
			if !slices.ContainsFunc(options, func(o map[string]string) bool { return o["id"] == id }) {
				return invalid
			}
		}

		return nil
	}

	if isUserHeader(h) {
		users, err := a.Store.User.GetByIDs(slices.Compact(slices.Sorted(slices.Values(to))))
		if err != nil {
			return failed
		}

		for _, id := range to {
			if !slices.ContainsFunc(users, func(u model.User) bool { return u.ID == id }) {
				return invalid
			}
		}

		return nil
	}

	if h.LinkedID == "" {
		return nil
	}

	linkedTableID := cmp.Or(h.ParentTableID, h.LinkedID)
	var scope model.SQLFilter
	if h.SingleSelect && h.HeaderType != "link" {
		linkedTableID = h.LinkedID
	} else {
		scope = a.rowScope(owner, workspaceID, linkedTableID)
		alive := "(main.deleted_at IS NULL OR main.deleted_at = 0)"
		if scope.SQL == "" {
			scope.SQL = alive
		} else {
			scope.SQL = "(" + scope.SQL + ") AND " + alive
		}
	}

	tableName, err := a.Store.Workspace.GetTableName(linkedTableID)
	if err != nil {
		return failed
	}

	found, err := a.Store.Workspace.RowsMatching(ctx, tableName, to, scope)
	if err != nil {
		return failed
	}

	for _, id := range to {
		if !found[id] {
			return invalid
		}
	}

	return nil
}

// storedTriggerValues gives the "changes to" values of a checkbox or a date
// as a row stores them, which is what a change is matched against: a box as
// 1 or 0, a day as its midnight UTC. ok is false for a value that is neither.
func storedTriggerValues(h model.WorkspaceHeaders, to []string) (stored []string, ok bool) {
	isDate := strings.EqualFold(h.HeaderType, "DATE")
	if h.HeaderUsage != "bool" && !isDate {
		return to, true
	}

	for _, v := range to {
		v = strings.ToLower(strings.TrimSpace(v))
		switch {
		case h.HeaderUsage == "bool" && (v == "1" || v == "true"):
			stored = append(stored, "1")
		case h.HeaderUsage == "bool" && (v == "0" || v == "false"):
			stored = append(stored, "0")
		case isDate:
			day, err := time.Parse(time.DateOnly, v)
			if err != nil {
				day, err = time.Parse(time.RFC3339, strings.ToUpper(v))
			}

			if err != nil {
				return nil, false
			}

			y, m, d := day.Date()
			stored = append(stored, time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format(time.RFC3339))
		default:
			return nil, false
		}
	}

	return stored, true
}

func conditionFields(conditions model.FilterPayload) []string {
	var fields []string
	for _, f := range conditions.FlatFilters {
		fields = append(fields, f.Field)
	}

	for _, g := range conditions.Groups {
		for _, f := range g.Filters {
			fields = append(fields, f.Field)
		}
	}

	return slices.DeleteFunc(fields, func(f string) bool { return f == "" })
}

// unknownTemplateToken gives the first {{token}} of a template that is
// neither a field of the table nor link, automation or table.
func unknownTemplateToken(template string, known func(string) bool) string {
	for _, m := range automationTokenRe.FindAllStringSubmatch(template, -1) {
		key := m[1]
		switch {
		case key == "link" || key == "automation" || key == "table":
		case strings.HasPrefix(key, "f:"):
			if !known(strings.TrimPrefix(key, "f:")) {
				return key
			}
		default:
			return key
		}
	}

	return ""
}

// automationWarnings gives what is worth a second look before turning
// the automation on: "Row created" with no conditions on a busy table,
// and another automation of the table that does the same.
func (a *App) automationWarnings(ctx context.Context, auto *model.Automation) []model.AutomationWarning {
	var warnings []model.AutomationWarning
	if auto.TriggerType == model.AutomationTriggerRowCreated && len(conditionFields(auto.Conditions)) == 0 {
		since := time.Now().Add(-7 * 24 * time.Hour).Unix()
		n, err := a.Store.Automations.RowsCreatedSince(ctx, auto.ScopeID, since)
		if err == nil && n >= model.AutomationBusyRows {
			warnings = append(warnings, model.AutomationWarning{Code: model.AutomationWarnBusyTable, Count: n})
		}
	}

	others, err := a.Store.Automations.List(ctx, auto.WorkspaceID, auto.ScopeID, nil, 0, automationPageLimit)
	if err != nil {
		return warnings
	}

	same := automationShape(auto)
	for _, other := range others.Items {
		if other.ID != auto.ID && automationShape(&other) == same {
			warnings = append(warnings, model.AutomationWarning{Code: model.AutomationWarnDuplicate, Name: other.Name})
		}
	}

	return warnings
}

// automationShape is what makes two automations do the same: trigger,
// conditions and where they post.
func automationShape(auto *model.Automation) string {
	var trigger any
	_ = json.Unmarshal(auto.TriggerConfig, &trigger)

	var targets []any
	for _, action := range auto.Actions {
		var target map[string]any
		_ = json.Unmarshal(action.Config, &target)
		delete(target, "template")
		targets = append(targets, []any{action.Type, target})
	}

	shape, _ := json.Marshal([]any{auto.TriggerType, trigger, conditionFilters(auto.Conditions), targets})
	return string(shape)
}

func conditionFilters(conditions model.FilterPayload) []any {
	var filters []any
	for _, f := range conditions.FlatFilters {
		filters = append(filters, f)
	}

	for _, g := range conditions.Groups {
		filters = append(filters, g)
	}

	return filters
}

// computedField answers whether a field's value is worked out rather than
// entered; its changes are stored again without an event, so "changes
// to" on it would never fire.
func computedField(h model.WorkspaceHeaders) bool {
	return h.Formula != nil || h.HeaderUsage == "calculations"
}

// automationChannel checks that the owner may post to the channel, which
// must not be a direct message, and gives it.
func (a *App) automationChannel(channelID string, owner model.User) (*model.Channel, *model.AppError) {
	channel, appErr := a.writableChannel(channelID)
	if appErr != nil || channel.Type == model.ChannelTypeDirect {
		return nil, model.NewAppError("automation.invalid_channel", http.StatusBadRequest)
	}

	member, err := a.Store.Channels.IsMember(channelID, owner.ID)
	if err != nil || !member {
		return nil, model.NewAppError("automation.not_channel_member", http.StatusBadRequest)
	}

	return channel, nil
}

func (a *App) automationHeaders(tableID string) ([]model.WorkspaceHeaders, *model.AppError) {
	tableName, err := a.Store.Workspace.GetTableName(tableID)
	if err != nil {
		return nil, model.NewAppError("automation.invalid_table", http.StatusBadRequest)
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, model.NewAppError("automation.invalid_table", http.StatusBadRequest)
	}

	return a.buildTableHeaders(tableID, colTypes, true, true), nil
}

// TestAutomation is a dry run of an automation on one row, as the user
// would own it: whether the row meets its conditions, the message it would
// send and the readers who could not see it. Nothing is sent.
func (a *App) TestAutomation(ctx context.Context, workspaceID string, in model.AutomationTest, user model.User) (*model.AutomationTestResult, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	if ok, err := ratelimit.New(a.Store.Auth, "automation_test", automationTestsPerMinute, time.Minute).Allow(user.ID); err != nil || !ok {
		return nil, model.NewAppError("automation.rate_limited", http.StatusTooManyRequests)
	}

	def := in.Automation
	def.WorkspaceID = workspaceID
	if in.Send && def.ID == "" {
		return nil, model.NewAppError("automation.test_unsaved", http.StatusBadRequest)
	}

	if in.Send {
		saved, appErr := a.loadAutomation(ctx, workspaceID, def.ID, user)
		if appErr != nil {
			return nil, appErr
		}

		def = *saved
	}

	if appErr := a.validateAutomation(ctx, &def, user); appErr != nil {
		return nil, appErr
	}

	tableName, err := a.Store.Workspace.GetTableName(def.ScopeID)
	if err != nil {
		return nil, model.NewAppError("automation.invalid_table", http.StatusBadRequest)
	}

	row, err := a.Store.Workspace.GetTableRowByID(tableName, in.RowID)
	if err != nil || row == nil {
		return nil, model.NewAppError("automation.invalid_row", http.StatusBadRequest)
	}

	fields := usedFields(&def, def.Actions[0])
	if len(a.automationBlocked(ctx, workspaceID, def.ScopeID, tableName, []string{in.RowID}, fields, []model.User{user})) > 0 {
		return nil, model.NewAppError("automation.test_row_hidden", http.StatusForbidden)
	}

	met, err := a.automationConditions(ctx, &def, user, tableName, []string{in.RowID})
	if err != nil {
		tlog.Errorw("Failed to test an automation's conditions", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("automation.test_failed", http.StatusInternalServerError)
	}

	result := &model.AutomationTestResult{ConditionsMet: len(met) > 0, Blocked: []string{}}
	deliveries, err := a.prepareAutomationAction(ctx, &def, user, def.Actions[0], []string{in.RowID})
	var skip errAutomationSkip
	var stop errAutomationStop
	switch {
	case errors.As(err, &skip):
		result.Error = skip.reason
		return result, nil
	case errors.As(err, &stop):
		result.Error = stop.reason
		return result, nil
	case err != nil:
		tlog.Errorw("Failed to test an automation's message", "workspace_id", workspaceID, "error", err)
		return nil, model.NewAppError("automation.test_failed", http.StatusInternalServerError)
	}

	sending := slices.DeleteFunc(deliveries, func(d automationDelivery) bool { return d.skip != "" })
	if len(sending) == 0 {
		result.Error = "no_receivers"
		return result, nil
	}

	result.Message = sending[0].message
	checked, blocked := map[string]bool{}, map[string]bool{}
	for _, d := range sending {
		for _, u := range d.readers {
			checked[u.ID] = true
		}

		for _, b := range d.blocked {
			u := b.user
			if !blocked[u.ID] {
				blocked[u.ID] = true
				result.Blocked = append(result.Blocked, strings.TrimSpace(u.Name+" "+u.LastName))
			}
		}
	}

	result.MembersChecked = len(checked)
	if !in.Send || len(result.Blocked) > 0 {
		return result, nil
	}

	return a.sendAutomationTest(ctx, &def, user, sending, in.RowID, result)
}

// sendAutomationTest sends a saved automation's messages once, as the
// user testing it, so no one posts in the owner's name, and marked as a
// test. It counts toward the rate limits and is kept in the history as a
// test.
func (a *App) sendAutomationTest(ctx context.Context, def *model.Automation, user model.User, deliveries []automationDelivery, rowID string,
	result *model.AutomationTestResult) (*model.AutomationTestResult, *model.AppError) {
	saved, appErr := a.loadAutomation(ctx, def.WorkspaceID, def.ID, user)
	if appErr != nil {
		return nil, appErr
	}

	if !a.allowAutomation(saved) {
		return nil, model.NewAppError("automation.rate_limited", http.StatusTooManyRequests)
	}

	now := time.Now().Unix()
	step := model.AutomationStep{
		Type: def.Actions[0].Type, Status: model.AutomationRunDone, DoneAt: now,
		TableID: saved.ScopeID, Fields: usedFields(saved, saved.Actions[0]),
	}

	var names []string
	for _, d := range deliveries {
		channel := d.channel
		if d.to != nil {
			dm, err := a.directChannel(user, *d.to)
			if err != nil {
				tlog.Errorw("Failed to open a direct message for an automation test", "automation_id", saved.ID, "error", err)
				return nil, model.NewAppError("automation.test_failed", http.StatusInternalServerError)
			}

			channel = dm
		}

		message := i18n.T(a.emailLocale(user.ID), "automation.test_prefix") + " " + d.message
		created, appErr := a.CreateAutomationPost(ctx, user, channel, message, model.NewID())
		if appErr != nil {
			return nil, appErr
		}

		step.Output = cmp.Or(step.Output, created.Message)
		result.ChannelID = cmp.Or(result.ChannelID, created.ChannelID)
		if d.to == nil {
			step.PostID, step.ChannelID = created.ID, created.ChannelID
			names = append(names, cmp.Or(channel.DisplayName, channel.Name))
			continue
		}

		step.Receivers = append(step.Receivers, model.AutomationReceiver{
			UserID: d.to.ID, Status: model.AutomationRunDone, PostID: created.ID, ChannelID: created.ChannelID,
		})
		names = append(names, strings.TrimSpace(d.to.Name+" "+d.to.LastName))
	}

	run := model.AutomationRun{
		ID: model.NewID(), AutomationID: saved.ID, WorkspaceID: saved.WorkspaceID, AutomationVersion: saved.Version,
		EventID: "t:" + model.NewID(), RowID: rowID, RowIDs: []string{rowID}, RowsCount: 1, Status: model.AutomationRunTest,
		Steps: []model.AutomationStep{step}, CreatedAt: now, FinishedAt: now,
	}

	if err := a.Store.Automations.AddRun(ctx, run); err != nil {
		tlog.Warnw("Failed to record an automation test", "automation_id", saved.ID, "error", err)
	}

	result.Sent = true
	result.Message = step.Output
	result.ChannelName = strings.Join(names, ", ")
	a.recordAutomation(ctx, saved, model.AutomationDidTest, user.ID, map[string]string{"channel": result.ChannelName})

	return result, nil
}
