// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"regexp"
	"strings"
)

// TopLevelTaskSQL matches the tasks of a task table that have no parent. A
// top-level task holds NULL, but the condition is written so that no index
// on parent_task_id can serve it: most tasks are top-level, and MySQL would
// read them all through that index and sort them rather than walk the index
// of the column a page is ordered by.
const TopLevelTaskSQL = "COALESCE(main.parent_task_id, '') = ''"

// TopLevelTaskIndexSQL matches the same tasks as TopLevelTaskSQL in a form the
// (parent_task_id, deleted_at) index serves, for a query that reads them in no
// order, such as a count or a total.
const TopLevelTaskIndexSQL = "(main.parent_task_id IS NULL OR main.parent_task_id = '')"

// PlainNumberPattern matches a stored number written plainly: an optional
// minus, at most 13 digits and at most 2 decimals. Such a value is the same
// number read as text or as a SQL DECIMAL, and rounding it to cents keeps it.
const PlainNumberPattern = `^-?[0-9]{1,13}([.][0-9]{1,2})?\z`

// ColumnTotals is what a column's stored values add up to. Sum, Min and Max
// are decimal text over the plain numbers (PlainNumberPattern), "" when there
// are none, and Count is how many there are. Other counts the values that are
// neither blank nor a plain number, and Digits the values with a digit.
type ColumnTotals struct {
	Sum, Min, Max string
	Count         int
	Other         int
	Digits        int
	// Typed is set when the totals came from the column's typed number, so
	// its plain numbers are those TypedPlain picks.
	Typed bool
}

// OddRows picks the rows a total still reads one by one: those where an
// Other column holds a value that is neither blank nor a plain number, or a
// Digits column holds a digit. Left empty, it picks every row. Typed names
// the Other columns whose plain numbers are those TypedPlain picks.
type OddRows struct {
	Other, Digits, Typed []string
}

var typedNumber = regexp.MustCompile(`^-?[0-9]{1,35}([.][0-9]{1,30})?\z`)

// TypedPlain is whether a total takes a value from a column's typed number:
// a number its typed column holds, at most 13 digits before the point, that
// rounding to cents keeps. Such a value is the same number read as text or
// as a SQL DECIMAL.
func TypedPlain(text string) bool {
	if !typedNumber.MatchString(text) {
		return false
	}

	whole, fraction, _ := strings.Cut(strings.TrimPrefix(text, "-"), ".")

	return len(strings.TrimLeft(whole, "0")) <= 13 && len(strings.TrimRight(fraction, "0")) <= 2
}

// SQLFilter is a WHERE fragment with ? placeholders and the values bound to
// them, in order. User input only ever travels in Args, never in SQL.
type SQLFilter struct {
	SQL  string
	Args []any
}

// And joins two filters with AND, keeping their arguments in order.
func (f SQLFilter) And(other SQLFilter) SQLFilter {
	switch {
	case other.SQL == "":
		return f
	case f.SQL == "":
		return other
	}

	args := make([]any, 0, len(f.Args)+len(other.Args))
	args = append(append(args, f.Args...), other.Args...)
	return SQLFilter{SQL: f.SQL + " AND " + other.SQL, Args: args}
}

// RowsAfter matches the rows that come after the row with value and id when
// rows are ordered by column and then main.id. A nil value is NULL, which
// sorts first. column is written into the SQL as given, so it must be a
// constant, never a name from a request.
func RowsAfter(column string, value any, id string) SQLFilter {
	if value == nil {
		return SQLFilter{
			SQL:  "(" + column + " IS NOT NULL OR main.id > ?)",
			Args: []any{id},
		}
	}

	return SQLFilter{
		SQL:  "(" + column + " > ? OR (" + column + " = ? AND main.id > ?))",
		Args: []any{value, value, id},
	}
}
