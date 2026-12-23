// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"maps"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The date functions after WEEKDAY, mirrored in expressionParser.js. Spans
// are counted on the wall clock, as DATEDIF counts days, so a change to or
// from summer time does not take or add an hour.

func init() {
	maps.Copy(exprFunctions, map[string]exprFunction{
		"HOUR":            exprDatePart(func(t time.Time) int { return t.Hour() }),
		"MINUTE":          exprDatePart(func(t time.Time) int { return t.Minute() }),
		"SECOND":          exprDatePart(func(t time.Time) int { return t.Second() }),
		"WEEKNUM":         exprWeekNum,
		"EOMONTH":         exprEOMonth,
		"EDATE":           exprEDate,
		"DATETIME_DIFF":   exprDatetimeDiff,
		"DATETIME_FORMAT": exprDatetimeFormat,
		"IS_BEFORE":       exprCompareDates(func(a, b int64) bool { return a < b }),
		"IS_AFTER":        exprCompareDates(func(a, b int64) bool { return a > b }),
		"IS_SAME":         exprIsSame,
	})
}

// exprDateArgs are the places of the date arguments of the functions that
// give nothing, not #VALUE!, where one of those dates is blank.
var exprDateArgs = map[string][]int{
	"DATEADD": {0}, "WORKDAY": {0}, "NETWORKDAYS": {0, 1}, "DATEDIF": {0, 1},
	"YEAR": {0}, "MONTH": {0}, "DAY": {0}, "WEEKDAY": {0},
	"HOUR": {0}, "MINUTE": {0}, "SECOND": {0}, "WEEKNUM": {0},
	"EOMONTH": {0}, "EDATE": {0}, "DATETIME_DIFF": {0, 1},
	"DATETIME_FORMAT": {0}, "IS_BEFORE": {0, 1}, "IS_AFTER": {0, 1}, "IS_SAME": {0, 1},
}

// exprBlankDateArg is true where a blank date is the only thing wrong: an
// error in any argument still comes through.
func exprBlankDateArg(name string, args []interface{}) bool {
	places, ok := exprDateArgs[name]
	if !ok {
		return false
	}

	for _, arg := range args {
		if _, failed := arg.(exprError); failed {
			return false
		}
	}

	for _, place := range places {
		if place < len(args) && args[place] == nil {
			return true
		}
	}

	return false
}

// exprUnit is a unit word in full: D, W, M and Y stand for days, weeks,
// months and years.
func exprUnit(unit string) string {
	unit = strings.ToLower(strings.TrimSpace(unit))

	switch unit {
	case "d":
		return "days"
	case "w":
		return "weeks"
	case "m":
		return "months"
	case "y":
		return "years"
	}

	return unit
}

// exprWallMillis is a date's wall clock as milliseconds, as if it were UTC.
func exprWallMillis(t time.Time) int64 {
	t = t.In(time.Local)

	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC).UnixMilli()
}

func exprMidnight(t time.Time) time.Time {
	t = t.In(time.Local)

	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// exprWeekNum is WEEKNUM(date, type): type 1 and 2, 11 to 17 name the day a
// week starts on, as WEEKDAY's types do, and week 1 holds 1 January; 21 is
// the ISO week.
func exprWeekNum(args []interface{}, _ []*exprNode) interface{} {
	d, errD := exprToDate(exprArg(args, 0))
	kind, errKind := 1.0, exprError("")
	if exprArg(args, 1) != nil {
		kind, errKind = exprWholeArg(args, 1, 1)
	}

	if err := firstExprError(errD, errKind); err != "" {
		return err
	}

	day := exprDayNumber(d)
	if kind == 21 {
		weekday := (int(d.Weekday())+6)%7 + 1
		thursday := day + 4 - weekday
		year := time.Unix(int64(thursday)*86400, 0).UTC().Year()
		jan1 := int(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Unix() / 86400)

		return float64((thursday-jan1)/7 + 1)
	}

	start, ok := exprWeekStarts[kind]
	if !ok {
		return exprNum
	}

	jan1 := time.Date(d.Year(), 1, 1, 0, 0, 0, 0, time.Local)
	offset := (int(jan1.Weekday()) - start + 7) % 7

	return float64((day-exprDayNumber(jan1)+offset)/7 + 1)
}

func exprMonthsArg(args []interface{}) (time.Time, float64, exprError) {
	d, errD := exprToDate(exprArg(args, 0))
	months, errM := exprWholeArg(args, 1, 0)

	return d, months, firstExprError(errD, errM)
}

// exprEOMonth is the last day of the month the given months from the date's,
// without a time.
func exprEOMonth(args []interface{}, _ []*exprNode) interface{} {
	d, months, err := exprMonthsArg(args)
	if err != "" {
		return err
	}

	d = d.In(time.Local)
	moved, isDate := exprAddMonths(time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.Local), months).(time.Time)
	if !isDate {
		return exprNum
	}

	return time.Date(moved.Year(), moved.Month()+1, 0, 0, 0, 0, 0, time.Local)
}

