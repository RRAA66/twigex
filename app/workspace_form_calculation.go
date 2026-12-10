// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/twigex/twigex/model"
)

// A calculation is never stored: the browser works it out from the row with
// evaluateFormulaForRow in frontend/src/utils/projects/formulas.js. The
// submissions export works it out with the app's engine (appFormulaValue), so
// the file shows what the submissions page shows.

// formCalculation works formula out from a row read by calculationRow, in the
// user's timezone at now, and shows the result as the page does.
func formCalculation(formula *model.FormulaSpec, row map[string]any, loc *time.Location, now time.Time) string {
	if formula != nil && formula.Type == "expression" {
		return formExpression(formula.Source, row)
	}

	if formula == nil || formula.Name == "" {
		return ""
	}

	result, ok := appFormulaValue(appFormula{Type: formula.Type, Source: formula.Source, Name: formula.Name, Args: formula.Args}, row, loc, now, true)
	if !ok || result == nil || result == "" {
		return ""
	}

	return jsTrim(formatCalcValue(result))
}

// exportText writes an answer into a text as the page's String() does, which
// the export has always shown: 1e+21 and 1e-7 where the grid values write
// every digit.
func exportText(v any) string {
	if v == nil {
		return ""
	}

	return jsString(v)
}

// dateCalc works the date functions out in a timezone at a time.
type dateCalc struct {
	loc *time.Location
	now time.Time
}

// calculationRow reads a row as the page gets it, through JSON, with a picked
// row or option counted by its name.
func calculationRow(row map[string]any) map[string]any {
	var decoded map[string]any
	if b, err := json.Marshal(row); err != nil || json.Unmarshal(b, &decoded) != nil {
		return map[string]any{}
	}

	for name, value := range decoded {
		switch v := value.(type) {
		case []any:
			names := make([]string, len(v))
			for i, item := range v {
				if m, ok := item.(map[string]any); ok && m["name"] != nil {
					names[i] = jsString(m["name"])
				}
			}
			decoded[name] = strings.Join(names, ", ")
		case map[string]any:
			decoded[name] = v["name"]
		}
	}

	return decoded
}

// value works a date function out from its arguments, as formulas.js does:
// a date or a number, or "" where an argument is not a date.
func (c dateCalc) value(fn string, args []any) any {
	arg := func(i int) any {
		if i < len(args) {
			return args[i]
		}

		return nil
	}

	switch fn {
	case "TODAY":
		y, m, d := c.now.In(c.loc).Date()

		return time.Date(y, m, d, 0, 0, 0, 0, c.loc)
	case "NOW":
		return c.now.In(c.loc)
	case "DATE":
		y := jsParseIntOr(arg(0), 0)
		m := jsParseIntOr(arg(1), 1) - 1
		d := jsParseIntOr(arg(2), 1)
		if y >= 0 && y <= 99 {
			y += 1900
		}

		if math.Abs(y) > 275000 || math.Abs(m) > 3e6 || math.Abs(d) > 1e8 {
			return ""
		}

		return time.Date(int(y), time.Month(int(m)+1), int(d), 0, 0, 0, 0, c.loc)
	case "YEAR", "MONTH", "DAY":
		t, ok := c.date(arg(0))
		if !ok {
			return ""
		}

		switch fn {
		case "YEAR":
			return float64(t.Year())
		case "MONTH":
			return float64(t.Month())
		}

		return float64(t.Day())
	case "DATEDIF":
		unit := "D"
		if arg(2) != nil {
			unit = jsString(arg(2))
		}

		unit = stripFormulaQuotes(unit)
		if unit == "" {
			unit = "D"
		}

		if out, ok := c.datedif(arg(0), arg(1), strings.ToUpper(unit)); ok {
			return out
		}

		return ""
	case "DATEADD", "WORKDAY", "NETWORKDAYS":
		out := exprFunctions[fn](args, nil)
		if _, failed := out.(exprError); failed {
			return ""
		}

		return out
	case "WEEKDAY":
		t, ok := c.date(arg(0))
		if !ok {
			return ""
		}

		day := float64(t.Weekday())
		if kind := jsParseIntOr(arg(1), 1); kind == 2 || kind == 3 {
			if day == 0 {
				return float64(7)
			}

			return day
		}

		return day + 1
	}

	return ""
}
func (c dateCalc) datedif(start, end any, unit string) (float64, bool) {
	s, ok := c.date(start)
	if !ok {
		return 0, false
	}

	e, ok := c.date(end)
	if !ok {
		return 0, false
	}

	switch unit {
	case "D":
		// Days are counted on the wall clock, as on the page, so a span over
		// a summer time change is not an hour short or long of its days.
		_, startOffset := s.Zone()
		_, endOffset := e.Zone()
		shift := int64(endOffset-startOffset) * 1000

		return math.Floor(float64(e.UnixMilli()-s.UnixMilli()+shift) / 86400000), true
	case "M":
		months := (e.Year()-s.Year())*12 + int(e.Month()) - int(s.Month())
		if e.Day() < s.Day() {
			months--
		}

		return float64(months), true
	case "Y":
		years := e.Year() - s.Year()
		if e.Month() < s.Month() || (e.Month() == s.Month() && e.Day() < s.Day()) {
			years--
		}

		return float64(years), true
	}

	return 0, false
}

