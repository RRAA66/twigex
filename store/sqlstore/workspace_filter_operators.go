// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package sqlstore

import (
	"strings"

	"github.com/twigex/twigex/model"
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// storedNumberPattern is what a number kept as text looks like. Text that is
// not one is left out of a comparison, not read as zero.
const storedNumberPattern = `'^-?[0-9]+(\.[0-9]+)?$'`

// textCondition matches a value held as text, on an expression the caller
// gives: a column, or any other SQL that works out text. It returns an empty
// filter for an operator that is not a text one.
func textCondition(expr, op, value string) model.SQLFilter {
	escaped := likeEscaper.Replace(value)

	switch op {
	case model.FilterOpContains:
		return model.SQLFilter{SQL: expr + " LIKE ?", Args: []any{"%" + escaped + "%"}}
	case model.FilterOpNotContains:
		return model.SQLFilter{SQL: "(" + expr + " NOT LIKE ? OR " + expr + " IS NULL)", Args: []any{"%" + escaped + "%"}}
	case model.FilterOpStartsWith:
		return model.SQLFilter{SQL: expr + " LIKE ?", Args: []any{escaped + "%"}}
	case model.FilterOpEndsWith:
		return model.SQLFilter{SQL: expr + " LIKE ?", Args: []any{"%" + escaped}}
	}

	return model.SQLFilter{}
}

var numberComparisons = map[string]string{
	model.FilterOpGreater:   ">",
	model.FilterOpGreaterEq: ">=",
	model.FilterOpLess:      "<",
	model.FilterOpLessEq:    "<=",
}

// numberCondition compares a number on an expression the caller gives. With
// text set the expression holds the number as text, as a calculated field
// does. low is the value, and for between the lower end, with high the upper.
// A value that is not a number matches nothing. It returns an empty filter
// for an operator that is not a number one.
func numberCondition(expr string, text bool, op, low, high string) model.SQLFilter {
	isBetween := op == model.FilterOpBetween
	comparison, isComparison := numberComparisons[op]
	if !isBetween && !isComparison {
		return model.SQLFilter{}
	}

	noMatch := model.SQLFilter{SQL: "1 = 0"}
	low, ok := model.FilterNumber(low)
	if !ok {
		return noMatch
	}

	number := expr
	guard := ""
	if text {
		number = "CAST(" + expr + " AS DECIMAL(30,6))"
		guard = expr + " REGEXP " + storedNumberPattern + " AND "
	}

	const bound = "CAST(? AS DECIMAL(30,6))"
	if !isBetween {
		return model.SQLFilter{SQL: "(" + guard + number + " " + comparison + " " + bound + ")", Args: []any{low}}
	}

	high, ok = model.FilterNumber(high)
	if !ok {
		return noMatch
	}

	return model.SQLFilter{
		SQL:  "(" + guard + number + " BETWEEN LEAST(" + bound + ", " + bound + ") AND GREATEST(" + bound + ", " + bound + "))",
		Args: []any{low, high, low, high},
	}
}

var dayComparisons = map[string]string{
	model.FilterOpBefore:     "<",
	model.FilterOpAfter:      ">",
	model.FilterOpOnOrBefore: "<=",
	model.FilterOpOnOrAfter:  ">=",
}

// dayCondition compares a day on an expression the caller gives. first is
// the day, and for between the earlier end, with last the later one. A value
// that is not a day matches nothing. It returns an empty filter for an
// operator that is not a day one.
func dayCondition(expr, op, first, last string) model.SQLFilter {
	comparison, isComparison := dayComparisons[op]
	if !isComparison && op != model.FilterOpBetween {
		return model.SQLFilter{}
	}

	noMatch := model.SQLFilter{SQL: "1 = 0"}
	first, ok := model.FilterDay(first)
	if !ok {
		return noMatch
	}

	if isComparison {
		return model.SQLFilter{SQL: expr + " " + comparison + " ?", Args: []any{first}}
	}

	last, ok = model.FilterDay(last)
	if !ok {
		return noMatch
	}

	if last < first {
		first, last = last, first
	}

	return model.SQLFilter{SQL: "(" + expr + " >= ? AND " + expr + " <= ?)", Args: []any{first, last}}
}

// operatorCondition is the condition for an operator beyond is, is not and
// is set, on a column of the kind its header says. It reports false for any
// other operator.
func operatorCondition(col string, header *model.WorkspaceHeaders, f model.Filter) (model.SQLFilter, bool) {
	// A rollup is worked out when the rows are read, so its column holds nothing to compare.
	if header.Formula != nil && header.Formula.Type == model.FormulaRollup {
		return model.SQLFilter{}, false
	}

	op := strings.ToLower(f.Operator)
	kind := header.FilterKind()
	if !kind.TakesFilterOperator(op) {
		return model.SQLFilter{}, false
	}

	var cond model.SQLFilter
	switch kind {
	case model.FilterKindText:
		cond = textCondition(col, op, f.Value)
	case model.FilterKindNumber:
		cond = numberCondition(col, false, op, f.Value, f.Value2)
	case model.FilterKindDate:
		cond = dayCondition(col, op, f.Value, f.Value2)
	case model.FilterKindCalculated:
		cond = textCondition(col, op, f.Value)
		if cond.SQL == "" && header.Typed {
			cond = numberCondition(strings.TrimSuffix(col, header.Name+"`")+model.TypedColumn(header.Name)+"`", false, op, f.Value, f.Value2)
		} else if cond.SQL == "" {
			cond = numberCondition(col, true, op, f.Value, f.Value2)
		}
	}

	return cond, cond.SQL != ""
}
