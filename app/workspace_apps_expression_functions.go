// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"math"
	"strings"
	"time"
)

// The functions here are the ones added after the first set, each mirrored in
// expressionParser.js and covered by the shared vectors.

// exprExtraFunctions is IFERROR to SUBSTITUTE in BUILTIN_FUNCTIONS in
// expressionParser.js.
func exprExtraFunctions() map[string]exprFunction {
	return map[string]exprFunction{
		"IFERROR":     exprIfError,
		"ISBLANK":     exprIsBlank,
		"SWITCH":      exprSwitch,
		"MOD":         exprMod,
		"INT":         exprInt,
		"FLOOR":       exprMultipleFn(false),
		"CEILING":     exprMultipleFn(true),
		"VALUE":       exprValueFn,
		"DATEADD":     exprDateAdd,
		"WORKDAY":     exprWorkday,
		"NETWORKDAYS": exprNetworkdays,
		"FIND":        exprFind,
		"SUBSTITUTE":  exprSubstitute,
	}
}

func exprIfError(args []interface{}, _ []*exprNode) interface{} {
	if _, failed := exprArg(args, 0).(exprError); failed {
		return exprArg(args, 1)
	}

	return exprArg(args, 0)
}

func exprIsBlank(args []interface{}, _ []*exprNode) interface{} {
	return exprArg(args, 0) == nil
}

// exprSwitch gives #VALUE! where nothing matches and no default is given, as
// there is no #N/A value.
func exprSwitch(args []interface{}, _ []*exprNode) interface{} {
	if len(args) < 3 {
		return exprValue
	}

	if err, failed := args[0].(exprError); failed {
		return err
	}

	rest := args[1:]
	for len(rest) >= 2 {
		_, failed := rest[0].(exprError)
		if !failed && exprCompare(args[0], rest[0]) == 0 {
			return rest[1]
		}

		rest = rest[2:]
	}

	if len(rest) == 1 {
		return rest[0]
	}

	return exprValue
}

func exprMod(args []interface{}, _ []*exprNode) interface{} {
	return exprBinary("%", exprArg(args, 0), exprArg(args, 1))
}

func exprInt(args []interface{}, _ []*exprNode) interface{} {
	n, err := exprToNum(exprArg(args, 0))
	if err != "" {
		return err
	}

	return math.Floor(exprPrecision15(n))
}

// exprMultipleFn is FLOOR or CEILING to a multiple of the significance, 1
// when left out. A positive number with a negative significance is #NUM!;
// a zero significance gives 0 for CEILING and #DIV/0! for FLOOR.
func exprMultipleFn(ceiling bool) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		n, errN := exprToNum(exprArg(args, 0))
		sig, errSig := 1.0, exprError("")
		if len(args) > 1 {
			sig, errSig = exprToNum(args[1])
		}

		if err := firstExprError(errN, errSig); err != "" {
			return err
		}

		if sig == 0 {
			if ceiling {
				return 0.0
			}

			return exprDiv0
		}

		if n > 0 && sig < 0 {
			return exprNum
		}

		steps := exprPrecision15(n / sig)
		if ceiling {
			steps = math.Ceil(steps)
		} else {
			steps = math.Floor(steps)
		}

		return exprPrecision15(steps * sig)
	}
}

// exprValueFn reads text as a number the way a typed value is read; a
// yes/no is not one.
func exprValueFn(args []interface{}, _ []*exprNode) interface{} {
	if _, isBool := exprArg(args, 0).(bool); isBool {
		return exprValue
	}

	n, err := exprToNum(exprArg(args, 0))
	if err != "" {
		return err
	}

	return n
}

// exprAddMonths is EDATE: the day is kept, or the last day of the month
// where it has fewer.
func exprAddMonths(d time.Time, months float64) interface{} {
	if math.Abs(months) > 120000 {
		return exprNum
	}

	d = d.In(time.Local)
	total := d.Year()*12 + int(d.Month()) - 1 + int(months)
	year := int(math.Floor(float64(total) / 12))
	month := total - year*12 + 1
	if year < 1900 || year > 9999 {
		return exprNum
	}

	last := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.Local).Day()
	day := min(d.Day(), last)

	return time.Date(year, time.Month(month), day, d.Hour(), d.Minute(), d.Second(), d.Nanosecond(), time.Local)
}