// exprEDate is the date the given months on, without a time.
func exprEDate(args []interface{}, _ []*exprNode) interface{} {
	d, months, err := exprMonthsArg(args)
	if err != "" {
		return err
	}

	return exprAddMonths(exprMidnight(d), months)
}

// exprMonthsBetween is the whole months from the earlier to the later of
// two dates, the later one's day and time having to be reached.
func exprMonthsBetween(a, b time.Time) float64 {
	a, b = a.In(time.Local), b.In(time.Local)
	if exprWallMillis(a) > exprWallMillis(b) {
		a, b = b, a
	}

	months := (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
	timeOf := func(t time.Time) int {
		return ((t.Hour()*60+t.Minute())*60+t.Second())*1000 + t.Nanosecond()/1e6
	}

	if b.Day() < a.Day() || b.Day() == a.Day() && timeOf(b) < timeOf(a) {
		months--
	}

	return float64(months)
}

// exprDatetimeDiff is the first date minus the second in whole units,
// negative where the first is earlier. Units: milliseconds, seconds,
// minutes, hours, days, weeks, months, quarters, years; days when left out.
func exprDatetimeDiff(args []interface{}, _ []*exprNode) interface{} {
	a, errA := exprToDate(exprArg(args, 0))
	b, errB := exprToDate(exprArg(args, 1))
	unit, errUnit := "days", exprError("")
	if exprArg(args, 2) != nil {
		unit, errUnit = exprToText(args[2])
	}

	if err := firstExprError(errA, errB, errUnit); err != "" {
		return err
	}

	span := float64(exprWallMillis(a) - exprWallMillis(b))
	sign := 1.0
	if span < 0 {
		sign = -1
	}

	switch exprUnit(unit) {
	case "milliseconds", "millisecond":
		return span
	case "seconds", "second":
		return math.Trunc(span / 1000)
	case "minutes", "minute":
		return math.Trunc(span / 60000)
	case "hours", "hour":
		return math.Trunc(span / 3600000)
	case "days", "day":
		return math.Trunc(span / dayMillis)
	case "weeks", "week":
		return math.Trunc(span / (7 * dayMillis))
	case "months", "month":
		return sign * exprMonthsBetween(a, b)
	case "quarters", "quarter":
		return sign * math.Trunc(exprMonthsBetween(a, b)/3)
	case "years", "year":
		return sign * math.Trunc(exprMonthsBetween(a, b)/12)
	}

	return exprNum
}

func exprCompareDates(test func(a, b int64) bool) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		a, errA := exprToDate(exprArg(args, 0))
		b, errB := exprToDate(exprArg(args, 1))
		if err := firstExprError(errA, errB); err != "" {
			return err
		}

		return test(exprWallMillis(a), exprWallMillis(b))
	}
}

