// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"context"
	"errors"
)

var (
	// ErrFieldKeptByRules is returned for an edit of a field its table's
	// rules keep: a total over the lines, or the auto-number.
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
}

// RowWriteGuard is what a cell edit checks again once its row is locked,
// so a check made before cannot be raced.
type RowWriteGuard struct {
	// RespectLocks refuses the edit of a locked field.
	RespectLocks bool
	// StatusFrom is the status a status move was allowed from.
	StatusFrom *string
}
