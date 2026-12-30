// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"context"
	"encoding/json"
)

const (
	AutomationStateDraft  = "draft"
	AutomationStateOn     = "on"
	AutomationStatePaused = "paused"

	AutomationScopeTable = "table"

	AutomationTriggerRowCreated   = "row.created"
	AutomationTriggerFieldChanged = "row.field_changed"

	AutomationActionChatPost      = "chat.post"
	AutomationActionDirectMessage = "chat.dm"

	AutomationEventRowCreated = "row_created"
	AutomationEventRowUpdated = "row_updated"

	AutomationEventPending = "pending"
	AutomationEventHeld    = "held"
	AutomationEventClaimed = "claimed"
	AutomationEventDone    = "done"

	AutomationRunQueued  = "queued"
	AutomationRunRunning = "running"
	AutomationRunDone    = "done"
	AutomationRunFailed  = "failed"
	AutomationRunSkipped = "skipped"
	AutomationRunTest    = "test"

	// AutomationBatchRowID is the row of a run that covers many rows with
	// one summary.
	AutomationBatchRowID = "*"

	// Why the system turned an automation off; the UI names each.
	AutomationReasonOwnerLostAccess = "owner_lost_access"
	AutomationReasonTableGone       = "table_gone"
	AutomationReasonFieldGone       = "field_gone"
	AutomationReasonChannelGone     = "channel_gone"
	AutomationReasonNotMember       = "not_channel_member"
	AutomationReasonChannelPublic   = "channel_public"
	AutomationReasonFailures        = "failures"

	// What the Changes log of an automation records.
	AutomationDidCreate   = "created"
	AutomationDidEdit     = "edited"
	AutomationDidTurnOn   = "turned_on"
	AutomationDidPause    = "paused"
	AutomationDidTurnOff  = "turned_off"
	AutomationDidDelete   = "deleted"
	AutomationDidTakeOver = "taken_over"
	AutomationDidRetry    = "run_retried"
	AutomationDidTest     = "test_sent"

	AutomationAlertFailed    = "failed"
	AutomationAlertTurnedOff = "turned_off"
	AutomationAlertSkipped   = "skipped"

	AutomationBatchAbove    = 20
	AutomationMaxDepth      = 3
	AutomationEventMaxRows  = 1000
	AutomationPauseFailures = 10
	AutomationKeepRuns      = 1000

	// AutomationMaxQueued is how many runs of one automation may wait; the
	// runs of an event beyond it are skipped, so a flood of saves cannot
	// grow the queue without end.
	AutomationMaxQueued = 1000

	// AutomationMaxReceivers is how many people one direct message action
	// may name besides those of its person field.
	AutomationMaxReceivers = 50
)

type Automation struct {
	ID            string             `json:"id"`
	WorkspaceID   string             `json:"workspace_id"`
	ScopeType     string             `json:"scope_type"`
	ScopeID       string             `json:"scope_id"`
	Name          string             `json:"name"`
	State         string             `json:"state"`
	TriggerType   string             `json:"trigger_type"`
	TriggerConfig json.RawMessage    `json:"trigger_config"`
	Conditions    FilterPayload      `json:"conditions"`
	Actions       []AutomationAction `json:"actions"`
	OwnerID       string             `json:"owner_id"`
	Version       int                `json:"version"`
	FailuresInRow int                `json:"failures_in_row"`
	PausedReason  string             `json:"paused_reason"`
	CreatedBy     string             `json:"created_by"`
	UpdatedBy     string             `json:"updated_by"`
	CreatedAt     int64              `json:"created_at"`
	UpdatedAt     int64              `json:"updated_at"`

	Warnings []AutomationWarning `json:"warnings,omitempty"`

	TableName     string `json:"table_name,omitempty"`
	TableDeleted  bool   `json:"table_deleted,omitempty"`
	OwnerName     string `json:"owner_name,omitempty"`
	ChannelType   string `json:"channel_type,omitempty"`
	LastRunStatus string `json:"last_run_status,omitempty"`
	LastRunAt     int64  `json:"last_run_at,omitempty"`
	Runs24h       int    `json:"runs_24h"`
	Failed24h     int    `json:"failed_24h"`
	Skipped24h    int    `json:"skipped_24h"`
}

