// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/twigex/twigex/model"
)

// appFormula is a calculation field's formula as the builder saves it: a
// function over its arguments, or an advanced expression.
type appFormula struct {
	Type   string             `json:"type"`
	Source string             `json:"source"`
	Name   string             `json:"name"`
	Args   []model.FormulaArg `json:"args"`
}

// appCalculation works a calculation field out from a row's answers, as
// evaluateFormulaForRow in formulas.js does. ok is false where the server
// does not work it out, an expression naming what does not exist: the row is then left without it, as a row added in the grid is,
// and the grid works it out on screen. fields are the section's fields.
func appCalculation(formula interface{}, fields []model.WorkspaceAppSectionField, answers map[string]interface{}) (value string, ok bool) {
	spec, ok := parseAppFormula(formula)
	if !ok {
		return "", false
	}

	return appCalculationOf(spec, fields, answers)
}

func parseAppFormula(formula interface{}) (appFormula, bool) {
	var spec appFormula
	raw, err := json.Marshal(formula)
	if err != nil {
		return spec, false
	}

	return spec, json.Unmarshal(raw, &spec) == nil
}

// appCalculationOf is appCalculation for a formula already read, so that a
// table's rows do not read it again for each.
func appCalculationOf(spec appFormula, fields []model.WorkspaceAppSectionField, answers map[string]interface{}) (value string, ok bool) {
	if spec.Type == "expression" {
		return appExpression(spec.Source, fields, answers)
	}

	result, ok := appFormulaValue(spec, answers, time.Local, time.Now(), false)
	if !ok {
		return "", false
	}

	if dateFunctions[strings.ToUpper(spec.Name)] {
		return exprResultText(result), true
	}

	if n, isNumber := result.(float64); isNumber {
		result = exprPrecision15(n)
	}

	return formulaText(result), true
}

// appFormulaValue works a Simple calculation out as a value: a number, a
// date, a truth, a text or "" for none, with the JavaScript rules of
// formulas.js. Dates are read and made in loc at now. js has the texts written
// and counted as JavaScript does (the submissions export's rules): 1e-7 as it
// is, and a character beyond the basic plane as two. ok is false where the
// server does not work the function out.
func appFormulaValue(spec appFormula, answers map[string]interface{}, loc *time.Location, now time.Time, js bool) (interface{}, bool) {
	if spec.Name == "" {
		return "", false
	}

	args, readsFields := formulaArgs(spec, answers)
	name := strings.ToUpper(spec.Name)
	switch name {
	case "SUM", "AVERAGE", "MIN", "MAX", "PRODUCT":
		// An aggregate over no fields holds a value typed into the grid.
		if !readsFields {
			return "", false
		}

		return aggregateFormula(name, args), true
	}

	if dateFunctions[name] {
		return dateCalc{loc: loc, now: now}.value(name, args), true
	}

	return scalarFormula(name, args, js)
}

func formulaArgs(spec appFormula, answers map[string]interface{}) (args []interface{}, readsFields bool) {
	args = make([]interface{}, len(spec.Args))
	for i, arg := range spec.Args {
		switch arg.Type {
		case "field":
			name := stripFormulaQuotes(arg.Value)
			args[i] = answers[name]
			readsFields = readsFields || strings.TrimSpace(name) != ""
		case "const":
			args[i] = stripFormulaQuotes(arg.Value)
		}
	}

	return args, readsFields
}

// dateFunctions are the Simple calculations that read or make dates.
var dateFunctions = map[string]bool{
	"TODAY": true, "NOW": true, "DATE": true, "YEAR": true,
	"MONTH": true, "DAY": true, "DATEDIF": true, "WEEKDAY": true,
	"DATEADD": true, "WORKDAY": true, "NETWORKDAYS": true,
}

// dateFormulaValue works a date function out in the server's timezone, as an
// Advanced calculation is. It is a number or a date, or "" where an argument
// is not a date.
func dateFormulaValue(spec appFormula, answers map[string]interface{}) interface{} {
	args, _ := formulaArgs(spec, answers)

	return dateCalc{loc: time.Local, now: time.Now()}.value(strings.ToUpper(spec.Name), args)
}

