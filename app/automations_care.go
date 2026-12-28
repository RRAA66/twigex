// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/twigex/twigex/internal/ratelimit"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

// automationFaultFor is how long a fault one health check found waits for
// the next check, which runs each minute on any one server, to find it too.
const automationFaultFor = 150 * time.Second

// recordAutomation keeps an entry of the automation's Changes log; by is
// empty for what the system did.
func (a *App) recordAutomation(ctx context.Context, auto *model.Automation, action, by string, details map[string]string) {
	if details == nil {
		details = map[string]string{}
	}

	if _, named := details["name"]; !named {
		details["name"] = auto.Name
	}

	if err := a.Store.Automations.AddActivity(ctx, auto.WorkspaceID, auto.ID, action, by, details); err != nil {
		tlog.Warnw("Failed to log an automation change", "automation_id", auto.ID, "action", action, "error", err)
	}
}

// turnOffAutomation pauses an automation that is on because something it
// needs broke, logs why, and tells its owner and those who manage the
// workspace's automations, once.
func (a *App) turnOffAutomation(ctx context.Context, auto *model.Automation, reason string) {
	paused, err := a.Store.Automations.PauseIfOn(ctx, auto.ID, reason)
	if err != nil {
		tlog.Errorw("Failed to turn off an automation", "automation_id", auto.ID, "error", err)
		return
	}

	if !paused {
		return
	}

	tlog.Infow("Turned off an automation", "automation_id", auto.ID, "reason", reason)
	a.recordAutomation(ctx, auto, model.AutomationDidTurnOff, "", map[string]string{"reason": reason})
	a.alertAutomation(ctx, auto, model.AutomationAlertTurnedOff, reason)
}

// turnOffTableAutomations turns off the automations of a deleted table,
// which can never run again.
func (a *App) turnOffTableAutomations(ctx context.Context, tableID string) {
	if a.Store.Automations == nil {
		return
	}

	list, err := a.Store.Automations.ActiveForTable(ctx, tableID)
	if err != nil {
		tlog.Warnw("Failed to list the automations of a deleted table", "table_id", tableID, "error", err)
		return
	}

	for i := range list {
		a.turnOffAutomation(ctx, &list[i], model.AutomationReasonTableGone)
	}
}

// automationAlertLimits is how often an automation's owner hears of its
// runs, per kind of alert: the counter's scope and its window.
var automationAlertLimits = map[string]struct {
	scope string
	every time.Duration
}{
	model.AutomationAlertFailed:  {"automation_alert", time.Hour},
	model.AutomationAlertSkipped: {"automation_skip_alert", 24 * time.Hour},
}

// alertAutomation notifies about an automation: a failed run its owner,
// at most once an hour per automation; runs skipped as someone may not see
// what they show its owner, at most once a day; one turned off its owner
// and every member who may manage automations.
func (a *App) alertAutomation(ctx context.Context, auto *model.Automation, kind, detail string) {
	owner, err := a.Store.User.Get(auto.OwnerID)
	if err != nil {
		owner = nil
	}

	var to []model.User
	if owner != nil {
		to = append(to, *owner)
	}

	if limit, limited := automationAlertLimits[kind]; limited {
		ok, err := ratelimit.New(a.Store.Auth, limit.scope, 1, limit.every).Allow(auto.ID)
		if err == nil && !ok {
			return
		}
	} else {
		for _, u := range a.automationManagers(auto.WorkspaceID) {
			if !slices.ContainsFunc(to, func(x model.User) bool { return x.ID == u.ID }) {
				to = append(to, u)
			}
		}
	}

	data := map[string]any{
		"app":              model.AppProjects,
		"workspace_id":     auto.WorkspaceID,
		"notificationType": model.NOTIFICATION_AUTOMATION_ALERT,
		"automationID":     auto.ID,
		"automationName":   auto.Name,
		"kind":             kind,
		"detail":           detail,
	}

	for _, user := range to {
		sender := user
		if owner != nil {
			sender = *owner
		}

		m, err := a.Store.Notifications.Create(sender, user.ID, model.AppProjects, model.NOTIFICATION_AUTOMATION_ALERT, auto.WorkspaceID, data)
		if err != nil {
			tlog.Warnw("Failed to create an automation alert", "automation_id", auto.ID, "user_id", user.ID, "error", err)
			continue
		}

		event := model.WebsocketEvent{
			Event: model.NOTIFICATION_AUTOMATION_ALERT,
			App:   model.AppProjects,
			Data:  projectNotificationPayload(data, m.ToMap()),
		}

		if err := a.sendPushNotifications(user, event); err != nil {
			tlog.Warnw("Failed to send an automation alert", "automation_id", auto.ID, "user_id", user.ID, "error", err)
		}
	}
}