// AutomationWarning is something about an automation worth a second look
// before it is turned on, which does not stop it.
type AutomationWarning struct {
	Code  string `json:"code"`
	Count int    `json:"count,omitempty"`
	Name  string `json:"name,omitempty"`
}

const (
	AutomationWarnBusyTable = "busy_table"
	AutomationWarnDuplicate = "duplicate"

	// AutomationBusyRows is how many rows a table gains in a week for
	// "Row created" with no conditions to be worth a warning.
	AutomationBusyRows = 50
)

type AutomationAction struct {
	Type   string          `json:"type"`
	Config json.RawMessage `json:"config"`
}

// AutomationFieldChange is the config of the "field changes to" trigger.
type AutomationFieldChange struct {
	Field string   `json:"field"`
	To    []string `json:"to"`
}

type AutomationChatPost struct {
	ChannelID string `json:"channel_id"`
	Template  string `json:"template"`
}

// AutomationDirectMessage is the config of the direct message action: it
// goes to the people of a person field of the row, and to fixed people.
type AutomationDirectMessage struct {
	PersonField string   `json:"person_field"`
	UserIDs     []string `json:"user_ids"`
	Template    string   `json:"template"`
}

type AutomationList struct {
	Items []Automation `json:"items"`
	Total int          `json:"total"`
}

type AutomationChange struct {
	Old any `json:"old"`
	New any `json:"new"`
}

type AutomationEvent struct {
	ID          string                                 `json:"id"`
	WorkspaceID string                                 `json:"workspace_id"`
	TableID     string                                 `json:"table_id"`
	Kind        string                                 `json:"kind"`
	RowIDs      []string                               `json:"row_ids"`
	Changes     map[string]map[string]AutomationChange `json:"changes"`
	ActorID     string                                 `json:"actor_id"`
	OriginRunID string                                 `json:"origin_run_id"`
	Depth       int                                    `json:"depth"`
	Status      string                                 `json:"status"`
	CreatedAt   int64                                  `json:"created_at"`
}

type AutomationStep struct {
	Type      string `json:"type"`
	Status    string `json:"status"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
	DoneAt    int64  `json:"done_at,omitempty"`
	PostID    string `json:"post_id,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`

	// TableID and Fields are what the step's message could show, kept so
	// its history is hidden by them even after the automation changed.
	TableID string   `json:"table_id,omitempty"`
	Fields  []string `json:"fields,omitempty"`

	Receivers []AutomationReceiver `json:"receivers,omitempty"`
	Reasons   []AutomationReason   `json:"reasons,omitempty"`
}

// Who or what kept a run's message from someone, or its owner from running
// it; the UI words each.
const (
	AutomationWhyRow             = "cannot_see_row"
	AutomationWhyField           = "cannot_see_field"
	AutomationWhyRollup          = "cannot_see_rollup"
	AutomationWhyTable           = "cannot_see_table"
	AutomationWhyNotInWorkspace  = "not_in_workspace"
	AutomationWhyOwnerPermission = "owner_lost_permission"
	AutomationWhyOwnerLeft       = "owner_left_workspace"
	AutomationWhyOwnerInactive   = "owner_inactive"
	AutomationWhyOwnerGone       = "owner_gone"
	AutomationWhyChannelPublic   = "channel_public"

	// AutomationMaxReasons is how many readers kept from one message a
	// step names; its error still counts them all.
	AutomationMaxReasons = 10
)