func appExpression(source string, fields []model.WorkspaceAppSectionField, answers map[string]interface{}) (string, bool) {
	result, ok := appExpressionValue(source, fields, answers)
	if !ok {
		return "", false
	}

	return exprResultText(result), true
}

func appExpressionValue(source string, fields []model.WorkspaceAppSectionField, answers map[string]interface{}) (interface{}, bool) {
	known := make(map[string]bool, len(fields))
	for _, f := range fields {
		known[f.HeaderName] = true
	}

	result, ok := evaluateAppExpression(source, func(name string) (interface{}, bool) {
		value, answered := answers[name]
		if answered && value == nil {
			return exprNull{}, known[name]
		}

		return value, known[name]
	})
	if !ok {
		return nil, false
	}

	return result, true
}

// formExpression works a form's Advanced calculation out for the submissions
// export with the app's evaluator; the row's columns are the fields it may
// name. A number shows rounded to two decimals and a date as a day, as the
// submissions page shows them.
func formExpression(source string, row map[string]any) string {
	fields := make([]model.WorkspaceAppSectionField, 0, len(row))
	for name := range row {
		fields = append(fields, model.WorkspaceAppSectionField{HeaderName: name})
	}

	result, ok := appExpressionValue(source, fields, row)
	if !ok {
		return ""
	}

	switch v := result.(type) {
	case float64, time.Time:
		return formatCalcValue(v)
	}

	return exprResultText(result)
}

// exprResultText is the text the app shows for an expression's result.
func exprResultText(v interface{}) string {
	switch val := v.(type) {
	case float64:
		return jsNumberString(exprPrecision15(val))
	case time.Time:
		return exprDateText(val)
	case exprError:
		return string(val)
	}

	text, _ := exprToText(v)

	return text
}

func aggregateFormula(name string, args []interface{}) interface{} {
	var nums []float64
	for _, a := range args {
		if n, ok := formulaNumber(a); ok {
			nums = append(nums, n)
		}
	}

	if len(nums) == 0 {
		switch name {
		case "SUM", "AVERAGE":
			return float64(0)
		default:
			return ""
		}
	}

	result := nums[0]
	for _, n := range nums[1:] {
		switch name {
		case "SUM", "AVERAGE":
			result += n
		case "PRODUCT":
			result *= n
		case "MIN":
			result = math.Min(result, n)
		case "MAX":
			result = math.Max(result, n)
		}
	}

	if name == "AVERAGE" {
		result /= float64(len(nums))
	}

	return result
}

func scalarFormula(name string, args []interface{}, js bool) (interface{}, bool) {
	text := formulaText
	if js {
		text = exportText
	}

	arg := func(i int) interface{} {
		if i < len(args) {
			return args[i]
		}

		return nil
	}

	switch name {
	case "SUBTRACT":
		// Like SUM, an answer with no number is skipped, so the first number
		// left is the one the rest come off.
		var nums []float64
		for _, a := range args {
			if n, ok := formulaNumber(a); ok {
				nums = append(nums, n)
			}
		}

		if len(nums) == 0 {
			return "", true
		}

		out := nums[0]
		for _, n := range nums[1:] {
			out -= n
		}

		return out, true
	case "DIVIDE":
		// An empty answer is not skipped, as it would change what is divided
		// by: it makes the result empty, as a zero does.
		if len(args) == 0 {
			return "", true
		}

		out, ok := formulaNumber(args[0])
		if !ok {
			return "", true
		}

		for _, a := range args[1:] {
			n, ok := formulaNumber(a)
			if !ok || n == 0 {
				return "", true
			}

			out /= n
		}

		return out, true
	case "ROUND", "ROUNDUP", "ROUNDDOWN":
		n, ok := formulaNumber(arg(0))
		if !ok {
			return "", true
		}

		places := float64(max(0, formulaInt(arg(1), 0)))
		switch name {
		case "ROUNDUP":
			return roundDecimals(n, places, math.Ceil), true
		case "ROUNDDOWN":
			return roundDecimals(n, places, math.Floor), true
		}

		return roundDecimals(n, places, math.Round), true
	case "ABS":
		if n, ok := formulaNumber(arg(0)); ok {
			return math.Abs(n), true
		}

		return "", true
	case "POWER":
		base, okBase := formulaNumber(arg(0))
		exp, okExp := formulaNumber(arg(1))
		if okBase && okExp {
			return math.Pow(base, exp), true
		}

		return "", true
	case "TAX_TOTAL", "TAX_AMOUNT":
		qty, okQty := formulaNumber(arg(0))
		price, okPrice := formulaNumber(arg(1))
		rate, okRate := formulaNumber(arg(2))
		if !okQty || !okPrice || !okRate {
			return "", true
		}

		if name == "TAX_TOTAL" {
			return roundDecimals(qty*price*(1+rate/100), 2, math.Round), true
		}

		return roundDecimals(qty*price*(rate/100), 2, math.Round), true
	case "IF":
		if formulaTruthy(arg(0)) {
			return arg(1), true
		}

		return arg(2), true
	case "AND", "OR":
		for _, a := range args {
			if formulaTruthy(a) == (name == "OR") {
				return name == "OR", true
			}
		}

		return name == "AND", true
	case "NOT":
		return !formulaTruthy(arg(0)), true
	case "JOIN":
		// The first argument is the separator, as TEXTJOIN takes it, and an
		// empty field is left out.
		if len(args) == 0 {
			return "", true
		}

		joined := exprTextJoin(append([]interface{}{args[0], true}, args[1:]...), nil)
		if _, failed := joined.(exprError); failed {
			return "", true
		}

		return joined, true
	case "CONCATENATE":
		var b strings.Builder
		for _, a := range args {
			b.WriteString(text(a))
		}

		return b.String(), true
	}

	return textFormula(name, text(arg(0)), arg, js)
}

