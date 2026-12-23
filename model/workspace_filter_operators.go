// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// The operators a grid filter condition can use. is, is_not, is_set and
// is_not_set work on every field; the rest depend on what the field holds.
const (
	FilterOpIs          = "is"
	FilterOpIsNot       = "is_not"
	FilterOpIsSet       = "is_set"
	FilterOpIsNotSet    = "is_not_set"
	FilterOpContains    = "contains"
	FilterOpNotContains = "not_contains"
	FilterOpStartsWith  = "starts_with"
	FilterOpEndsWith    = "ends_with"
	FilterOpGreater     = "greater_than"
	FilterOpGreaterEq   = "greater_or_equal"
	FilterOpLess        = "less_than"
	FilterOpLessEq      = "less_or_equal"
	FilterOpBetween     = "between"
	FilterOpBefore      = "before"
	FilterOpAfter       = "after"
	FilterOpOnOrBefore  = "on_or_before"
	FilterOpOnOrAfter   = "on_or_after"
)

var (
	basicFilterOperators  = []string{FilterOpIs, FilterOpIsNot, FilterOpIsSet, FilterOpIsNotSet}
	textFilterOperators   = []string{FilterOpContains, FilterOpNotContains, FilterOpStartsWith, FilterOpEndsWith}
	numberFilterOperators = []string{FilterOpGreater, FilterOpGreaterEq, FilterOpLess, FilterOpLessEq, FilterOpBetween}
	dateFilterOperators   = []string{FilterOpBefore, FilterOpAfter, FilterOpOnOrBefore, FilterOpOnOrAfter, FilterOpBetween}
)

// FilterKind is what a field holds, as far as the operators it takes go.
type FilterKind string

const (
	FilterKindOther      FilterKind = "other"
	FilterKindText       FilterKind = "text"
	FilterKindNumber     FilterKind = "number"
	FilterKindDate       FilterKind = "date"
	FilterKindCalculated FilterKind = "calculated"
)

// FilterKind tells which operators the field takes. A calculated field is
// stored as text whatever it works out, so it takes those of text and number,
// unless it is a rollup known to give a date or text.
func (h WorkspaceHeaders) FilterKind() FilterKind {
	if h.LinkedID != "" || h.ParentTableID != "" || h.SingleSelect {
		return FilterKindOther
	}

	switch h.HeaderUsage {
	case "calculations":
		switch h.RollupResult {
		case "date":
			return FilterKindDate
		case "text":
			return FilterKindText
		}

		return FilterKindCalculated
	case "bool", "status", "single select", "assignee", "default_assignee", "link", "master link", "file":
		return FilterKindOther
	}

	switch strings.ToUpper(h.HeaderType) {
	case "DATE":
		return FilterKindDate
	case "DECIMAL", "NUMERIC", "INT", "BIGINT", "SMALLINT", "MEDIUMINT", "FLOAT", "DOUBLE":
		if h.HeaderUsage == "default_date" {
			return FilterKindOther
		}

		return FilterKindNumber
	case "TEXT", "VARCHAR", "CHAR", "LONGTEXT", "MEDIUMTEXT", "TINYTEXT":
		return FilterKindText
	}

	return FilterKindOther
}

// TakesFilterOperator reports whether a field of this kind can be filtered
// with the operator.
func (k FilterKind) TakesFilterOperator(op string) bool {
	op = strings.ToLower(op)
	if slices.Contains(basicFilterOperators, op) {
		return true
	}

	switch k {
	case FilterKindText:
		return slices.Contains(textFilterOperators, op)
	case FilterKindNumber:
		return slices.Contains(numberFilterOperators, op)
	case FilterKindDate:
		return slices.Contains(dateFilterOperators, op)
	case FilterKindCalculated:
		return slices.Contains(textFilterOperators, op) || slices.Contains(numberFilterOperators, op)
	}

	return false
}

var filterNumberPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// FilterNumber returns the number a filter value holds, without spaces, or
// false when the value is not a plain number.
func FilterNumber(value string) (string, bool) {
	value = strings.TrimSpace(value)

	return value, filterNumberPattern.MatchString(value)
}

// FilterDay returns the day a filter value holds, or false when it is not a
// date written as year-month-day.
func FilterDay(value string) (string, bool) {
	value = strings.TrimSpace(value)
	_, err := time.Parse(time.DateOnly, value)

	return value, err == nil
}

// FilterConditionError names what is wrong with a condition: its operator or
// its value.
type FilterConditionError struct {
	Field    string
	Operator string
	Value    bool
}

func (e *FilterConditionError) Error() string {
	if e.Value {
		return "filter on " + e.Field + " has a value " + e.Operator + " cannot use"
	}

	return "filter on " + e.Field + " cannot use the operator " + e.Operator
}

// CheckFilterCondition reports why a condition on a field of the table
// cannot be run: an operator the field does not take, or a value the
// operator cannot read. A condition on a field the table does not have is
// left to the query, which skips it.
func CheckFilterCondition(f Filter, headers []WorkspaceHeaders) *FilterConditionError {
	if f.Operator == "" {
		return nil
	}

	var header *WorkspaceHeaders
	for i := range headers {
		if headers[i].Name == f.Field {
			header = &headers[i]

			break
		}
	}

	if header == nil {
		return nil
	}

	name := header.DisplayName
	if name == "" {
		name = header.Name
	}

	op := strings.ToLower(f.Operator)
	if !header.FilterKind().TakesFilterOperator(op) {
		return &FilterConditionError{Field: name, Operator: f.Operator}
	}

	if !slices.Contains(numberFilterOperators, op) && !slices.Contains(dateFilterOperators, op) {
		return nil
	}

	valid := FilterNumber
	if header.FilterKind() == FilterKindDate {
		valid = FilterDay
	}

	values := []string{f.Value}
	if op == FilterOpBetween {
		values = append(values, f.Value2)
	}

	for _, v := range values {
		if _, ok := valid(v); !ok {
			return &FilterConditionError{Field: name, Operator: f.Operator, Value: true}
		}
	}

	return nil
}

// CheckFilters runs CheckFilterCondition over every condition of the payload.
func (p FilterPayload) CheckFilters(headers []WorkspaceHeaders) *FilterConditionError {
	for _, f := range p.FlatFilters {
		if err := CheckFilterCondition(f, headers); err != nil {
			return err
		}
	}

	for _, g := range p.Groups {
		for _, f := range g.Filters {
			if err := CheckFilterCondition(f, headers); err != nil {
				return err
			}
		}
	}

	return nil
}