func exprDateAdd(args []interface{}, _ []*exprNode) interface{} {
	d, errD := exprToDate(exprArg(args, 0))
	n, errN := exprToNum(exprArg(args, 1))
	unit, errUnit := "days", exprError("")
	if exprArg(args, 2) != nil {
		unit, errUnit = exprToText(args[2])
	}

	if err := firstExprError(errD, errN, errUnit); err != "" {
		return err
	}

	switch exprUnit(unit) {
	case "days", "day":
		return exprAddDays(d, n)
	case "months", "month":
		return exprAddMonths(d, math.Trunc(n))
	case "years", "year":
		return exprAddMonths(d, math.Trunc(n)*12)
	}

	return exprNum
}

// exprDayNumber is the day of a date on the wall clock, counted from
// 1970-01-01.
func exprDayNumber(t time.Time) int {
	t = t.In(time.Local)

	return int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// exprIsWorkday takes a day number: 1970-01-01 was a Thursday.
func exprIsWorkday(day int) bool {
	weekday := ((day % 7) + 7 + 4) % 7

	return weekday != 0 && weekday != 6
}

// exprWorkday moves by working days, Monday to Friday. From a weekend day
// the move starts from the working day it leads away from, so Saturday plus
// one is Monday and Saturday minus one is Friday.
func exprWorkday(args []interface{}, _ []*exprNode) interface{} {
	d, errD := exprToDate(exprArg(args, 0))
	days, errDays := exprWholeArg(args, 1, 0)
	if err := firstExprError(errD, errDays); err != "" {
		return err
	}

	if days == 0 {
		return d
	}

	if math.Abs(days) > 3700000 {
		return exprNum
	}

	step := 1
	if days < 0 {
		step = -1
	}

	day := exprDayNumber(d)
	for !exprIsWorkday(day) {
		day -= step
	}

	remaining := int(math.Abs(days))
	moved := remaining / 5 * 7 * step
	day += moved
	for range remaining % 5 {
		day += step
		for !exprIsWorkday(day) {
			day += step
		}
	}

	return exprAddDays(d, float64(day-exprDayNumber(d)))
}

// exprNetworkdays counts Monday to Friday days from the start to the end,
// both included, and is negative when the end is first.
func exprNetworkdays(args []interface{}, _ []*exprNode) interface{} {
	start, errS := exprToDate(exprArg(args, 0))
	end, errE := exprToDate(exprArg(args, 1))
	if err := firstExprError(errS, errE); err != "" {
		return err
	}

	from, to := exprDayNumber(start), exprDayNumber(end)
	sign := 1.0
	if to < from {
		from, to = to, from
		sign = -1
	}

	size := to - from + 1
	count := size / 7 * 5
	for i := range size % 7 {
		if exprIsWorkday(from + size/7*7 + i) {
			count++
		}
	}

	return sign * float64(count)
}

// exprFind is a case-sensitive search, in UTF-16 units as the screen counts
// them. Not found, and a start past the end, are #VALUE!.
func exprFind(args []interface{}, _ []*exprNode) interface{} {
	needle, errNeedle := exprToText(exprArg(args, 0))
	text, errText := exprToText(exprArg(args, 1))
	start, errStart := exprWholeArg(args, 2, 1)
	if err := firstExprError(errNeedle, errText, errStart); err != "" {
		return err
	}

	size := utf16Len(text)
	if start < 1 || start > float64(size) {
		return exprValue
	}

	tail := utf16Slice(text, int(start)-1, size)
	at := strings.Index(tail, needle)
	if at < 0 {
		return exprValue
	}

	return start + float64(utf16Len(tail[:at]))
}

// exprSubstitute replaces every match of old, or only the nth when it is
// given. An empty old leaves the text as it is.
func exprSubstitute(args []interface{}, _ []*exprNode) interface{} {
	text, errText := exprToText(exprArg(args, 0))
	old, errOld := exprToText(exprArg(args, 1))
	repl, errRepl := exprToText(exprArg(args, 2))
	nth, errNth := exprWholeArg(args, 3, 0)
	if err := firstExprError(errText, errOld, errRepl, errNth); err != "" {
		return err
	}

	if len(args) > 3 && nth < 1 {
		return exprValue
	}

	if old == "" {
		return text
	}

	if len(args) <= 3 {
		grown := strings.Count(text, old) * (utf16Len(repl) - utf16Len(old))
		if utf16Len(text)+grown > exprMaxResultUnits {
			return exprValue
		}

		return strings.ReplaceAll(text, old, repl)
	}

	from := 0
	for i := 1.0; i <= nth; i++ {
		at := strings.Index(text[from:], old)
		if at < 0 {
			return text
		}

		if i == nth {
			return text[:from+at] + repl + text[from+at+len(old):]
		}

		from += at + len(old)
	}

	return text
}
