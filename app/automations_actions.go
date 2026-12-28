// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/twigex/twigex/model"
)

// automationActionKind is one kind of action an automation takes. A kind
// checks its own config and names where its messages go and who reads
// them; the message, the leak check and the post are the same for every
// kind.
type automationActionKind interface {
	check(ctx context.Context, a *App, owner model.User, headers []model.WorkspaceHeaders, raw json.RawMessage) *model.AppError
	// fields names the fields the kind reads besides its message's, which
	// its readers may learn from it as well.
	fields(raw json.RawMessage) []string
	deliveries(ctx context.Context, a *App, owner model.User, raw json.RawMessage, r *automationRender) ([]automationDelivery, error)
}

var automationActionKinds = map[string]automationActionKind{
	model.AutomationActionChatPost:      chatPostAction{},
	model.AutomationActionDirectMessage: directMessageAction{},
}

// automationDelivery is one message of an action: where it goes, the
// rendered rows it is about and everyone who will read it. It is sent only
// when none of its readers is blocked.
type automationDelivery struct {
	channel *model.Channel
	// to is the one person a message of their own goes to; the channel of
	// such a message is found when it is sent. A failing person is skipped
	// and the others still get theirs.
	to      *model.User
	skip    string
	rows    []int
	readers []model.User
	message string
	blocked []automationBlock
	// linkOnly is a message to a public channel, whose history anyone may
	// join and read later: it shows no row's values, so no reader is
	// checked.
	linkOnly bool
}

// actionTemplate gives the message template every kind of action has.
func actionTemplate(raw json.RawMessage) string {
	var cfg struct {
		Template string `json:"template"`
	}

	_ = json.Unmarshal(raw, &cfg)
	return cfg.Template
}

// checkAction validates an action as its owner would take it: a known
// kind, a message of known tokens, and the kind's own config.
func (a *App) checkAction(ctx context.Context, action model.AutomationAction, owner model.User, headers []model.WorkspaceHeaders) *model.AppError {
	kind, ok := automationActionKinds[action.Type]
	if !ok {
		return model.NewAppError("automation.invalid_action", http.StatusBadRequest)
	}

	known := func(f string) bool {
		return slices.ContainsFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == f })
	}

	template := actionTemplate(action.Config)
	if strings.TrimSpace(template) == "" || utf8.RuneCountInString(template) > model.MaxPostMessageRunes {
		return model.NewAppError("automation.invalid_template", http.StatusBadRequest)
	}

	if unknown := unknownTemplateToken(template, known); strings.HasPrefix(unknown, "f:") {
		return model.NewAppError("automation.deleted_field", http.StatusBadRequest)
	} else if unknown != "" {
		return model.NewAppErrorWithParams("automation.unknown_field", http.StatusBadRequest, map[string]any{"Field": unknown})
	}

	return kind.check(ctx, a, owner, headers, action.Config)
}

// usedFields names the fields whose values an action's message can tell
// its readers: those it shows, those its kind reads, those its
// automation's conditions test and the trigger's field.
func usedFields(auto *model.Automation, action model.AutomationAction) []string {
	fields := append(templateFields(actionTemplate(action.Config)), conditionFields(auto.Conditions)...)
	if kind, ok := automationActionKinds[action.Type]; ok {
		fields = append(fields, kind.fields(action.Config)...)
	}

	if auto.TriggerType == model.AutomationTriggerFieldChanged {
		var cfg model.AutomationFieldChange
		if json.Unmarshal(auto.TriggerConfig, &cfg) == nil && cfg.Field != "" {
			fields = append(fields, cfg.Field)
		}
	}

	slices.Sort(fields)
	return slices.Compact(fields)
}

