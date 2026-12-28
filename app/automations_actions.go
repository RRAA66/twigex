// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/twigex/twigex/model"
)

// automationActionKind is one kind of action an automation takes. A kind
// checks its own config and names where its messages go and who reads
// them; the message, the leak check and the post are the same for every
// kind.
type automationActionKind interface {
	check(ctx context.Context, a *App, owner model.User, raw json.RawMessage) *model.AppError
	deliveries(ctx context.Context, a *App, owner model.User, raw json.RawMessage, r *automationRender) ([]automationDelivery, error)
}

var automationActionKinds = map[string]automationActionKind{
	model.AutomationActionChatPost: chatPostAction{},
}

// automationDelivery is one message of an action: the channel it goes to,
// the rendered rows it is about and everyone who will read it. It is sent
// only when none of its readers is blocked.
type automationDelivery struct {
	channel *model.Channel
	rows    []int
	readers []model.User
	message string
	blocked []model.User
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
func (a *App) checkAction(ctx context.Context, action model.AutomationAction, owner model.User, known func(string) bool) *model.AppError {
	kind, ok := automationActionKinds[action.Type]
	if !ok {
		return model.NewAppError("automation.invalid_action", http.StatusBadRequest)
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

	return kind.check(ctx, a, owner, action.Config)
}

// prepareAutomationAction renders an action's messages for the rows and
// finds, for each, the readers who may not see a row or a field it shows.
func (a *App) prepareAutomationAction(ctx context.Context, auto *model.Automation, owner model.User, action model.AutomationAction, rowIDs []string) ([]automationDelivery, error) {
	kind, ok := automationActionKinds[action.Type]
	if !ok {
		return nil, errAutomationStop{"unknown action"}
	}

	r, err := a.newAutomationRender(ctx, auto, owner, rowIDs)
	if err != nil {
		return nil, err
	}

	if len(r.rows) == 0 {
		return nil, errAutomationSkip{"the row is gone"}
	}

	deliveries, err := kind.deliveries(ctx, a, owner, action.Config, r)
	if err != nil {
		return nil, err
	}

	template := actionTemplate(action.Config)
	batch := len(rowIDs) > model.AutomationBatchAbove
	fields := usedFields(auto, template)
	if batch {
		fields = append(fields, "name")
	}

	for i := range deliveries {
		d := &deliveries[i]
		switch {
		case d.linkOnly && !linkOnlyTemplate(template):
			return nil, errAutomationSkip{"the channel is public and the message shows fields"}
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

func (chatPostAction) check(_ context.Context, a *App, owner model.User, raw json.RawMessage) *model.AppError {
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
		return nil, errAutomationStop{"unknown action"}
	}

	channel, err := a.Store.Channels.Get(cfg.ChannelID)
	if err != nil {
		return nil, err
	}

	if channel == nil || channel.DeletedAt != 0 {
		return nil, errAutomationStop{"the channel is gone or archived"}
	}

	if member, err := a.Store.Channels.IsMember(channel.ID, owner.ID); err != nil {
		return nil, err
	} else if !member {
		return nil, errAutomationStop{"the owner is not a member of the channel"}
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