func textFormula(name, s string, arg func(int) interface{}, js bool) (interface{}, bool) {
	// A text is counted and cut in runes, or in UTF-16 units as JavaScript.
	runes := []rune(s)
	size, cut := len(runes), func(from, to int) string { return string(runes[from:to]) }
	if js {
		units := utf16.Encode(runes)
		size, cut = len(units), func(from, to int) string { return string(utf16.Decode(units[from:to])) }
	}

	switch name {
	case "LEFT":
		n := max(0, formulaInt(arg(1), 1))
		return cut(0, min(n, size)), true
	case "RIGHT":
		n := max(0, formulaInt(arg(1), 1))
		if n == 0 || n >= size {
			return s, true
		}

		return cut(size-n, size), true
	case "MID":
		start := min(max(0, formulaInt(arg(1), 1)-1), size)
		end := min(start+max(0, formulaInt(arg(2), 1)), size)
		return cut(start, end), true
	case "LEN":
		return float64(size), true
	case "TRIM":
		return strings.Join(strings.Fields(s), " "), true
	case "UPPER":
		return strings.ToUpper(s), true
	case "LOWER":
		return strings.ToLower(s), true
	}

	return nil, false
}

var leadingNumber = regexp.MustCompile(`^-?(\d+\.?\d*|\.\d+)`)

// formulaNumber reads a value as toNumber in formulas.js does: the first
// comma is a decimal point, anything but digits, points and minus signs is
// dropped, and the number is read from the start of what is left.
func formulaNumber(v interface{}) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, !math.IsNaN(val) && !math.IsInf(val, 0)
	case string:
		cleaned := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' || r == '.' || r == '-' {
				return r
			}

			return -1
		}, strings.Replace(val, ",", ".", 1))

		n, err := strconv.ParseFloat(leadingNumber.FindString(cleaned), 64)
		return n, err == nil
	}

	return 0, false
}

// formulaInt reads a count as parseInt(v, 10) || fallback does.
func formulaInt(v interface{}, fallback int) int {
	text := strings.TrimSpace(formulaText(v))
	end := 0
	if end < len(text) && (text[end] == '-' || text[end] == '+') {
		end++
	}

	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}

	n, err := strconv.Atoi(text[:end])
	if err != nil || n == 0 {
		return fallback
	}

	return n
}

func formulaTruthy(v interface{}) bool {
	switch val := v.(type) {
	case nil:
		return false
	case string:
		return val != ""
	case float64:
		return val != 0 && !math.IsNaN(val)
	case bool:
		return val
	}

	return true
}

// formulaText is a value as String() writes it in formulas.js.
func formulaText(v interface{}) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return ""
		}

		return strconv.FormatFloat(val, 'f', -1, 64)
	}

	return ""
}
