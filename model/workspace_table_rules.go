// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import "errors"

// ErrLineParentFixed is returned when a link change would move a line to
// another parent, take it from its parent, or give it two parents.
var ErrLineParentFixed = errors.New("a line stays with its parent")

// ErrFieldNotFound is returned for a delete of a field that does not exist
// or is already deleted.
var ErrFieldNotFound = errors.New("the field was not found")

// ErrFieldUsedByRules is returned for a delete of a field a table rule sets
// or reads.
var ErrFieldUsedByRules = errors.New("the field is used by a table rule")

// TableUsedByRulesError is returned for a delete of a table a table rule
// uses; it names the table whose rule it is and the field the rule sets.
type TableUsedByRulesError struct {
	Table string
	Field string
}

func (e *TableUsedByRulesError) Error() string {
	return "the table is used by a rule of table " + e.Table
}

// MaxDocumentDepth is how many rounds a document's save takes to work out
// its rows, one level of lines a round.
const MaxDocumentDepth = 5

// WorkspaceTableRules are the rules a table keeps whatever saves its rows:
// the table it holds the lines of, if any, and its totals, numbering,
// fetched values and name.
type WorkspaceTableRules struct {
	TableID        string     `json:"table_id"`
	WorkspaceID    string     `json:"workspace_id"`
	LinesOfTableID string     `json:"lines_of_table_id"`
	LinesLinkField string     `json:"lines_link_field"`
	Rules          TableRules `json:"rules"`
	// ConvertedAt is when the table was last made the lines of its parent,
	// with what that conversion found; a table converted once is never
	// converted again on its own.
	ConvertedAt int64                `json:"converted_at,omitempty"`
	Conversion  *LinesConvertPreview `json:"conversion,omitempty"`
	UpdatedAt   int64                `json:"updated_at"`
}

// AppSectionRules are the rules an app section kept itself before its table
// kept them, as an older schema's columns hold them.
type AppSectionRules struct {
	SectionID   string
	SectionName string
	SectionType string
	AppName     string
	WorkspaceID string
	TableID     string
	// NameFillSectionID is "" when the section names no row; the section of
	// NameFillTableID names it from NameFillField.
	NameFillSectionID string
	NameFillTableID   string
	NameFillField     string
	AutoNumber        *TableAutoNumber
	FetchFrom         []TableFetchRule
	Totals            []AppSectionTotal
}

// AppSectionTotal is a section's total over the rows of SourceTableID that
// a section of SourceType adds.
type AppSectionTotal struct {
	TargetField   string
	SourceTableID string
	SourceType    string
	SourceField   string
	Op            string
}

// AppLinePair is a table an app adds lines to, from a repeating section, and
// the table its form section adds their parent to.
type AppLinePair struct {
	AppID         string
	WorkspaceID   string
	TableID       string
	ParentTableID string
	// FilledAsForm is set when a form section of some app adds rows to the
	// table itself, so its rows may be records of their own.
	FilledAsForm bool
}

type TableRules struct {
	Totals     []TableTotalRule `json:"totals,omitempty"`
	AutoNumber *TableAutoNumber `json:"auto_number,omitempty"`
	FetchFrom  []TableFetchRule `json:"fetch_from,omitempty"`
	SetFields  []TableSetField  `json:"set_fields,omitempty"`
	NameFrom   *TableNameFrom   `json:"name_from,omitempty"`
	// FromApps is what moving the apps' section rules to the table found;
	// a save of the rules keeps it.
	FromApps *AppRulesMove `json:"from_apps,omitempty"`
}

// TableNameFrom names a row that has no name after Field, or after the name
// of the record Field picks when it is a link.
type TableNameFrom struct {
	Field string `json:"field"`
}

// AppRulesMove is when the rules apps kept on their sections moved to the
// table, and the ones that did not.
type AppRulesMove struct {
	MovedAt   int64              `json:"moved_at"`
	Conflicts []AppRulesConflict `json:"conflicts,omitempty"`
}

// AppRulesConflict is an app section's rule the move left out, and why:
// AppRulesDiffer, AppRulesTableKept, AppRulesNotLines or
// AppRulesOtherSection.
type AppRulesConflict struct {
	Kind    string `json:"kind"`
	App     string `json:"app"`
	Section string `json:"section"`
	Summary string `json:"summary"`
	Reason  string `json:"reason"`
}

const (
	// AppRulesDiffer: apps differ on the rule and the table had none.
	AppRulesDiffer = "differ"
	// AppRulesTableKept: the table already had its own rule.
	AppRulesTableKept = "table_kept"
	// AppRulesNotLines: a total over rows that could not be made lines.
	AppRulesNotLines = "not_lines"
	// AppRulesOtherSection: a name filled from another section's row.
	AppRulesOtherSection = "other_section"
)