// exprIsSame is IS_SAME(date, date, unit): whether both are in the same
// year, month, day, hour, minute or second; to the millisecond when the unit
// is left out.
func exprIsSame(args []interface{}, _ []*exprNode) interface{} {
	a, errA := exprToDate(exprArg(args, 0))
	b, errB := exprToDate(exprArg(args, 1))
	unit, errUnit := "milliseconds", exprError("")
	if exprArg(args, 2) != nil {
		unit, errUnit = exprToText(args[2])
	}

	if err := firstExprError(errA, errB, errUnit); err != "" {
		return err
	}

	a, b = a.In(time.Local), b.In(time.Local)
	wallA, wallB := float64(exprWallMillis(a)), float64(exprWallMillis(b))
	switch exprUnit(unit) {
	case "milliseconds", "millisecond":
		return wallA == wallB
	case "seconds", "second":
		return math.Floor(wallA/1000) == math.Floor(wallB/1000)
	case "minutes", "minute":
		return math.Floor(wallA/60000) == math.Floor(wallB/60000)
	case "hours", "hour":
		return math.Floor(wallA/3600000) == math.Floor(wallB/3600000)
	case "days", "day":
		return math.Floor(wallA/dayMillis) == math.Floor(wallB/dayMillis)
	case "months", "month":
		return a.Year() == b.Year() && a.Month() == b.Month()
	case "years", "year":
		return a.Year() == b.Year()
	}

	return exprNum
}

var (
	exprMonthNames   = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	exprWeekdayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	// Longest first, so YYYY is not YY twice.
	exprFormatTokens = []string{"YYYY", "YY", "MMMM", "MMM", "MM", "M", "DD", "D", "dddd", "ddd", "HH", "H", "hh", "h", "mm", "ss", "A"}
)

func exprFormatToken(token string, t time.Time) string {
	pad := func(n int) string { return strconv.Itoa(n/10) + strconv.Itoa(n%10) }
	hour12 := t.Hour() % 12
	if hour12 == 0 {
		hour12 = 12
	}

	switch token {
	case "YYYY":
		return strconv.Itoa(t.Year())
	case "YY":
		return pad(t.Year() % 100)
	case "MMMM":
		return exprMonthNames[t.Month()-1]
	case "MMM":
		return exprMonthNames[t.Month()-1][:3]
	case "MM":
		return pad(int(t.Month()))
	case "M":
		return strconv.Itoa(int(t.Month()))
	case "DD":
		return pad(t.Day())
	case "D":
		return strconv.Itoa(t.Day())
	case "dddd":
		return exprWeekdayNames[t.Weekday()]
	case "ddd":
		return exprWeekdayNames[t.Weekday()][:3]
	case "HH":
		return pad(t.Hour())
	case "H":
		return strconv.Itoa(t.Hour())
	case "hh":
		return pad(hour12)
	case "h":
		return strconv.Itoa(hour12)
	case "mm":
		return pad(t.Minute())
	case "ss":
		return pad(t.Second())
	}

	if t.Hour() < 12 {
		return "AM"
	}

	return "PM"
}

// exprDatetimeFormat writes a date by a pattern of YYYY YY MMMM MMM MM M DD
// D dddd ddd HH H hh h mm ss A, anything else being kept as it is and
// [text] being kept without its brackets. English names; YYYY-MM-DD when
// the pattern is left out.
func exprDatetimeFormat(args []interface{}, _ []*exprNode) interface{} {
	d, errD := exprToDate(exprArg(args, 0))
	pattern, errPattern := "YYYY-MM-DD", exprError("")
	if exprArg(args, 1) != nil {
		pattern, errPattern = exprToText(args[1])
	}

	if err := firstExprError(errD, errPattern); err != "" {
		return err
	}

	d = d.In(time.Local)
	var out strings.Builder
	for len(pattern) > 0 {
		if pattern[0] == '[' {
			if end := strings.IndexByte(pattern, ']'); end > 0 {
				out.WriteString(pattern[1:end])
				pattern = pattern[end+1:]

				continue
			}
		}

		matched := false
		for _, token := range exprFormatTokens {
			if strings.HasPrefix(pattern, token) {
				out.WriteString(exprFormatToken(token, d))
				pattern = pattern[len(token):]
				matched = true

				break
			}
		}

		if !matched {
			_, size := utf8.DecodeRuneInString(pattern)
			out.WriteString(pattern[:size])
			pattern = pattern[size:]
		}
	}

	return out.String()
}
