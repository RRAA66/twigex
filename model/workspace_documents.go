// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"context"
	"errors"
)

var (
	// ErrFieldKeptByRules is returned for an edit of a field its table's
	// rules keep: a total over the lines, the auto-number, or a date a
	// set-field rule works out.
	ErrFieldKeptByRules = errors.New("the field is kept by its table's rules")
	// ErrFieldLocked is returned when a field turns out locked once its row
	// is.
	ErrFieldLocked = errors.New("the field is locked")
	// ErrRowChanged is returned when a row's status is no longer the one a
	// status move was allowed from.
	ErrRowChanged = errors.New("the row changed since it was read")
)

// DocumentRules works out what a save of a document stores besides what was
// written: its rows' calculated fields and its totals over the lines. The
// store calls it inside the save's transaction, so one engine gives every
// path the same values.
type DocumentRules interface {
	// Calculate gives each row's calculated fields, by field.
	Calculate(ctx context.Context, tableID string, rows []map[string]any) []map[string]string
	// Total reduces the lines' values with op, as an app's totals do.
	Total(op string, values []any) string
	// SetFields gives each row the days its table's set-field rules work
	// out, by field: a day as YYYY-MM-DD, or nil.
	SetFields(ctx context.Context, tableID string, rules []TableSetField, rows []map[string]any) []map[string]any
	// RowFormulas names the calculated fields of a table that read nothing
	// but their own row, which a save stores on any table.
	RowFormulas(ctx context.Context, tableID string) []string
}

// RowWriteGuard is what a cell edit checks again once its row is locked,
// so a check made before cannot be raced.
type RowWriteGuard struct {
	// RespectLocks refuses the edit of a locked field.
	RespectLocks bool
	// StatusFrom is the status a status move was allowed from.
	StatusFrom *string
}

// A document, a parent row with its lines, is a draft until it is submitted;
// a submitted one may be cancelled. Only a draft may change.
const (
	DocumentDraft     = "draft"
	DocumentSubmitted = "submitted"
	DocumentCancelled = "cancelled"
)

var (
	// ErrDocumentClosed is returned for a change to a submitted or
	// cancelled document or to one of its lines.
	ErrDocumentClosed = errors.New("the document is submitted or cancelled")
	// ErrDocumentStateMove is returned for a move a document's state does
	// not allow: only a draft is submitted, and only a submitted one
	// cancelled.
	ErrDocumentStateMove = errors.New("the document cannot move to that state")
	// ErrNotADocument is returned for a state move of a row that holds no
	// lines.
	ErrNotADocument = errors.New("the row is no document")
	// ErrDocumentNotCancelled is returned for an amendment of a document
	// that is a draft or submitted: only a cancelled one is amended.
	ErrDocumentNotCancelled = errors.New("only a cancelled document is amended")
)

// DocumentState is the state of the document a row is, or belongs to as one
// of its lines. Kind is "document", "line", or empty for a row of a table
// that takes part in no document.
type DocumentState struct {
	Kind      string `json:"kind"`
	State     string `json:"state,omitempty"`
	ParentID  string `json:"parent_id,omitempty"`
	ChangedBy string `json:"changed_by,omitempty"`
	ChangedAt int64  `json:"changed_at,omitempty"`
	// AmendedFrom is the document this one was made from, and AmendedBy the
	// drafts made from this one.
	AmendedFrom *DocumentRef  `json:"amended_from,omitempty"`
	AmendedBy   []DocumentRef `json:"amended_by,omitempty"`
}

// DocumentRef names a document.
type DocumentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RowChanges is what one save changed in a row of a document, kept in the
// row's history: its fields, and the lines a parent gained or lost, by name.
type RowChanges struct {
	Fields       []FieldChange `json:"fields,omitempty"`
	LinesAdded   []string      `json:"lines_added,omitempty"`
	LinesRemoved []string      `json:"lines_removed,omitempty"`
}

// FieldChange is one field's value before and after a save. Name is the
// field's name as the history is read.
type FieldChange struct {
	Field string `json:"field"`
	Name  string `json:"name,omitempty"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}