// AutomationReason names the cause of a skip or a stop by ids. The names
// are filled in only when the run history is read, so they are current and
// only those its viewer may see.
type AutomationReason struct {
	Code       string `json:"code"`
	UserID     string `json:"user_id,omitempty"`
	Field      string `json:"field,omitempty"`
	ChannelID  string `json:"channel_id,omitempty"`
	Permission string `json:"permission,omitempty"`

	UserName    string `json:"user_name,omitempty"`
	FieldName   string `json:"field_name,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
}

// AutomationReceiver is how a step's message to one person went.
type AutomationReceiver struct {
	UserID    string `json:"user_id"`
	Name      string `json:"name,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	PostID    string `json:"post_id,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`

	Reason *AutomationReason `json:"reason,omitempty"`
}

type AutomationRun struct {
	ID                string           `json:"id"`
	AutomationID      string           `json:"automation_id"`
	WorkspaceID       string           `json:"workspace_id"`
	AutomationVersion int              `json:"automation_version"`
	EventID           string           `json:"event_id"`
	RowID             string           `json:"row_id"`
	RowIDs            []string         `json:"row_ids"`
	RowsCount         int              `json:"rows_count"`
	Status            string           `json:"status"`
	Attempt           int              `json:"attempt"`
	NextAt            int64            `json:"next_at"`
	Steps             []AutomationStep `json:"steps"`
	Error             string           `json:"error"`
	Depth             int              `json:"depth"`
	CreatedAt         int64            `json:"created_at"`
	StartedAt         int64            `json:"started_at"`
	FinishedAt        int64            `json:"finished_at"`

	RowName     string `json:"row_name,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
}

// AutomationActivity is one entry of an automation's Changes log; UserID
// is empty for what the system did.
type AutomationActivity struct {
	ID        string            `json:"id"`
	Action    string            `json:"action"`
	UserID    string            `json:"user_id"`
	UserName  string            `json:"user_name"`
	Details   map[string]string `json:"details"`
	CreatedAt int64             `json:"created_at"`
}

type AutomationActivityList struct {
	Items []AutomationActivity `json:"items"`
	Total int                  `json:"total"`
}

type AutomationRunList struct {
	Items []AutomationRun `json:"items"`
	Total int             `json:"total"`
}

// AutomationTest is a dry run of an automation, saved or not, on one row;
// with Send, a saved one's message is posted once, marked as a test.
type AutomationTest struct {
	Automation Automation `json:"automation"`
	RowID      string     `json:"row_id"`
	Send       bool       `json:"send"`
}

type AutomationTestResult struct {
	ConditionsMet  bool     `json:"conditions_met"`
	Message        string   `json:"message"`
	MembersChecked int      `json:"members_checked"`
	Blocked        []string `json:"blocked"`
	Error          string   `json:"error,omitempty"`
	Sent           bool     `json:"sent"`
	ChannelID      string   `json:"channel_id,omitempty"`
	ChannelName    string   `json:"channel_name,omitempty"`
}

// AutomationOrigin marks the saves an automation's run makes, so their
// events carry the run and how deep the chain of runs is.
type AutomationOrigin struct {
	RunID string
	Depth int
}

type automationOriginKey struct{}

func WithAutomationOrigin(ctx context.Context, origin AutomationOrigin) context.Context {
	return context.WithValue(ctx, automationOriginKey{}, origin)
}

func AutomationOriginFrom(ctx context.Context) AutomationOrigin {
	origin, _ := ctx.Value(automationOriginKey{}).(AutomationOrigin)
	return origin
}

type automationBatchKey struct{}

// WithAutomationBatch marks the saves of one user action that changes many
// rows one by one; their events wait, and are merged into one when the
// action calls the store's ReleaseBatch.
func WithAutomationBatch(ctx context.Context, batchID string) context.Context {
	return context.WithValue(ctx, automationBatchKey{}, batchID)
}

func AutomationBatchFrom(ctx context.Context) string {
	batchID, _ := ctx.Value(automationBatchKey{}).(string)
	return batchID
}