// prepareAutomationAction renders an action's messages for the rows and
// finds, for each, the readers who may not see a row or a field it shows.
func (a *App) prepareAutomationAction(ctx context.Context, auto *model.Automation, owner model.User, action model.AutomationAction, rowIDs []string) ([]automationDelivery, error) {
	kind, ok := automationActionKinds[action.Type]
	if !ok {
		return nil, errAutomationStop{"unknown_action"}
	}

	r, err := a.newAutomationRender(ctx, auto, owner, rowIDs)
	if err != nil {
		return nil, err
	}

	if len(r.rows) == 0 {
		return nil, errAutomationSkip{"row_gone"}
	}

	deliveries, err := kind.deliveries(ctx, a, owner, action.Config, r)
	if err != nil {
		return nil, err
	}

	template := actionTemplate(action.Config)
	batch := len(rowIDs) > model.AutomationBatchAbove
	fields := usedFields(auto, action)
	if batch {
		fields = append(fields, "name")
	}

	for i := range deliveries {
		d := &deliveries[i]
		if d.skip != "" {
			continue
		}

		switch {
		case d.linkOnly && !linkOnlyTemplate(template):
			why := model.AutomationReason{Code: model.AutomationWhyChannelPublic, ChannelID: d.channel.ID}
			return nil, errAutomationWhy{errAutomationSkip{"public_fields"}, []model.AutomationReason{why}}
		case d.linkOnly && batch:
			d.message = r.linkSummary(a.emailLocale(owner.ID), d.rows)
		case batch:
			d.message = r.summary(a.emailLocale(owner.ID), d.rows)
		default:
			d.message = r.message(template, d.rows[0])
		}

		if d.linkOnly {
			continue
		}

		d.blocked = a.automationBlocked(ctx, auto.WorkspaceID, auto.ScopeID, r.tableName, r.idsOf(d.rows), fields, d.readers)
	}

	return deliveries, nil
}

// chatPostAction posts to a channel the owner is a member of.
type chatPostAction struct{}

func (chatPostAction) check(_ context.Context, a *App, owner model.User, _ []model.WorkspaceHeaders, raw json.RawMessage) *model.AppError {
	var cfg model.AutomationChatPost
	if json.Unmarshal(raw, &cfg) != nil {
		return model.NewAppError("automation.invalid_action", http.StatusBadRequest)
	}

	channel, appErr := a.automationChannel(cfg.ChannelID, owner)
	if appErr != nil {
		return appErr
	}

	if channel.Type == model.ChannelTypePublic && !linkOnlyTemplate(cfg.Template) {
		return model.NewAppError("automation.public_channel_fields", http.StatusBadRequest)
	}

	return nil
}

func (chatPostAction) fields(json.RawMessage) []string {
	return nil
}

// linkOnlyTemplate is whether a message shows nothing of a row but its
// link: besides its own text, only {{link}} and {{automation}}.
func linkOnlyTemplate(template string) bool {
	for _, m := range automationTokenRe.FindAllStringSubmatch(template, -1) {
		if m[1] != "link" && m[1] != "automation" {
			return false
		}
	}

	return true
}

func (chatPostAction) deliveries(_ context.Context, a *App, owner model.User, raw json.RawMessage, r *automationRender) ([]automationDelivery, error) {
	var cfg model.AutomationChatPost
	if json.Unmarshal(raw, &cfg) != nil {
		return nil, errAutomationStop{"unknown_action"}
	}

	channel, err := a.Store.Channels.Get(cfg.ChannelID)
	if err != nil {
		return nil, err
	}

	if channel == nil || channel.DeletedAt != 0 {
		return nil, errAutomationStop{"channel_gone"}
	}

	if member, err := a.Store.Channels.IsMember(channel.ID, owner.ID); err != nil {
		return nil, err
	} else if !member {
		return nil, errAutomationStop{"not_channel_member"}
	}

	members, err := a.Store.Channels.GetMembers(channel.ID)
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.UserID)
	}

	users, err := a.Store.User.GetByIDs(ids)
	if err != nil {
		return nil, err
	}

	return []automationDelivery{{channel: channel, rows: r.all(), readers: users, linkOnly: channel.Type == model.ChannelTypePublic}}, nil
}

