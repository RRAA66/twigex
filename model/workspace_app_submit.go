// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import "fmt"

// AppSessionWrite is everything one app submission writes, so it can be
// written in one transaction.
type AppSessionWrite struct {
	Session     WorkspaceAppSession
	Rows        []AppRowWrite
	Submissions []WorkspaceAppSubmission
	Links       []WorkspaceAppSubmissionLink
}

// AppRowWrite is one row an app submission adds. Its rows are written in
// order, so a row may link to one written before it.
type AppRowWrite struct {
	ID          string
	WorkspaceID string
	TableID     string
	TableName   string
	CreatedAt   int64
	Values      map[string]any
	Links       map[string][]string
	LockFields  []string
	Attachments []WorkspaceAttachment
	// AutoNumber, when set, has the store number the row as it writes it
	// and put the number in Values.
	AutoNumber *AppAutoNumber
}

// AppAutoNumber numbers a column from one counter per table and column, so
// every app that numbers the column shares it.
type AppAutoNumber struct {
	Field   string
	Prefix  string
	Padding int
	// Name names the row after its number too.
	Name bool
}

func (n AppAutoNumber) Format(v int64) string {
	return fmt.Sprintf("%s%0*d", n.Prefix, n.Padding, v)
}