var (
	calcNumberText = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	calcDayText    = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})(?:T00:00:00(?:\.0+)?Z)?$`)
	calcLocalTimes = []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04"}
)

// date reads a value as the page's coerceDate does: a number as seconds, or
// milliseconds from 1e12, and a day as that day at midnight where the user is.
func (c dateCalc) date(v any) (time.Time, bool) {
	if s, ok := v.(string); ok {
		v = stripFormulaQuotes(jsTrim(s))
	}

	switch t := v.(type) {
	case nil:
		return time.Time{}, false
	case time.Time:
		return t.In(c.loc), true
	case bool:
		if t {
			return time.UnixMilli(1).In(c.loc), true
		}

		return time.UnixMilli(0).In(c.loc), true
	case float64:
		return c.fromNumber(t)
	case string:
		if t == "" {
			return time.Time{}, false
		}

		if calcNumberText.MatchString(t) {
			n, _ := strconv.ParseFloat(t, 64)
			return c.fromNumber(n)
		}

		if m := calcDayText.FindStringSubmatch(t); m != nil {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])

			return time.Date(y, time.Month(mo), d, 0, 0, 0, 0, c.loc), true
		}

		if d, err := time.Parse(time.RFC3339Nano, t); err == nil {
			return d.In(c.loc), true
		}

		for _, layout := range calcLocalTimes {
			if d, err := time.ParseInLocation(layout, t, c.loc); err == nil {
				return d, true
			}
		}
	}

	return time.Time{}, false
}

func (c dateCalc) fromNumber(n float64) (time.Time, bool) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return time.Time{}, false
	}

	ms := n
	if n < 1e12 {
		ms = n * 1000
	}

	if math.Abs(ms) > 8.64e15 {
		return time.Time{}, false
	}

	return time.UnixMilli(int64(ms)).In(c.loc), true
}

// formatCalcValue shows a result as the page's formatCellValue does without a field.
func formatCalcValue(v any) string {
	switch t := v.(type) {
	case time.Time:
		day := t.Format("02.01.2006")
		if t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 || t.Nanosecond()/1e6 != 0 {
			return day + t.Format(" 15:04")
		}

		return day
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return jsString(t)
		}

		return jsString(roundDecimals(t, 2, math.Round))
	case nil:
		return ""
	}

	return jsString(v)
}

// roundDecimals rounds as the page's roundDecimals: n to places decimals read
// from its first fifteen digits, so the float 3.50 × 1.21 is 4.24 as on
// paper. round rounds the size, so math.Round rounds a half away from zero.
func roundDecimals(n, places float64, round func(float64) float64) float64 {
	digits := strconv.FormatFloat(math.Abs(n), 'e', 14, 64)
	at := strings.IndexByte(digits, 'e')
	exponent, _ := strconv.ParseFloat(digits[at+1:], 64)

	shifted, _ := strconv.ParseFloat(digits[:at]+"e"+jsNumber(exponent+places), 64)
	if shifted > 1<<53-1 {
		return n
	}

	out := round(shifted) / math.Pow(10, places)
	if n < 0 {
		return -out
	}

	return out
}

// jsString writes a value as JavaScript's String does.
func jsString(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return jsNumber(t)
	}

	return fmt.Sprint(v)
}

func jsNumber(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}

	exp := strconv.FormatFloat(n, 'e', -1, 64)
	at := strings.IndexByte(exp, 'e')
	power, _ := strconv.Atoi(exp[at+1:])
	if power >= -6 && power <= 20 {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}

	sign := "+"
	if power < 0 {
		sign = "-"
		power = -power
	}

	return exp[:at] + "e" + sign + strconv.Itoa(power)
}

var calcIntStart = regexp.MustCompile(`^[+-]?\d+`)

// jsParseInt reads a value as parseInt(value, 10) does.
func jsParseInt(v any) float64 {
	n, err := strconv.ParseFloat(calcIntStart.FindString(jsTrim(jsString(v))), 64)
	if err != nil {
		return math.NaN()
	}

	return n
}

func jsParseIntOr(v any, fallback float64) float64 {
	if n := jsParseInt(v); !math.IsNaN(n) && n != 0 {
		return n
	}

	return fallback
}

func jsTrim(s string) string {
	return strings.TrimSpace(s)
}