// automationManagers gives the workspace's members who may manage its
// automations.
func (a *App) automationManagers(workspaceID string) []model.User {
	members, err := a.Store.Workspace.GetMembers(workspaceID)
	if err != nil {
		tlog.Warnw("Failed to list workspace members for an automation alert", "workspace_id", workspaceID, "error", err)
		return nil
	}

	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.UserID)
	}

	users, err := a.Store.User.GetByIDs(ids)
	if err != nil {
		tlog.Warnw("Failed to load workspace members for an automation alert", "workspace_id", workspaceID, "error", err)
		return nil
	}

	return slices.DeleteFunc(users, func(u model.User) bool {
		return a.canManageAutomations(u, workspaceID) != nil
	})
}

// checkAutomations turns off every automation that is on but could no
// longer run: its owner lost access, or its table, a field it uses or its
// channel is gone. A fault must be found twice in a row, but a deleted
// table, which TableAlive tells from a failed read, once.
func (a *App) checkAutomations(ctx context.Context) {
	list, err := a.Store.Automations.ListOn(ctx)
	if err != nil {
		tlog.Errorw("Failed to list the automations that are on", "error", err)
		return
	}

	for i := range list {
		auto := &list[i]
		reason := a.automationFault(ctx, auto)

		key := "automation_fault:" + auto.ID
		if reason == "" {
			_ = a.Store.Auth.Delete(key)
			continue
		}

		if reason == model.AutomationReasonTableGone {
			a.turnOffAutomation(ctx, auto, reason)
			continue
		}

		seen, err := a.Store.Auth.Incr(key, automationFaultFor)
		if err != nil {
			tlog.Errorw("Failed to count an automation's fault", "automation_id", auto.ID, "error", err)
			continue
		}

		if seen >= 2 {
			_ = a.Store.Auth.Delete(key)
			a.turnOffAutomation(ctx, auto, reason)
		}
	}
}

// automationFault names what keeps an automation from running, or is
// empty when nothing does, or when the check itself failed.
func (a *App) automationFault(ctx context.Context, auto *model.Automation) string {
	owner, err := a.Store.User.Get(auto.OwnerID)
	if err != nil {
		return ""
	}

	if owner == nil || owner.DeactivatedAt != 0 || a.canManageAutomations(*owner, auto.WorkspaceID) != nil {
		return model.AutomationReasonOwnerLostAccess
	}

	alive, err := a.Store.Automations.TableAlive(ctx, auto.WorkspaceID, auto.ScopeID)
	if err != nil {
		return ""
	}

	if !alive {
		return model.AutomationReasonTableGone
	}

	check := *auto
	appErr := a.validateAutomation(ctx, &check, *owner)
	if appErr == nil {
		return ""
	}

	switch appErr.ID {
	case "automation.invalid_trigger", "automation.deleted_field", "automation.unknown_field", "automation.invalid_person_field":
		return model.AutomationReasonFieldGone
	case "automation.invalid_channel":
		return model.AutomationReasonChannelGone
	case "automation.not_channel_member":
		return model.AutomationReasonNotMember
	case "automation.public_channel_fields":
		return model.AutomationReasonChannelPublic
	case "automation.field_hidden", "automation.table_hidden":
		return model.AutomationReasonOwnerLostAccess
	}

	return ""
}

// runReason is the code a run's history and alerts give for its error,
// which the UI words: the reason a run was skipped or stopped, and
// "failed" for any other error, whose text is only logged.
func runReason(err error) string {
	var skip errAutomationSkip
	var stop errAutomationStop
	switch {
	case errors.As(err, &skip):
		return skip.reason
	case errors.As(err, &stop):
		return stop.reason
	}

	return "failed"
}

func (a *App) ListAutomationActivity(ctx context.Context, workspaceID, id string, offset, limit int, user model.User) (*model.AutomationActivityList, *model.AppError) {
	if appErr := a.canManageAutomations(user, workspaceID); appErr != nil {
		return nil, appErr
	}

	if _, appErr := a.loadAutomation(ctx, workspaceID, id, user); appErr != nil {
		return nil, appErr
	}

	offset, limit = pageBounds(offset, limit)
	list, err := a.Store.Automations.ListActivity(ctx, workspaceID, id, offset, limit)
	if err != nil {
		tlog.Errorw("Failed to list an automation's changes", "automation_id", id, "error", err)
		return nil, model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	return list, nil
}
