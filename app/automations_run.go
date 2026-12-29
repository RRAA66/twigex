// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/twigex/twigex/interfaces"
	"github.com/twigex/twigex/internal/i18n"
	"github.com/twigex/twigex/internal/ratelimit"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

const (
	automationWorkers = 4
	automationTick    = time.Second
	automationStale   = 5 * time.Minute
	// automationWaitLimit is how long a run may wait for the rate limits
	// before it is skipped rather than queued again.
	automationWaitLimit = time.Hour
)

var automationBackoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

// errAutomationSkip ends a run as skipped: nothing is wrong with it, but
// it must not act, as when a channel member could not see the row.
type errAutomationSkip struct{ reason string }

func (e errAutomationSkip) Error() string { return e.reason }

// errAutomationRunLost ends a run's work at once: another server queued it
// again and holds it now.
var errAutomationRunLost = errors.New("the run was queued again")

// errAutomationStop ends a run as failed without a retry, as no later
// attempt could go through. Turning its automation off is left to the
// health check, which must find the fault twice.
type errAutomationStop struct{ reason string }

func (e errAutomationStop) Error() string { return e.reason }

// errAutomationWhy is a run's skip or stop with who and what caused it, kept
// in the run history.
type errAutomationWhy struct {
	error
	why []model.AutomationReason
}

func (e errAutomationWhy) Unwrap() error { return e.error }

func reasonsOf(err error) []model.AutomationReason {
	var w errAutomationWhy
	if errors.As(err, &w) {
		return w.why
	}

	return nil
}

func (a *App) automationsOn() bool {
	return a.Store.Automations != nil && *a.ConfigStore.Config.FeatureFlags.Automations
}

// startAutomations runs a dispatcher, which turns events into runs, and a
// pool of workers, which do the runs, until ctx ends. Every server runs
// them; each event and run is claimed by one.
func (a *App) startAutomations(ctx context.Context) {
	if !a.automationsOn() {
		return
	}

	by, _ := os.Hostname()
	by = fmt.Sprintf("%s-%d", by, os.Getpid())

	requeue := func() {
		if err := a.Store.Automations.Requeue(ctx, time.Now().Add(-automationStale).Unix()); err != nil {
			tlog.Errorw("Failed to queue again the automation work a stopped server left", "error", err)
		}
	}

	requeue()
	go a.everyTick(ctx, func() {
		for ctx.Err() == nil {
			event, err := a.Store.Automations.ClaimEvent(ctx, by)
			if err != nil {
				tlog.Errorw("Failed to claim an automation event", "error", err)
				return
			}

			if event == nil {
				return
			}

			if err := a.dispatchAutomationEvent(ctx, event); err != nil {
				tlog.Errorw("Failed to dispatch an automation event", "event_id", event.ID, "error", err)
			}
		}
	})

	for range automationWorkers {
		go a.everyTick(ctx, func() {
			for ctx.Err() == nil {
				run, err := a.Store.Automations.ClaimRun(ctx, time.Now().Unix())
				if err != nil {
					tlog.Errorw("Failed to claim an automation run", "error", err)
					return
				}

				if run == nil {
					return
				}

				a.executeAutomationRun(ctx, run)
			}
		})
	}

	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				requeue()
				if ok, err := ratelimit.New(a.Store.Auth, "automation_health", 1, 50*time.Second).Allow("all"); err == nil && ok {
					a.checkAutomations(ctx)
				}
			}
		}
	}()
}

// releaseAutomationBatch lets the events of a user action's saves go as
// one, even when the action failed half way or its request ended.
func (a *App) releaseAutomationBatch(ctx context.Context, batchID string) {
	if !a.automationsOn() {
		return
	}

	if err := a.Store.Automations.ReleaseBatch(context.WithoutCancel(ctx), batchID); err != nil {
		tlog.Errorw("Failed to release a batch of automation events", "batch_id", batchID, "error", err)
	}
}

