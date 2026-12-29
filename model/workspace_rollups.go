// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import "slices"

// FormulaRollup is the type of a calculation that comes from the rows linked
// to a row, not from the row's own fields.
const FormulaRollup = "rollup"

// RollupJoinLength is the most characters a JOIN rollup shows.
const RollupJoinLength = 1000

// RollupOps are what a rollup does with the linked rows: SUM, AVERAGE, MIN
// and MAX of a field, COUNT of the rows, COUNTA of the rows where a field is
// not empty, COUNT_DISTINCT of its different values, JOIN of them into one
// text, or LOOKUP of a field of the row this row links to.
var RollupOps = []string{"SUM", "AVERAGE", "MIN", "MAX", "COUNT", "COUNTA", "COUNT_DISTINCT", "JOIN", "LOOKUP"}

// RollupSpec is a rollup read from a formula. For LOOKUP, LinkField is a
// field of this table that links to TableID; otherwise it is a field of
// TableID that links to this table.
type RollupSpec struct {
	TableID     string
	LinkField   string
	SourceField string
	Op          string
}

// Rollup reads the formula as a rollup; ok is false when it is not one or
// does not name what it needs.
func (f FormulaSpec) Rollup() (RollupSpec, bool) {
	var r RollupSpec
	if f.Type != FormulaRollup {
		return r, false
	}

	for _, a := range f.Args {
		switch a.Type {
		case "table":
			r.TableID = a.Value
		case "link":
			r.LinkField = a.Value
		case "source":
			r.SourceField = a.Value
		case "op":
			r.Op = a.Value
		}
	}

	ok := r.TableID != "" && r.LinkField != "" && slices.Contains(RollupOps, r.Op) && (r.Op == "COUNT" || r.SourceField != "")

	return r, ok
}

// RollupQuery asks for the value of rollups on some rows of TableID.
type RollupQuery struct {
	TableID string
	Rollups []RollupSpec
	RowIDs  []string
	// Scope limits the rows read from a source table, by its id, to those the
	// filter keeps; it is written against the table aliased as main. A source
	// table with no entry is read whole.
	Scope map[string]SQLFilter
}

// RollupSQL is a rollup worked out for each row of a table aliased as main.
// Expr gives the value as shown and Number gives it as a number when it is
// one; Expr is empty when the rollup cannot be sorted or filtered by.
type RollupSQL struct {
	Expr   string
	Number string
}

// RollupValues is one rollup's value by row id, for the rows that have one,
// and whether the values are numbers.
type RollupValues struct {
	Values  map[string]string
	Numeric bool
}

// RollupSource is a table a rollup can be built from: one that links to the
// table, or, with Lookup set, the table one of its own fields links to.
type RollupSource struct {
	TableID     string        `json:"table_id"`
	TableName   string        `json:"table_name"`
	LinkField   string        `json:"link_field"`
	LinkDisplay string        `json:"link_display"`
	Lookup      bool          `json:"lookup"`
	PairKey     string        `json:"pair_key"`
	Fields      []RollupField `json:"fields"`
}

type RollupField struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	FieldType   string `json:"field_type"`
}