// TableSetField sets a built-in date of every row, its start or due date,
// to the day Formula gives.
type TableSetField struct {
	Field   string      `json:"field"`
	Formula FormulaSpec `json:"formula"`
}

// SetFieldTargets are the fields a TableSetField may set.
var SetFieldTargets = []string{"start_date", "due_date"}

// SetFieldPreview is the day a TableSetField gives one of the table's rows;
// Day is "" for none.
type SetFieldPreview struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Day  string `json:"day"`
}

// TableTotalRule sets TargetField of a parent row to Op over SourceField of
// its lines in LinesTableID.
type TableTotalRule struct {
	TargetField  string `json:"target_field"`
	LinesTableID string `json:"lines_table_id"`
	SourceField  string `json:"source_field"`
	Op           string `json:"op"`
}

type TableAutoNumber struct {
	Field   string `json:"field"`
	Prefix  string `json:"prefix"`
	Padding int    `json:"padding"`
}

// TableFetchRule fills Field from column Col of the record picked in
// LinkField.
type TableFetchRule struct {
	Field     string `json:"field"`
	LinkField string `json:"link_field"`
	Col       string `json:"col"`
}

// TableRulesView is what the table settings show: the table's rules, the
// tables marked as its lines, and its link fields a lines mark may use.
type TableRulesView struct {
	Rules WorkspaceTableRules `json:"rules"`
	// LinesNow counts the table's lines as they are when the view is read,
	// where Rules.Conversion is what the one conversion found; it is set for
	// a table marked as lines.
	LinesNow    *LinesNow             `json:"lines_now,omitempty"`
	LinesTables []WorkspaceTableRules `json:"lines_tables"`
	LinkFields  []TableLinkField      `json:"link_fields"`
}

// LinesNow is how many live rows a table of lines holds, and how many of them
// have no parent.
type LinesNow struct {
	Lines    int `json:"lines"`
	NoParent int `json:"no_parent"`
}

type TableLinkField struct {
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	TargetTableID string `json:"target_table_id"`
	// Single is set for a link to one record, the only kind a fetch or a
	// name may go through.
	Single bool `json:"single"`
}

// RowsDelete is rows of another table that a delete takes with it.
type RowsDelete struct {
	TableID   string
	TableName string
	TaskIDs   []string
	Cascades  []DeleteCascade
}

// LinePosition is a line's parent row and its place among the parent's
// lines, from 1.
type LinePosition struct {
	RowID    string
	TableID  string
	ParentID string
	Position int
}

// LinesQuery names what a lines conversion reads: the lines table, its
// parent table and the junction of the link field between them.
type LinesQuery struct {
	TableID         string
	TableName       string
	ParentTableID   string
	ParentTableName string
	LinkTableID     string
	LinkTableName   string
	SourceFields    []string
	TargetFields    []string
}

// LinesSnapshot is a lines table as a conversion finds it.
type LinesSnapshot struct {
	Lines     []LineRow
	Parents   map[string]LineRow
	Linked    map[string][]string
	Submitted map[string][]string
	Positions map[string]LinePosition
}

type LineRow struct {
	ID        string
	Name      string
	CreatedAt int64
	Values    map[string]string
}

// LinesConversionWrite is what applying a conversion writes, in batches.
type LinesConversionWrite struct {
	Query     LinesQuery
	Positions []LinePosition
	// NewLinks are lines whose parent came from the app's submissions only,
	// by line id.
	NewLinks map[string]string
	Totals   map[string]map[string]string
	Rules    []WorkspaceTableRules
}

// LinesConvertRequest marks a table as the lines of another.
type LinesConvertRequest struct {
	LinesOfTableID string `json:"lines_of_table_id"`
	LinkField      string `json:"link_field"`
}

type LinesConvertPreview struct {
	Lines              int                `json:"lines"`
	Placed             int                `json:"placed"`
	NoParent           []LineProblem      `json:"no_parent"`
	NoParentCount      int                `json:"no_parent_count"`
	TwoParents         []LineProblem      `json:"two_parents"`
	TwoParentsCount    int                `json:"two_parents_count"`
	ChangedTotals      []LinesTotalChange `json:"changed_totals"`
	ChangedTotalsCount int                `json:"changed_totals_count"`
	// Took is how long the preview or the conversion took, in milliseconds.
	Took int64 `json:"took_ms"`
}

type LineProblem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LinesTotalChange struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Field string `json:"field"`
	Old   string `json:"old"`
	New   string `json:"new"`
}