func (a *App) everyTick(ctx context.Context, work func()) {
	ticker := time.NewTicker(automationTick)
	defer ticker.Stop()

	for {
		work()

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// dispatchAutomationEvent finds the automations of the event's table that
// it fires and whose conditions its rows meet, and queues their runs: one
// per row, or one summary run above model.AutomationBatchAbove rows.
func (a *App) dispatchAutomationEvent(ctx context.Context, event *model.AutomationEvent) error {
	automations, err := a.Store.Automations.ActiveForTable(ctx, event.TableID)
	if err != nil {
		return err
	}

	alive, err := a.Store.Automations.TableAlive(ctx, event.WorkspaceID, event.TableID)
	if err != nil {
		return err
	}

	if !alive {
		for i := range automations {
			a.turnOffAutomation(ctx, &automations[i], model.AutomationReasonTableGone)
		}

		return a.Store.Automations.FinishEvent(ctx, event.ID, nil)
	}

	tableName, err := a.Store.Workspace.GetTableName(event.TableID)
	if err != nil {
		return err
	}

	chain, err := a.automationChain(ctx, event)
	if err != nil {
		return err
	}

	now := time.Now().Unix()
	var runs []model.AutomationRun
	for i := range automations {
		auto := &automations[i]
		run := model.AutomationRun{
			AutomationID: auto.ID, WorkspaceID: auto.WorkspaceID, AutomationVersion: auto.Version,
			EventID: event.ID, Depth: event.Depth, Status: model.AutomationRunQueued, NextAt: now, CreatedAt: now,
		}

		if event.Depth >= model.AutomationMaxDepth || chain[auto.ID] {
			run.ID, run.RowID, run.RowIDs, run.RowsCount = model.NewID(), model.AutomationBatchRowID, event.RowIDs, len(event.RowIDs)
			run.Status, run.Error, run.FinishedAt = model.AutomationRunSkipped, "loop_guard", now
			runs = append(runs, run)
			continue
		}

		ids := automationMatch(auto, event)
		if len(ids) == 0 {
			continue
		}

		owner, err := a.Store.User.Get(auto.OwnerID)
		if err != nil || owner == nil {
			continue
		}

		ids, err = a.automationConditions(ctx, auto, *owner, tableName, ids)
		var skip errAutomationSkip
		if errors.As(err, &skip) {
			run.ID, run.RowID, run.RowIDs, run.RowsCount = model.NewID(), model.AutomationBatchRowID, event.RowIDs, len(event.RowIDs)
			run.Status, run.Error, run.FinishedAt = model.AutomationRunSkipped, skip.reason, now
			run.Steps = []model.AutomationStep{{
				Type: auto.Actions[0].Type, Status: model.AutomationRunSkipped, Error: skip.reason, TableID: auto.ScopeID, Reasons: reasonsOf(err),
			}}
			runs = append(runs, run)
			a.alertAutomation(ctx, auto, model.AutomationAlertSkipped, skip.reason)
			continue
		}

		if err != nil {
			tlog.Warnw("Failed to check an automation's conditions", "automation_id", auto.ID, "event_id", event.ID, "error", err)
			run.ID, run.RowID, run.RowIDs, run.RowsCount = model.NewID(), model.AutomationBatchRowID, event.RowIDs, len(event.RowIDs)
			run.Status, run.Error, run.FinishedAt = model.AutomationRunFailed, "conditions_failed", now
			runs = append(runs, run)
			continue
		}

		queued, err := a.Store.Automations.CountQueued(ctx, auto.ID, model.AutomationMaxQueued)
		if err != nil {
			return err
		}

		if queued >= model.AutomationMaxQueued {
			run.ID, run.RowID, run.RowIDs, run.RowsCount = model.NewID(), model.AutomationBatchRowID, ids, len(ids)
			run.Status, run.Error, run.FinishedAt = model.AutomationRunSkipped, "backlog", now
			runs = append(runs, run)
			continue
		}

		if len(ids) > model.AutomationBatchAbove {
			run.ID, run.RowID, run.RowIDs, run.RowsCount = model.NewID(), model.AutomationBatchRowID, ids, len(ids)
			runs = append(runs, run)
			continue
		}

		for _, id := range ids {
			run.ID, run.RowID, run.RowIDs, run.RowsCount = model.NewID(), id, []string{id}, 1
			runs = append(runs, run)
		}
	}

	return a.Store.Automations.FinishEvent(ctx, event.ID, runs)
}

// automationChain gives the automations whose runs led to the event.
func (a *App) automationChain(ctx context.Context, event *model.AutomationEvent) (map[string]bool, error) {
	chain := map[string]bool{}
	origin := event.OriginRunID
	for range model.AutomationMaxDepth + 1 {
		if origin == "" {
			break
		}

		run, err := a.Store.Automations.GetRun(ctx, origin)
		if err != nil || run == nil {
			return chain, err
		}

		chain[run.AutomationID] = true
		before, err := a.Store.Automations.GetEvent(ctx, run.EventID)
		if err != nil || before == nil {
			return chain, err
		}

		origin = before.OriginRunID
	}

	return chain, nil
}

// automationMatch gives the event's rows that fire the automation's
// trigger. "Field changes to" fires only on a row whose field was not one
// of the values before the save and is one after it; a link field is one
// when it links one of them.
func automationMatch(auto *model.Automation, event *model.AutomationEvent) []string {
	switch auto.TriggerType {
	case model.AutomationTriggerRowCreated:
		if event.Kind == model.AutomationEventRowCreated {
			return event.RowIDs
		}
	case model.AutomationTriggerFieldChanged:
		var cfg model.AutomationFieldChange
		if event.Kind != model.AutomationEventRowUpdated || json.Unmarshal(auto.TriggerConfig, &cfg) != nil {
			return nil
		}

		is := func(v any) bool {
			switch v := v.(type) {
			case nil:
				return false
			case []any:
				return slices.ContainsFunc(v, func(x any) bool { return slices.Contains(cfg.To, fmt.Sprint(x)) })
			default:
				return slices.Contains(cfg.To, fmt.Sprint(v))
			}
		}

		var ids []string
		for _, id := range event.RowIDs {
			change, changed := event.Changes[id][cfg.Field]
			if changed && !is(change.Old) && is(change.New) {
				ids = append(ids, id)
			}
		}

		return ids
	}

	return nil
}

// automationConditions gives the rows of ids that meet the automation's
// conditions as the owner would filter them now. A condition on a field
// hidden from the owner fails them all, as leaving it out would let more
// rows through.
func (a *App) automationConditions(ctx context.Context, auto *model.Automation, owner model.User, tableName string, ids []string) ([]string, error) {
	hidden := a.hiddenFieldsFor(owner, auto.WorkspaceID, auto.ScopeID)
	fields := conditionFields(auto.Conditions)
	if at := slices.IndexFunc(fields, func(f string) bool { return hidden[f] }); at >= 0 {
		why := model.AutomationReason{Code: model.AutomationWhyField, UserID: owner.ID, Field: fields[at]}
		return nil, errAutomationWhy{errAutomationSkip{"field_hidden"}, []model.AutomationReason{why}}
	}

	filter, err := a.taskFilterSQL(ctx, auto.WorkspaceID, auto.ScopeID, tableName, withoutHiddenFilters(auto.Conditions, hidden), owner)
	if err != nil || filter.SQL == "" {
		return ids, err
	}

	var met []string
	for chunk := range slices.Chunk(ids, model.AutomationEventMaxRows) {
		matching, err := a.Store.Workspace.RowsMatching(ctx, tableName, chunk, filter)
		if err != nil {
			return nil, err
		}

		for _, id := range chunk {
			if matching[id] {
				met = append(met, id)
			}
		}
	}

	return met, nil
}

// allowAutomation counts a post of the automation toward its own and its
// workspace's rate limits and answers whether it may go. When the limits
// cannot be counted it may not.
func (a *App) allowAutomation(auto *model.Automation) bool {
	ok, err := ratelimit.New(a.Store.Auth, "automation_run", 60, time.Minute).Allow(auto.ID)
	if err == nil && ok {
		ok, err = ratelimit.New(a.Store.Auth, "automation_workspace", 600, time.Minute).Allow(auto.WorkspaceID)
	}

	if err != nil {
		tlog.Warnw("Failed to count an automation toward its rate limits", "automation_id", auto.ID, "error", err)
	}

	return err == nil && ok
}

// executeAutomationRun does a run's actions in order, from the first one
// not done yet, and records how it went.
func (a *App) executeAutomationRun(ctx context.Context, run *model.AutomationRun) {
	auto, err := a.Store.Automations.Get(ctx, run.WorkspaceID, run.AutomationID)
	if err == nil && auto != nil && auto.State == model.AutomationStateOn {
		limited := !a.allowAutomation(auto)
		if limited && time.Since(time.Unix(run.CreatedAt, 0)) > automationWaitLimit {
			run.Status, run.Error, run.FinishedAt = model.AutomationRunSkipped, "rate_limited", time.Now().Unix()
			a.saveAutomationRun(ctx, run)
			return
		}

		if limited {
			run.Status, run.Attempt, run.NextAt = model.AutomationRunQueued, run.Attempt-1, time.Now().Add(15*time.Second).Unix()
			a.saveAutomationRun(ctx, run)
			return
		}
	}

	switch {
	case err != nil:
		err = fmt.Errorf("load automation: %w", err)
	case auto == nil || auto.State != model.AutomationStateOn:
		err = errAutomationSkip{"not_on"}
	default:
		err = a.runAutomationActions(model.WithAutomationOrigin(ctx, model.AutomationOrigin{RunID: run.ID, Depth: run.Depth + 1}), auto, run)
	}

	if errors.Is(err, errAutomationRunLost) {
		return
	}

	// Only a run that failed and was retried by hand has finished before;
	// it gets the one attempt it was retried for.
	retried := run.FinishedAt != 0
	now := time.Now().Unix()
	var stop errAutomationStop
	var skip errAutomationSkip
	switch {
	case err == nil:
		run.Status, run.Error, run.FinishedAt = model.AutomationRunDone, "", now
	case errors.As(err, &skip):
		run.Status, run.Error, run.FinishedAt = model.AutomationRunSkipped, skip.reason, now
		tlog.Infow("Skipped an automation run", "automation_id", run.AutomationID, "run_id", run.ID, "reason", skip.reason)
	case !errors.As(err, &stop) && !retried && run.Attempt <= len(automationBackoff):
		tlog.Warnw("Failed an automation run's attempt", "automation_id", run.AutomationID, "run_id", run.ID, "attempt", run.Attempt, "error", err)
		run.Status, run.Error = model.AutomationRunQueued, runReason(err)
		run.NextAt = time.Now().Add(automationBackoff[run.Attempt-1]).Unix()
	default:
		tlog.Warnw("Failed an automation run", "automation_id", run.AutomationID, "run_id", run.ID, "error", err)
		run.Status, run.Error, run.FinishedAt = model.AutomationRunFailed, runReason(err), now
	}

	a.saveAutomationRun(ctx, run)
	if auto != nil && skippedUnseen(run) {
		a.alertAutomation(ctx, auto, model.AutomationAlertSkipped, run.Error)
	}

	if auto == nil || (run.Status != model.AutomationRunDone && run.Status != model.AutomationRunFailed) {
		return
	}

	failures, countErr := a.Store.Automations.CountFailure(ctx, auto.ID, run.Status == model.AutomationRunFailed)
	if countErr != nil {
		tlog.Errorw("Failed to count an automation's failures", "automation_id", auto.ID, "error", countErr)
		return
	}

	if failures >= model.AutomationPauseFailures {
		a.turnOffAutomation(ctx, auto, model.AutomationReasonFailures)
		return
	}

	if run.Status == model.AutomationRunFailed {
		a.alertAutomation(ctx, auto, model.AutomationAlertFailed, runReason(err))
	}
}

// skippedUnseen is whether someone did not get a run's message because they
// may not see its row or a field it shows. Such a skip is not a failure,
// but its owner should hear of it.
func skippedUnseen(run *model.AutomationRun) bool {
	code, _, _ := strings.Cut(run.Error, ":")
	if run.Status == model.AutomationRunSkipped && (code == "members_blocked" || code == "field_hidden") {
		return true
	}

	for _, step := range run.Steps {
		for _, r := range step.Receivers {
			if r.Status == model.AutomationRunSkipped && (r.Error == "cannot_see" || r.Error == "owner_cannot_see") {
				return true
			}
		}
	}

	return false
}

// saveAutomationRun saves a run and, while it runs, renews its claim, so
// it is not queued again under its worker. It answers whether the worker
// still holds the run.
func (a *App) saveAutomationRun(ctx context.Context, run *model.AutomationRun) bool {
	lease := run.StartedAt
	if run.Status == model.AutomationRunRunning {
		run.StartedAt = max(time.Now().Unix(), lease+1)
	}

	held, err := a.Store.Automations.SaveRun(ctx, run, lease)
	if err != nil || !held {
		run.StartedAt = lease
		tlog.Warnw("Failed to save an automation run its worker no longer holds", "run_id", run.ID, "held", held, "error", err)
	}

	return err == nil && held
}

func (a *App) runAutomationActions(ctx context.Context, auto *model.Automation, run *model.AutomationRun) error {
	owner, err := a.Store.User.Get(auto.OwnerID)
	if err != nil {
		return err
	}

	for len(run.Steps) < len(auto.Actions) {
		run.Steps = append(run.Steps, model.AutomationStep{Type: auto.Actions[len(run.Steps)].Type})
	}

	if why := a.ownerLostAccess(auto, owner); why != nil {
		err := errAutomationWhy{errAutomationStop{"owner_lost_access"}, []model.AutomationReason{*why}}
		pending := func(s model.AutomationStep) bool { return s.Status != model.AutomationRunDone }
		if at := slices.IndexFunc(run.Steps, pending); at >= 0 {
			markStep(&run.Steps[at], err)
		}

		return err
	}

	for i, action := range auto.Actions {
		if run.Steps[i].Status == model.AutomationRunDone {
			continue
		}

		if err := a.takeAutomationAction(ctx, auto, *owner, action, run, &run.Steps[i]); err != nil {
			if errors.Is(err, errAutomationRunLost) {
				return err
			}

			markStep(&run.Steps[i], err)
			return err
		}

		if !a.saveAutomationRun(ctx, run) {
			return errAutomationRunLost
		}
	}

	return nil
}

// markStep records on a step the error that ended it, with who and what
// caused it.
func markStep(step *model.AutomationStep, err error) {
	step.Status, step.Error, step.Reasons = model.AutomationRunFailed, runReason(err), reasonsOf(err)
	if errors.As(err, new(errAutomationSkip)) {
		step.Status = model.AutomationRunSkipped
	}
}

// ownerLostAccess says why the owner may no longer run the automation, or
// is nil when they may.
func (a *App) ownerLostAccess(auto *model.Automation, owner *model.User) *model.AutomationReason {
	switch {
	case owner == nil:
		return &model.AutomationReason{Code: model.AutomationWhyOwnerGone, UserID: auto.OwnerID}
	case owner.DeactivatedAt != 0:
		return &model.AutomationReason{Code: model.AutomationWhyOwnerInactive, UserID: owner.ID}
	case a.canManageAutomations(*owner, auto.WorkspaceID) == nil:
		return nil
	}

	if member, err := a.Store.Workspace.IsMember(auto.WorkspaceID, owner.ID); err == nil && !member {
		return &model.AutomationReason{Code: model.AutomationWhyOwnerLeft, UserID: owner.ID}
	}

	return &model.AutomationReason{Code: model.AutomationWhyOwnerPermission, UserID: owner.ID, Permission: model.PermissionManageAutomations}
}

// takeAutomationAction sends an action's messages. A message is not sent
// when one of its readers may not see what it shows; when none is sent,
// the action is skipped.
func (a *App) takeAutomationAction(ctx context.Context, auto *model.Automation, owner model.User, action model.AutomationAction,
	run *model.AutomationRun, step *model.AutomationStep) error {
	post, err := a.postedBefore(ctx, step.PostID)
	if err != nil {
		return err
	}

	if post != nil {
		step.Status, step.Error, step.Output, step.ChannelID = model.AutomationRunDone, "", post.Message, post.ChannelID
		step.DoneAt = time.Now().Unix()

		return nil
	}

	deliveries, err := a.prepareAutomationAction(ctx, auto, owner, action, run.RowIDs)
	if err != nil {
		return err
	}

	if len(deliveries) == 0 {
		return errAutomationSkip{"no_receivers"}
	}

	if deliveries[0].to != nil {
		return a.sendToEach(ctx, auto, owner, action, run, step, deliveries)
	}

	d := deliveries[0]
	if n := len(d.blocked); n > 0 {
		var why []model.AutomationReason
		for _, b := range d.blocked[:min(n, model.AutomationMaxReasons)] {
			b.reason.ChannelID = d.channel.ID
			why = append(why, b.reason)
		}

		return errAutomationWhy{errAutomationSkip{fmt.Sprintf("members_blocked:%d", n)}, why}
	}

	step.Status, step.PostID = model.AutomationRunRunning, cmp.Or(step.PostID, model.NewID())
	if !a.saveAutomationRun(ctx, run) {
		return errAutomationRunLost
	}

	created, err := a.sendAutomationMessage(ctx, owner, d.channel, d.message, step.PostID)
	if err != nil {
		return err
	}

	*step = model.AutomationStep{
		Type: action.Type, Status: model.AutomationRunDone, Output: created.Message, DoneAt: time.Now().Unix(),
		PostID: created.ID, ChannelID: created.ChannelID, TableID: auto.ScopeID, Fields: usedFields(auto, action),
	}

	return nil
}

// sendToEach sends each person their own message, recording how it went
// for each, so a later attempt sends only to those not done yet.
func (a *App) sendToEach(ctx context.Context, auto *model.Automation, owner model.User, action model.AutomationAction,
	run *model.AutomationRun, step *model.AutomationStep, deliveries []automationDelivery) error {
	step.Type, step.TableID, step.Fields = action.Type, auto.ScopeID, usedFields(auto, action)

	sent := 0
	for _, d := range deliveries {
		at := slices.IndexFunc(step.Receivers, func(r model.AutomationReceiver) bool { return r.UserID == d.to.ID })
		if at < 0 {
			step.Receivers = append(step.Receivers, model.AutomationReceiver{UserID: d.to.ID})
			at = len(step.Receivers) - 1
		}

		if err := a.sendToReceiver(ctx, owner, run, &step.Receivers[at], d); err != nil {
			return err
		}

		if step.Receivers[at].Status == model.AutomationRunDone {
			sent++
			step.Output = cmp.Or(step.Output, d.message)
		}
	}

	if sent == 0 {
		return errAutomationSkip{fmt.Sprintf("receivers_blocked:%d", len(deliveries))}
	}

	step.Status, step.Error, step.DoneAt = model.AutomationRunDone, "", time.Now().Unix()
	return nil
}

func (a *App) sendToReceiver(ctx context.Context, owner model.User, run *model.AutomationRun, rec *model.AutomationReceiver, d automationDelivery) error {
	if rec.Status == model.AutomationRunDone {
		return nil
	}

	post, err := a.postedBefore(ctx, rec.PostID)
	if err != nil {
		return err
	}

	if post != nil {
		rec.Status, rec.Error, rec.ChannelID, rec.Reason = model.AutomationRunDone, "", post.ChannelID, nil
		return nil
	}

	if reason, why := receiverSkip(d); reason != "" {
		rec.Status, rec.Error, rec.Reason = model.AutomationRunSkipped, reason, why
		return nil
	}

	channel, err := a.directChannel(owner, *d.to)
	if err != nil {
		return err
	}

	rec.Status, rec.Error, rec.PostID, rec.ChannelID = model.AutomationRunRunning, "", cmp.Or(rec.PostID, model.NewID()), channel.ID
	rec.Reason = nil
	if !a.saveAutomationRun(ctx, run) {
		return errAutomationRunLost
	}

	_, err = a.sendAutomationMessage(ctx, owner, channel, d.message, rec.PostID)
	if errors.As(err, new(errAutomationStop)) {
		rec.Status, rec.Error = model.AutomationRunFailed, runReason(err)
		return nil
	}

	if err != nil {
		return err
	}

	rec.Status = model.AutomationRunDone
	return nil
}

// receiverSkip says why a person's own message is not sent to them, if it
// is not, and who and what kept it from them.
func receiverSkip(d automationDelivery) (string, *model.AutomationReason) {
	if d.skip != "" {
		return d.skip, nil
	}

	for _, b := range d.blocked {
		if b.user.ID == d.to.ID {
			return "cannot_see", &b.reason
		}
	}

	if len(d.blocked) > 0 {
		return "owner_cannot_see", &d.blocked[0].reason
	}

	return "", nil
}

// directChannel gives the owner's direct message channel with a person,
// made as chat makes it when there is none yet.
func (a *App) directChannel(owner, to model.User) (*model.Channel, error) {
	channel, err := a.Store.Channels.GetDirectMessage(owner.ID, to.ID)
	if err != nil || (channel != nil && channel.ID != "") {
		return channel, err
	}

	created, appErr := a.CreateChannel(owner, "", "direct", "", to.ID)
	if appErr != nil {
		return nil, errors.New(appErr.ID)
	}

	return created, nil
}

// postedBefore gives the post an earlier attempt made and stopped before it
// could record; a post's id is kept before it is made.
func (a *App) postedBefore(ctx context.Context, postID string) (*model.Post, error) {
	if postID == "" {
		return nil, nil
	}

	posts, err := a.Store.Posts.GetByIDs(ctx, []string{postID})
	if err != nil || len(posts) == 0 {
		return nil, err
	}

	return &posts[0], nil
}

// sendAutomationMessage posts a run's message; a refusal no later attempt
// could get past stops the run.
func (a *App) sendAutomationMessage(ctx context.Context, owner model.User, channel *model.Channel, message, postID string) (*model.Post, error) {
	created, appErr := a.CreateAutomationPost(ctx, owner, channel, message, postID)
	if appErr != nil {
		if appErr.Status < http.StatusInternalServerError {
			return nil, errAutomationStop{"post_failed"}
		}

		return nil, errors.New(appErr.ID)
	}

	return created, nil
}

// automationBlock is a reader kept from a message, and why.
type automationBlock struct {
	user   model.User
	reason model.AutomationReason
}

func blockOf(user model.User, code, field string) automationBlock {
	return automationBlock{user: user, reason: model.AutomationReason{Code: code, UserID: user.ID, Field: field}}
}

// automationBlocked gives the users who may not see one of the rows, or
// one of the fields, as the grid would show them, and why; a user who is
// not in the workspace sees none. A rollup or lookup among the fields, or one a
// calculation among them reads, is worked out over every row it reads, so
// a user whose row rules limit those rows sees another value and is
// blocked too. Members are read in bulk and each distinct row scope once,
// so a big channel costs a few statements.
func (a *App) automationBlocked(ctx context.Context, workspaceID, tableID, tableName string, rowIDs, fields []string, users []model.User) []automationBlock {
	rollups := a.usedRollups(ctx, tableID, fields)
	ids := make([]string, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}

	memberIDs, err := a.Store.Workspace.GetMemberUserIDs(ctx, workspaceID, ids)
	if err != nil {
		tlog.Errorw("Failed to read who is in the workspace for an automation", "workspace_id", workspaceID, "error", err)
		blocked := make([]automationBlock, 0, len(users))
		for _, user := range users {
			blocked = append(blocked, blockOf(user, model.AutomationWhyNotInWorkspace, ""))
		}

		return blocked
	}

	inWorkspace := make(map[string]bool, len(memberIDs))
	for _, id := range memberIDs {
		inWorkspace[id] = true
	}

	var blocked []automationBlock
	var members []model.User
	for _, user := range users {
		if inWorkspace[user.ID] {
			members = append(members, user)
		} else {
			blocked = append(blocked, blockOf(user, model.AutomationWhyNotInWorkspace, ""))
		}
	}

	accessOf := a.membersAccess(ctx, members, workspaceID)
	scopeIndex := map[string]int{}
	var scopes []model.SQLFilter
	scopeOf := map[string]int{}
	for _, user := range members {
		access := accessOf[user.ID]
		if len(access.VisibleTables([]model.WorkspaceTable{{ID: tableID}})) == 0 {
			blocked = append(blocked, blockOf(user, model.AutomationWhyTable, ""))
			continue
		}

		hidden := hiddenOnly(access.RestrictedFields(tableID))
		if at := slices.IndexFunc(fields, func(f string) bool { return hidden[f] }); at >= 0 {
			blocked = append(blocked, blockOf(user, model.AutomationWhyField, fields[at]))
			continue
		}

		if rollup := a.limitedRollup(ctx, access, user.ID, rollups); rollup != "" {
			blocked = append(blocked, blockOf(user, model.AutomationWhyRollup, rollup))
			continue
		}

		scope := a.rowScopeFilter(access, user.ID, tableID)
		if scope.SQL == "" {
			continue
		}

		key := scopeKey(scope)
		i, ok := scopeIndex[key]
		if !ok {
			i = len(scopes)
			scopeIndex[key] = i
			scopes = append(scopes, scope)
		}

		scopeOf[user.ID] = i
	}

	if len(scopes) == 0 {
		return blocked
	}

	visible, err := a.Store.Workspace.RowsMatchingEach(ctx, tableName, rowIDs, scopes)
	for _, user := range members {
		i, scoped := scopeOf[user.ID]
		if !scoped {
			continue
		}

		if err != nil || slices.ContainsFunc(rowIDs, func(id string) bool { return !visible[i][id] }) {
			blocked = append(blocked, blockOf(user, model.AutomationWhyRow, ""))
		}
	}

	return blocked
}

// usedRollups gives the table's rollups and lookups whose value one of the
// fields shows: the field itself or a calculation reading it.
func (a *App) usedRollups(ctx context.Context, tableID string, fields []string) []tableRollup {
	engine := a.tableCalculationsOf(ctx, tableID)
	if engine == nil {
		return nil
	}

	var used []tableRollup
	for _, r := range engine.rollups {
		if slices.ContainsFunc(engine.readers(r.name), func(name string) bool { return slices.Contains(fields, name) }) {
			used = append(used, r)
		}
	}

	return used
}

// limitedRollup gives the first of the rollups one of whose rows the
// user's row rules limit, directly or through the rollups and lookups of
// the table it reads, or "" when there is none.
func (a *App) limitedRollup(ctx context.Context, access interfaces.WorkspaceAccess, userID string, rollups []tableRollup) string {
	viewer := &rollupViewer{userID: userID, load: func() interfaces.WorkspaceAccess { return access }}
	for _, r := range rollups {
		if a.rollupsDiffer(ctx, access, userID, []tableRollup{r}) || a.limitsRollup(ctx, viewer, r) {
			return r.name
		}
	}

	return ""
}

// CreateAutomationPost posts an automation's message to a channel as its
// owner, marked as an automation's.
func (a *App) CreateAutomationPost(ctx context.Context, owner model.User, channel *model.Channel, message, postID string) (*model.Post, *model.AppError) {
	if utf8.RuneCountInString(message) > model.MaxPostMessageRunes {
		message = string([]rune(message)[:model.MaxPostMessageRunes])
	}

	now := time.Now().UnixMilli()
	post, err := a.Store.Posts.Create(model.Post{
		ID:        postID,
		UserID:    owner.ID,
		ChannelID: channel.ID,
		Message:   message,
		Type:      model.PostTypeAutomation,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		tlog.Errorw("Failed to create an automation post", "channel_id", channel.ID, "error", err)
		return nil, model.NewAppError("post.create_failed", http.StatusInternalServerError)
	}

	a.showDirectChannel(channel)
	mentions := a.resolvePostMentions(*post)
	a.CreatePostNotification(ctx, *post, owner, model.NOTIFICATION_CHANNEL_POST, mentions)
	go a.ApplyMentions(*post, owner, mentions)

	return post, nil
}

var automationTokenRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

func templateFields(template string) []string {
	var fields []string
	for _, m := range automationTokenRe.FindAllStringSubmatch(template, -1) {
		if f, ok := strings.CutPrefix(m[1], "f:"); ok && !slices.Contains(fields, f) {
			fields = append(fields, f)
		}
	}

	return fields
}

// automationRender holds rows with their values as the grid shows them.
type automationRender struct {
	auto      *model.Automation
	tableName string
	title     string
	link      string
	rows      []map[string]any
	texts     []map[string]string
}

func (a *App) newAutomationRender(ctx context.Context, auto *model.Automation, owner model.User, rowIDs []string) (*automationRender, error) {
	tableName, err := a.Store.Workspace.GetTableName(auto.ScopeID)
	if err != nil {
		return nil, err
	}

	colTypes, err := a.Store.Workspace.GetTableColumnTypes(tableName)
	if err != nil {
		return nil, err
	}

	list := a.buildTableHeaders(auto.ScopeID, colTypes, true, true)
	r := &automationRender{auto: auto, tableName: tableName}
	for _, id := range rowIDs {
		row, err := a.Store.Workspace.GetTableRowByID(tableName, id)
		if err != nil {
			return nil, err
		}

		if row != nil {
			r.rows = append(r.rows, row)
		}
	}

	slices.SortStableFunc(r.rows, func(x, y map[string]any) int {
		byTime := cmp.Compare(cellText(x["created_at"]), cellText(y["created_at"]))

		return cmp.Or(byTime, cmp.Compare(cellText(x["name"]), cellText(y["name"])))
	})

	tables, err := a.Store.Workspace.GetTablesByIDs([]string{auto.ScopeID})
	if err == nil && len(tables) == 1 {
		r.title = exportTableName(tables[0])
	}

	views, err := a.Store.Workspace.GetMainViewIDs(map[string]string{auto.ScopeID: auto.WorkspaceID})
	if err == nil && a.ConfigStore.Config != nil && a.ConfigStore.Config.ServerSettings.SiteURL != nil {
		site := strings.TrimSuffix(*a.ConfigStore.Config.ServerSettings.SiteURL, "/")
		r.link = fmt.Sprintf("%s/projects/%s/grid/%s/view/%s", site, url.PathEscape(auto.WorkspaceID), url.PathEscape(auto.ScopeID), url.PathEscape(views[auto.ScopeID]))
	}

	export := a.newTaskExport(owner, "", "")
	t := taskExportTable{table: model.WorkspaceTable{ID: auto.ScopeID}, headers: map[string]model.WorkspaceHeaders{}, list: list}
	for _, h := range list {
		t.headers[h.Name] = h
	}

	a.withCalculatedValues(withEveryRollupRow(ctx), auto.ScopeID, list, r.rows)
	a.hydrateLinkedAndSingleSelect(ctx, r.rows, list)
	lookups, err := export.lookups(ctx, t, r.rows)
	if err != nil {
		return nil, err
	}

	for _, row := range r.rows {
		texts := map[string]string{}
		for name, h := range t.headers {
			texts[name] = export.cell(h, row, lookups)
		}

		r.texts = append(r.texts, texts)
	}

	return r, nil
}

func (r *automationRender) all() []int {
	rows := make([]int, len(r.rows))
	for i := range rows {
		rows[i] = i
	}

	return rows
}

func (r *automationRender) idsOf(rows []int) []string {
	ids := make([]string, 0, len(rows))
	for _, i := range rows {
		ids = append(ids, cellText(r.rows[i]["id"]))
	}

	return ids
}

func (r *automationRender) rowLink(i int) string {
	if r.link == "" {
		return ""
	}

	return r.link + "?task=" + url.QueryEscape(cellText(r.rows[i]["id"]))
}

// message fills the template for row i. A value is escaped, so a row's
// text can neither mention anyone nor add a link or formatting.
func (r *automationRender) message(template string, i int) string {
	return automationTokenRe.ReplaceAllStringFunc(template, func(token string) string {
		key := strings.TrimSpace(token[2 : len(token)-2])
		switch {
		case key == "link":
			return r.rowLink(i)
		case key == "automation":
			return escapeChat(r.auto.Name)
		case key == "table":
			return escapeChat(r.title)
		case strings.HasPrefix(key, "f:"):
			if v := r.texts[i][strings.TrimPrefix(key, "f:")]; strings.TrimSpace(v) != "" {
				return escapeChat(v)
			}
		}

		return "—"
	})
}

// summary is the one message for many rows: how many, the first names and
// a link to the table.
func (r *automationRender) summary(locale string, rows []int) string {
	names := make([]string, 0, 3)
	for _, i := range rows[:min(3, len(rows))] {
		names = append(names, escapeChat(r.texts[i]["name"]))
	}

	return i18n.Tf(locale, "automation.summary", map[string]any{
		"Count":      len(rows),
		"Automation": escapeChat(r.auto.Name),
		"Table":      escapeChat(r.title),
		"Names":      strings.Join(names, ", "),
		"More":       strconv.Itoa(max(len(rows)-len(names), 0)),
		"Link":       r.link,
	})
}

// linkSummary is the summary for a public channel: how many rows, with a
// link to the table and nothing of their values.
func (r *automationRender) linkSummary(locale string, rows []int) string {
	return i18n.Tf(locale, "automation.summary_link_only", map[string]any{
		"Count":      len(rows),
		"Automation": escapeChat(r.auto.Name),
		"Link":       r.link,
	})
}

var chatSpecial = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "~", `\~`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`,
	"#", `\#`, "<", `\<`, ">", `\>`, "|", `\|`, "!", `\!`, "@", "@\u200b", "\n", " ", "\r", " ",
)

func escapeChat(s string) string {
	return chatSpecial.Replace(s)
}

// sweepAutomations deletes old automation events and runs.
func (a *App) sweepAutomations(ctx context.Context) error {
	if !a.automationsOn() {
		return nil
	}

	keep, keepFailed := 30, 90
	if days, err := strconv.Atoi(os.Getenv("TWIGEX_AUTOMATION_RUN_DAYS")); err == nil && days > 0 {
		keep = days
		keepFailed = max(keepFailed, days)
	}

	return a.Store.Automations.Cleanup(ctx, time.Now().Unix(), keep, keepFailed)
}