// directMessageAction sends each person of a person field of the row, and
// each fixed person, a direct message from the owner.
type directMessageAction struct{}

func (directMessageAction) check(_ context.Context, a *App, _ model.User, headers []model.WorkspaceHeaders, raw json.RawMessage) *model.AppError {
	var cfg model.AutomationDirectMessage
	if json.Unmarshal(raw, &cfg) != nil {
		return model.NewAppError("automation.invalid_action", http.StatusBadRequest)
	}

	if cfg.PersonField == "" && len(cfg.UserIDs) == 0 {
		return model.NewAppError("automation.no_receivers", http.StatusBadRequest)
	}

	if cfg.PersonField != "" {
		at := slices.IndexFunc(headers, func(h model.WorkspaceHeaders) bool { return h.Name == cfg.PersonField })
		if at < 0 || !isUserHeader(headers[at]) {
			return model.NewAppError("automation.invalid_person_field", http.StatusBadRequest)
		}
	}

	ids := slices.Compact(slices.Sorted(slices.Values(cfg.UserIDs)))
	if len(ids) > model.AutomationMaxReceivers {
		return model.NewAppError("automation.too_many_receivers", http.StatusBadRequest)
	}

	if len(ids) == 0 {
		return nil
	}

	users, err := a.Store.User.GetByIDs(ids)
	if err != nil {
		return model.NewAppError("automation.load_failed", http.StatusInternalServerError)
	}

	if len(users) != len(ids) || slices.ContainsFunc(users, func(u model.User) bool { return u.DeactivatedAt != 0 }) {
		return model.NewAppError("automation.invalid_receiver", http.StatusBadRequest)
	}

	return nil
}

func (directMessageAction) fields(raw json.RawMessage) []string {
	var cfg model.AutomationDirectMessage
	if json.Unmarshal(raw, &cfg) != nil || cfg.PersonField == "" {
		return nil
	}

	return []string{cfg.PersonField}
}

// deliveries gives one message per person, about the rows they are named
// on; a fixed person is named on every row. The owner reads each, as it is
// in their direct messages too. People beyond the limit are skipped.
func (directMessageAction) deliveries(_ context.Context, a *App, owner model.User, raw json.RawMessage, r *automationRender) ([]automationDelivery, error) {
	var cfg model.AutomationDirectMessage
	if json.Unmarshal(raw, &cfg) != nil {
		return nil, errAutomationStop{"unknown_action"}
	}

	var order []string
	rowsOf := map[string][]int{}
	name := func(id string, i int) {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(rowsOf[id], i) {
			return
		}

		if _, seen := rowsOf[id]; !seen {
			order = append(order, id)
		}

		rowsOf[id] = append(rowsOf[id], i)
	}

	for i, row := range r.rows {
		for _, id := range cfg.UserIDs {
			name(id, i)
		}

		if cfg.PersonField != "" {
			v, _ := row[cfg.PersonField].(string)
			for _, id := range strings.Split(v, ",") {
				name(id, i)
			}
		}
	}

	users, err := a.Store.User.GetByIDs(order)
	if err != nil {
		return nil, err
	}

	byID := map[string]model.User{}
	for _, u := range users {
		byID[u.ID] = u
	}

	deliveries := make([]automationDelivery, 0, len(order))
	for n, id := range order {
		u, found := byID[id]
		d := automationDelivery{to: &u, rows: rowsOf[id], readers: []model.User{u}}
		if u.ID != owner.ID {
			d.readers = append(d.readers, owner)
		}

		switch {
		case !found:
			d.to, d.skip = &model.User{ID: id}, "receiver_gone"
		case u.DeactivatedAt != 0:
			d.skip = "receiver_inactive"
		case n >= model.AutomationMaxReceivers:
			d.skip = "too_many_receivers"
		}

		deliveries = append(deliveries, d)
	}

	return deliveries, nil
}
