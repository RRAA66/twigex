// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"cmp"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// An advanced formula is worked out here as expressionParser.js works it out
// on screen, so a saved total matches the one the submitter saw. Values follow
// spreadsheet rules: nil is blank, then float64, string, bool, time.Time for a
// date and exprError for an error value such as #DIV/0!. A lookup answers
// exprNull for a field answered with null.

const (
	maxExpressionLength = 4000
	maxExpressionDepth  = 100
	dayMillis           = 86400000.0
	// The range of a JavaScript Date, in milliseconds either side of 1970.
	maxDateMillis = 8.64e15
)

var errExpression = errors.New("invalid expression")

type exprNull struct{}

type exprToken struct {
	kind  string
	text  string
	value float64
}

type exprNode struct {
	kind  string
	op    string
	name  string
	value interface{}
	left  *exprNode
	right *exprNode
	args  []*exprNode
}

// evaluateAppExpression returns false where the screen shows nothing for the
// formula as well: it does not parse, or names a function or a field that
// does not exist. lookup says whether a field exists and gives its value.
func evaluateAppExpression(source string, lookup func(name string) (interface{}, bool)) (interface{}, bool) {
	ast, ok := parseAppExpression(source)
	if !ok {
		return nil, false
	}

	return evaluateParsedExpression(ast, lookup)
}

// parseAppExpression reads a formula once, for a caller that works it out
// for many rows.
func parseAppExpression(source string) (*exprNode, bool) {
	if len(source) > maxExpressionLength {
		return nil, false
	}

	tokens, err := tokenizeExpression(source)
	if err != nil {
		return nil, false
	}

	p := &exprParser{tokens: tokens}
	ast, err := p.parse()

	return ast, err == nil
}

func evaluateParsedExpression(ast *exprNode, lookup func(name string) (interface{}, bool)) (interface{}, bool) {
	if !expressionNamesKnown(ast, lookup) {
		return nil, false
	}

	return evalExpressionNode(ast, lookup), true
}

func tokenizeExpression(source string) ([]exprToken, error) {
	var tokens []exprToken
	pos := 0
	for pos < len(source) {
		c := source[pos]

		switch {
		case jsSpaceAt(source, pos) > 0:
			pos += jsSpaceAt(source, pos)
		case isDigit(c):
			end := pos
			for end < len(source) && isDigit(source[end]) {
				end++
			}

			if end < len(source) && source[end] == '.' {
				end++
				for end < len(source) && isDigit(source[end]) {
					end++
				}
			}

			n, _ := strconv.ParseFloat(strings.TrimSuffix(source[pos:end], "."), 64)
			tokens = append(tokens, exprToken{kind: "number", value: n})
			pos = end
		case c == '[':
			end := strings.IndexByte(source[pos:], ']')
			if end < 0 {
				return nil, errExpression
			}

			tokens = append(tokens, exprToken{kind: "field", text: source[pos+1 : pos+end]})
			pos += end + 1
		case c == '"' || c == '\'':
			text, n, ok := scanExpressionString(source[pos:])
			if !ok {
				return nil, errExpression
			}

			tokens = append(tokens, exprToken{kind: "string", text: text})
			pos += n
		case isIdentStart(c):
			end := pos + 1
			for end < len(source) && (isIdentStart(source[end]) || isDigit(source[end])) {
				end++
			}

			tokens = append(tokens, exprToken{kind: "ident", text: source[pos:end]})
			pos = end
		default:
			op := expressionOperator(source[pos:])
			if op == "" {
				return nil, errExpression
			}

			tokens = append(tokens, exprToken{kind: "op", text: op})
			pos += len(op)
		}
	}

	return append(tokens, exprToken{kind: "eof"}), nil
}

// scanExpressionString reads a quoted string at the start of s. As in the
// JavaScript pattern, a backslash escapes any character but a line break.
func scanExpressionString(s string) (string, int, bool) {
	quote := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case quote:
			return b.String(), i + 1, true
		case '\\':
			if i+1 >= len(s) || isJSLineBreak(s[i+1:]) {
				return "", 0, false
			}

			i++
			b.WriteByte(s[i])
		default:
			b.WriteByte(s[i])
		}
	}

	return "", 0, false
}

func isJSLineBreak(s string) bool {
	return s[0] == '\n' || s[0] == '\r' || strings.HasPrefix(s, " ") || strings.HasPrefix(s, " ")
}

func expressionOperator(s string) string {
	for _, op := range []string{"==", "!=", "<=", ">=", "<>", "&&", "||"} {
		if strings.HasPrefix(s, op) {
			return op
		}
	}

	if strings.ContainsRune("-+*/%()<>,!=&", rune(s[0])) {
		return s[:1]
	}

	return ""
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

// jsSpaceAt answers the length of the whitespace character, as JavaScript's
// \s reads it, at s[pos], or 0.
func jsSpaceAt(s string, pos int) int {
	r, size := utf8.DecodeRuneInString(s[pos:])
	if !isJSSpace(r) {
		return 0
	}

	return size
}

func isJSSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\v', '\f', '\r', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}

	return r >= 0x2000 && r <= 0x200a
}

func exprTrim(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

type exprParser struct {
	tokens []exprToken
	pos    int
	depth  int
}

func (p *exprParser) peek() exprToken { return p.tokens[p.pos] }

func (p *exprParser) isOp(ops ...string) bool {
	t := p.peek()
	if t.kind != "op" {
		return false
	}

	for _, op := range ops {
		if t.text == op {
			return true
		}
	}

	return false
}

func (p *exprParser) expectOp(op string) error {
	if !p.isOp(op) {
		return errExpression
	}

	p.pos++

	return nil
}

func (p *exprParser) parse() (*exprNode, error) {
	node, err := p.expression()
	if err != nil {
		return nil, err
	}

	if p.peek().kind != "eof" {
		return nil, errExpression
	}

	return node, nil
}

func (p *exprParser) expression() (*exprNode, error) {
	p.depth++
	defer func() { p.depth-- }()

	if p.depth > maxExpressionDepth {
		return nil, errExpression
	}

	return p.binary(0)
}

// Operators by precedence, lowest binding first.
var exprPrecedence = [][]string{
	{"||"},
	{"&&"},
	{"=", "==", "<>", "!="},
	{"<", "<=", ">", ">="},
	{"&"},
	{"+", "-"},
	{"*", "/", "%"},
}

func (p *exprParser) binary(level int) (*exprNode, error) {
	if level == len(exprPrecedence) {
		return p.unary()
	}

	left, err := p.binary(level + 1)
	if err != nil {
		return nil, err
	}

	for p.isOp(exprPrecedence[level]...) {
		op := p.peek().text
		p.pos++

		right, err := p.binary(level + 1)
		if err != nil {
			return nil, err
		}

		kind := "binary"
		if op == "&&" || op == "||" {
			kind = "logical"
		}

		left = &exprNode{kind: kind, op: op, left: left, right: right}
	}

	return left, nil
}

func (p *exprParser) unary() (*exprNode, error) {
	if !p.isOp("-", "!") {
		return p.primary()
	}

	op := p.peek().text
	p.pos++

	p.depth++
	defer func() { p.depth-- }()

	if p.depth > maxExpressionDepth {
		return nil, errExpression
	}

	operand, err := p.unary()
	if err != nil {
		return nil, err
	}

	return &exprNode{kind: "unary", op: op, left: operand}, nil
}

func (p *exprParser) primary() (*exprNode, error) {
	t := p.peek()
	switch t.kind {
	case "number":
		p.pos++
		return &exprNode{kind: "literal", value: t.value}, nil
	case "string":
		p.pos++
		return &exprNode{kind: "literal", value: t.text}, nil
	case "field":
		p.pos++
		return &exprNode{kind: "field", name: t.text}, nil
	case "ident":
		p.pos++
		name := strings.ToUpper(t.text)
		if (name == "TRUE" || name == "FALSE") && !p.isOp("(") {
			return &exprNode{kind: "literal", value: name == "TRUE"}, nil
		}

		return p.call(name)
	}

	if !p.isOp("(") {
		return nil, errExpression
	}

	p.pos++
	inner, err := p.expression()
	if err != nil {
		return nil, err
	}

	return inner, p.expectOp(")")
}

func (p *exprParser) call(name string) (*exprNode, error) {
	if err := p.expectOp("("); err != nil {
		return nil, err
	}

	node := &exprNode{kind: "call", name: name}
	if !p.isOp(")") {
		for {
			arg, err := p.expression()
			if err != nil {
				return nil, err
			}

			node.args = append(node.args, arg)
			if !p.isOp(",") {
				break
			}

			p.pos++
		}
	}

	return node, p.expectOp(")")
}

func expressionNamesKnown(node *exprNode, lookup func(string) (interface{}, bool)) bool {
	if node == nil {
		return true
	}

	switch node.kind {
	case "call":
		if _, ok := exprFunctions[node.name]; !ok {
			return false
		}
	case "field":
		if _, ok := lookup(exprTrim(node.name)); !ok {
			return false
		}
	}

	for _, child := range append([]*exprNode{node.left, node.right}, node.args...) {
		if !expressionNamesKnown(child, lookup) {
			return false
		}
	}

	return true
}

// exprAsDate reads a Date, or text that starts as a date field's value does,
// as asDate in expressionParser.js; other text such as "2026" is a number.
func exprAsDate(v interface{}) (time.Time, bool) {
	switch val := v.(type) {
	case time.Time:
		return val, true
	case string:
		t := exprTrim(val)
		if len(t) >= 10 && isDigit(t[0]) && isDigit(t[1]) && isDigit(t[2]) && isDigit(t[3]) && t[4] == '-' &&
			isDigit(t[5]) && isDigit(t[6]) && t[7] == '-' && isDigit(t[8]) && isDigit(t[9]) {
			return coerceExprDate(val)
		}
	}

	return time.Time{}, false
}

func exprMillis(t time.Time) float64 {
	return float64(t.UnixMilli())
}

func exprDateInRange(t time.Time) bool {
	return math.Abs(exprMillis(t)) <= maxDateMillis
}

// exprLocalDate is new Date(y, m, d) for whole numbers: a year from 0 to 99
// is in the 1900s, and a month or day past its end runs on.
func exprLocalDate(y, m, d float64) (time.Time, bool) {
	if y >= 0 && y <= 99 {
		y += 1900
	}

	limit := maxDateMillis / dayMillis
	if math.Abs(y) > limit/365 || math.Abs(m) > limit/28 || math.Abs(d) > limit {
		return time.Time{}, false
	}

	t := time.Date(int(y), time.Month(int(m)+1), int(d), 0, 0, 0, 0, time.Local)

	return t, exprDateInRange(t)
}

// coerceExprDate reads a value as coerceDate in dateCoercion.js does. Text
// JavaScript would read in its own looser ways is read only in the ISO forms.
func coerceExprDate(v interface{}) (time.Time, bool) {
	switch val := v.(type) {
	case nil, exprNull:
		return time.Time{}, false
	case time.Time:
		return val, true
	case float64:
		return exprEpochDate(val)
	case string:
		if val == "" {
			return time.Time{}, false
		}

		s := stripFormulaQuotes(exprTrim(val))
		if isPlainNumber(s) {
			n, _ := strconv.ParseFloat(s, 64)
			return exprEpochDate(n)
		}

		if t, ok := parseExprDay(s); ok {
			return t, true
		}

		return parseExprDate(s)
	}

	return time.Time{}, false
}

func exprEpochDate(n float64) (time.Time, bool) {
	ms := n
	if n < 1e12 {
		ms = n * 1000
	}

	if !isFinite(ms) || math.Abs(ms) > maxDateMillis {
		return time.Time{}, false
	}

	return time.UnixMilli(int64(ms)), true
}

func isPlainNumber(s string) bool {
	t := strings.TrimPrefix(s, "-")
	whole, frac, hasPoint := strings.Cut(t, ".")
	if whole == "" || !allDigits(whole) {
		return false
	}

	return !hasPoint || frac != "" && allDigits(frac)
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}

	return true
}

// parseExprDay reads a date field's value, "2026-03-15", or the same day at
// midnight UTC, as that day at local midnight.
func parseExprDay(s string) (time.Time, bool) {
	if len(s) < 10 || !allDigits(s[0:4]) || s[4] != '-' || !allDigits(s[5:7]) || s[7] != '-' || !allDigits(s[8:10]) {
		return time.Time{}, false
	}

	rest := s[10:]
	if rest != "" && rest != "T00:00:00Z" {
		frac, ok := strings.CutPrefix(rest, "T00:00:00.")
		if !ok || !strings.HasSuffix(frac, "Z") || strings.Trim(strings.TrimSuffix(frac, "Z"), "0") != "" || frac == "Z" {
			return time.Time{}, false
		}
	}

	y, _ := strconv.Atoi(s[0:4])
	m, _ := strconv.Atoi(s[5:7])
	d, _ := strconv.Atoi(s[8:10])

	return exprLocalDate(float64(y), float64(m-1), float64(d))
}

var exprDateLayouts = []struct {
	layout string
	local  bool
}{
	{time.RFC3339Nano, false},
	{"2006-01-02T15:04:05.999999999", true},
	{"2006-01-02T15:04", true},
	{"2006-01-02 15:04:05.999999999", true},
	{"2006-01-02 15:04", true},
	{"2006-01-02 15:04:05Z07:00", false},
	{"2006-01", false},
}

func parseExprDate(s string) (time.Time, bool) {
	for _, l := range exprDateLayouts {
		loc := time.UTC
		if l.local {
			loc = time.Local
		}

		if t, err := time.ParseInLocation(l.layout, s, loc); err == nil {
			return t.In(time.Local), true
		}
	}

	return time.Time{}, false
}

// jsNumberString writes a number as JavaScript's Number#toString does.
func jsNumberString(n float64) string {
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

	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}

	mantissa, exp, _ := strings.Cut(strconv.FormatFloat(n, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, _ := strconv.Atoi(exp)
	k, point := len(digits), e+1

	switch {
	case k <= point && point <= 21:
		return sign + digits + strings.Repeat("0", point-k)
	case 0 < point && point <= 21:
		return sign + digits[:point] + "." + digits[point:]
	case -6 < point && point <= 0:
		return sign + "0." + strings.Repeat("0", -point) + digits
	}

	expSign := "+"
	if point-1 < 0 {
		expSign = "-"
	}

	if k == 1 {
		return sign + digits + "e" + expSign + strconv.Itoa(abs(point-1))
	}

	return sign + digits[:1] + "." + digits[1:] + "e" + expSign + strconv.Itoa(abs(point-1))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}

func isFinite(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0)
}

func exprArg(args []interface{}, i int) interface{} {
	if i < len(args) {
		return args[i]
	}

	return nil
}

func utf16Slice(s string, start, end int) string {
	units := utf16.Encode([]rune(s))
	start = min(max(start, 0), len(units))
	end = min(max(end, start), len(units))

	return string(utf16.Decode(units[start:end]))
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// exprWallDays counts days between two wall clock times, so a change to or
// from summer time does not take or add an hour.
func exprWallDays(s, e time.Time) float64 {
	wall := func(t time.Time) float64 {
		t = t.In(time.Local)
		return float64(time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC).UnixMilli())
	}

	return math.Floor((wall(e) - wall(s)) / dayMillis)
}

// exprError is a spreadsheet error value, such as #DIV/0!, that passes
// through what uses it.
type exprError string

const (
	exprDiv0  exprError = "#DIV/0!"
	exprValue exprError = "#VALUE!"
	exprNum   exprError = "#NUM!"
)

// exprSerialEpoch is day 0 of spreadsheet day numbers.
var exprSerialEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).UnixMilli()

func firstExprError(values ...interface{}) exprError {
	for _, v := range values {
		if e, ok := v.(exprError); ok && e != "" {
			return e
		}
	}

	return ""
}

// exprFinite is a number result: -0 is 0, and what is not finite is #NUM!.
func exprFinite(n float64) interface{} {
	if !isFinite(n) {
		return exprNum
	}

	if n == 0 {
		return 0.0
	}

	return n
}

func evalExpressionNode(node *exprNode, lookup func(string) (interface{}, bool)) interface{} {
	switch node.kind {
	case "literal":
		return node.value
	case "field":
		v, _ := lookup(exprTrim(node.name))
		return exprFieldValue(v)
	case "unary":
		v := evalExpressionNode(node.left, lookup)
		if node.op == "-" {
			n, err := exprToNum(v)
			if err != "" {
				return err
			}

			return exprFinite(-n)
		}

		b, err := exprToBool(v)
		if err != "" {
			return err
		}

		return !b
	case "logical":
		left, errLeft := exprToBool(evalExpressionNode(node.left, lookup))
		right, errRight := exprToBool(evalExpressionNode(node.right, lookup))
		if err := firstExprError(errLeft, errRight); err != "" {
			return err
		}

		if node.op == "&&" {
			return left && right
		}

		return left || right
	case "binary":
		return exprBinary(node.op, evalExpressionNode(node.left, lookup), evalExpressionNode(node.right, lookup))
	}

	args := make([]interface{}, len(node.args))
	for i, a := range node.args {
		args[i] = evalExpressionNode(a, lookup)
	}

	if exprBlankDateArg(node.name, args) {
		return nil
	}

	result := exprFunctions[node.name](args, node.args)
	if n, ok := result.(float64); ok {
		return exprFinite(n)
	}

	if text, ok := result.(string); ok {
		return exprCappedText(text)
	}

	return result
}

// exprCappedText refuses text past the cap, so nested text functions cannot
// grow a row's value until the server runs out of memory.
func exprCappedText(text string) interface{} {
	if len(text) > exprMaxResultUnits && utf16Len(text) > exprMaxResultUnits {
		return exprValue
	}

	return text
}

// exprFieldValue turns a submitted answer into the value the screen reads:
// nothing typed is blank, and a list of choices is its items joined by
// commas.
func exprFieldValue(v interface{}) interface{} {
	switch val := v.(type) {
	case nil, exprNull:
		return nil
	case float64, bool:
		return val
	case string:
		if val == "" {
			return nil
		}

		return val
	case []interface{}:
		if text := exprString(val); text != "" {
			return text
		}

		return nil
	}

	return "[object Object]"
}

// jsString is String(v) for a value an answer holds.
func exprString(v interface{}) string {
	switch val := v.(type) {
	case nil, exprNull:
		return ""
	case string:
		return val
	case float64:
		return jsNumberString(val)
	case bool:
		return strconv.FormatBool(val)
	case []interface{}:
		parts := make([]string, len(val))
		for i, item := range val {
			parts[i] = exprString(item)
		}

		return strings.Join(parts, ",")
	}

	return "[object Object]"
}

// readExprNumber is readNumber in expressionParser.js.
func readExprNumber(text string) float64 {
	s := strings.Map(func(r rune) rune {
		if isJSSpace(r) {
			return -1
		}

		return r
	}, text)

	scale := 1.0
	if strings.HasSuffix(s, "%") {
		scale = 100
		s = strings.TrimSuffix(s, "%")
	}

	currency := false
	for _, c := range []string{"€", "$", "£"} {
		if strings.HasPrefix(s, c) || strings.HasSuffix(s, c) {
			currency = true
			if strings.HasPrefix(s, c) {
				s = strings.TrimPrefix(s, c)
			} else {
				s = strings.TrimSuffix(s, c)
			}

			break
		}
	}

	sign := 1.0
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		if s[0] == '-' {
			sign = -1
		}

		s = s[1:]
	}

	if !currency {
		for _, c := range []string{"€", "$", "£"} {
			if strings.HasPrefix(s, c) {
				s = strings.TrimPrefix(s, c)
				break
			}
		}
	}

	exponent := "0"
	if e := strings.IndexAny(s, "eE"); e >= 0 {
		exponent = s[e+1:]
		s = s[:e]
		digits := strings.TrimLeft(exponent, "+-")
		if len(exponent)-len(digits) > 1 || digits == "" || !allDigits(digits) {
			return math.NaN()
		}
	}

	if strings.ContainsFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789.,", r) }) ||
		!strings.ContainsAny(s, "0123456789") {
		return math.NaN()
	}

	dots, commas := strings.Count(s, "."), strings.Count(s, ",")
	whole, fraction, ok := s, "", true
	switch {
	case dots > 0 && commas > 0:
		decimal, group := ",", "."
		if strings.LastIndex(s, ".") > strings.LastIndex(s, ",") {
			decimal, group = ".", ","
		}

		if strings.Count(s, decimal) != 1 {
			return math.NaN()
		}

		whole, fraction, _ = strings.Cut(s, decimal)
		whole, ok = ungroupExprNumber(whole, group)
	case dots+commas > 1:
		group := ","
		if dots > 0 {
			group = "."
		}

		whole, ok = ungroupExprNumber(s, group)
	case dots+commas == 1:
		decimal := ","
		if dots > 0 {
			decimal = "."
		}

		whole, fraction, _ = strings.Cut(s, decimal)
	}

	if !ok || !allDigits(whole) || !allDigits(fraction) {
		return math.NaN()
	}

	if whole == "" {
		whole = "0"
	}

	if fraction == "" {
		fraction = "0"
	}

	n, err := strconv.ParseFloat(whole+"."+fraction+"e"+exponent, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) || !isFinite(n) {
		return math.NaN()
	}

	if result := sign * n / scale; result != 0 {
		return result
	}

	return 0
}

// ungroupExprNumber takes the thousands separators out of a whole part,
// whose groups after the first must be of three digits.
func ungroupExprNumber(whole, sep string) (string, bool) {
	groups := strings.Split(whole, sep)
	if len(groups[0]) < 1 || len(groups[0]) > 3 || !allDigits(groups[0]) {
		return "", false
	}

	for _, g := range groups[1:] {
		if len(g) != 3 || !allDigits(g) {
			return "", false
		}
	}

	return strings.Join(groups, ""), true
}

// exprSerial is a date's spreadsheet day number: days since 1899-12-30 on
// the wall clock, with the time of day as a fraction.
func exprSerial(t time.Time) float64 {
	t = t.In(time.Local)
	wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC).UnixMilli()

	return float64(wall-exprSerialEpoch) / dayMillis
}

func exprDateText(t time.Time) string {
	t = t.In(time.Local)
	if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() < int(time.Millisecond) {
		return t.Format(time.DateOnly)
	}

	return t.Format("2006-01-02 15:04")
}

// exprPrecision15 cuts a number to 15 significant digits, as
// Number(n.toPrecision(15)) does.
func exprPrecision15(n float64) float64 {
	cut, _ := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64)
	return cut
}

func exprToNum(v interface{}) (float64, exprError) {
	switch val := v.(type) {
	case exprError:
		return 0, val
	case nil:
		return 0, ""
	case float64:
		return val, ""
	case bool:
		if val {
			return 1, ""
		}

		return 0, ""
	case time.Time:
		return exprSerial(val), ""
	case string:
		if n := readExprNumber(val); !math.IsNaN(n) {
			return n, ""
		}

		if d, ok := exprAsDate(val); ok {
			return exprSerial(d), ""
		}
	}

	return 0, exprValue
}

func exprToText(v interface{}) (string, exprError) {
	switch val := v.(type) {
	case exprError:
		return "", val
	case nil:
		return "", ""
	case bool:
		if val {
			return "TRUE", ""
		}

		return "FALSE", ""
	case float64:
		return jsNumberString(exprPrecision15(val)), ""
	case time.Time:
		return exprDateText(val), ""
	case string:
		return val, ""
	}

	return "", exprValue
}

func exprToBool(v interface{}) (bool, exprError) {
	switch val := v.(type) {
	case exprError:
		return false, val
	case nil:
		return false, ""
	case bool:
		return val, ""
	case float64:
		return val != 0, ""
	case time.Time:
		return true, ""
	case string:
		switch strings.ToUpper(exprTrim(val)) {
		case "TRUE":
			return true, ""
		case "FALSE":
			return false, ""
		}

		if n := readExprNumber(val); !math.IsNaN(n) {
			return n != 0, ""
		}
	}

	return false, exprValue
}

// exprToDate reads a date argument: a blank or a yes/no is not one.
func exprToDate(v interface{}) (time.Time, exprError) {
	switch val := v.(type) {
	case exprError:
		return time.Time{}, val
	case nil, bool:
		return time.Time{}, exprValue
	}

	if isSmallExprNumber(v) {
		return time.Time{}, exprValue
	}

	d, ok := coerceExprDate(v)
	if !ok {
		return time.Time{}, exprValue
	}

	return d.In(time.Local), ""
}

// minEpochSeconds is the smallest number a date argument may be: below it a
// number is a count, not a moment, and would read as the first days of 1970.
const minEpochSeconds = 1e8

func isSmallExprNumber(v interface{}) bool {
	switch val := v.(type) {
	case float64:
		return math.Abs(val) < minEpochSeconds
	case string:
		s := stripFormulaQuotes(exprTrim(val))
		if !isPlainNumber(s) {
			return false
		}

		n, _ := strconv.ParseFloat(s, 64)

		return math.Abs(n) < minEpochSeconds
	}

	return false
}

// exprWholeArg is an argument's whole number, or fallback when it is left
// out.
func exprWholeArg(args []interface{}, i int, fallback float64) (float64, exprError) {
	if i >= len(args) {
		return fallback, ""
	}

	n, err := exprToNum(args[i])

	return math.Trunc(n), err
}

// exprRoundTo rounds to digits places as a spreadsheet does: half away from
// zero, on the number cut to 15 significant digits, so 2.345 is 2.35.
func exprRoundTo(n, digits float64, mode string) interface{} {
	p := math.Pow10(int(math.Min(math.Abs(digits), 400)))
	scaled := math.Abs(n) / p
	if digits >= 0 {
		scaled = math.Abs(n) * p
	}

	if !isFinite(scaled) || scaled == 0 {
		return exprFinite(n)
	}

	x := exprPrecision15(scaled)
	r := math.Floor(x + 0.5)
	switch mode {
	case "up":
		r = math.Ceil(x)
	case "down":
		r = math.Floor(x)
	}

	out := r * p
	if digits >= 0 {
		out = r / p
	}

	if n < 0 {
		out = -out
	}

	return exprFinite(out)
}

func exprRoundFn(mode string) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		n, errN := exprToNum(exprArg(args, 0))
		digits, errDigits := exprWholeArg(args, 1, 0)
		if err := firstExprError(errN, errDigits); err != "" {
			return err
		}

		return exprRoundTo(n, digits, mode)
	}
}

// exprNumbersOf is the numbers a SUM-like function works on. A field's
// blank or text is skipped, as a spreadsheet skips them in a cell range; a
// value written in the formula must be a number.
func exprNumbersOf(args []interface{}, nodes []*exprNode) ([]float64, exprError) {
	var nums []float64
	for i, v := range args {
		if err, ok := v.(exprError); ok {
			return nil, err
		}

		if nodes[i].kind == "field" {
			n := math.NaN()
			switch val := v.(type) {
			case string:
				n = readExprNumber(val)
			case float64:
				n = val
			}

			if !math.IsNaN(n) {
				nums = append(nums, n)
			}

			continue
		}

		n, err := exprToNum(v)
		if err != "" {
			return nil, err
		}

		nums = append(nums, n)
	}

	return nums, ""
}

// exprLogicalsOf is the yes/no values AND and OR work on, skipping a field's
// blank or text as exprNumbersOf does. #VALUE! when there are none.
func exprLogicalsOf(args []interface{}, nodes []*exprNode) ([]bool, exprError) {
	var values []bool
	for i, v := range args {
		b, err := exprToBool(v)
		if _, isErr := v.(exprError); nodes[i].kind == "field" && !isErr {
			if v != nil && err == "" {
				values = append(values, b)
			}

			continue
		}

		if err != "" {
			return nil, err
		}

		values = append(values, b)
	}

	if len(values) == 0 {
		return nil, exprValue
	}

	return values, ""
}

func exprAggregate(reduce func([]float64) float64) exprFunction {
	return func(args []interface{}, nodes []*exprNode) interface{} {
		nums, err := exprNumbersOf(args, nodes)
		if err != "" {
			return err
		}

		return exprFinite(reduce(nums))
	}
}

func exprSum(nums []float64) float64 {
	sum := 0.0
	for _, n := range nums {
		sum += n
	}

	return sum
}

func exprTextFn(fn func(string) interface{}) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		s, err := exprToText(exprArg(args, 0))
		if err != "" {
			return err
		}

		return fn(s)
	}
}

func exprJoinTexts(args []interface{}, _ []*exprNode) interface{} {
	var b strings.Builder
	for _, a := range args {
		if err, ok := a.(exprError); ok {
			return err
		}

		s, _ := exprToText(a)
		b.WriteString(s)
	}

	return b.String()
}

func exprTaxFn(factor func(rate float64) float64) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		var nums [3]float64
		for i := range nums {
			n, err := exprToNum(exprArg(args, i))
			if err != "" {
				return err
			}

			nums[i] = n
		}

		return exprRoundTo(nums[0]*nums[1]*factor(nums[2]), 2, "")
	}
}

func exprDatePart(part func(time.Time) int) exprFunction {
	return func(args []interface{}, _ []*exprNode) interface{} {
		d, err := exprToDate(exprArg(args, 0))
		if err != "" {
			return err
		}

		return float64(part(d))
	}
}

// exprAddDays moves a date by a number of days, the fraction being part of
// a day on the wall clock.
func exprAddDays(d time.Time, days float64) interface{} {
	whole := math.Floor(days)
	if math.Abs(whole) > 3700000 {
		return exprNum
	}

	ms := 0
	if days != whole {
		ms = int(roundDecimals((days-whole)*dayMillis, 0, math.Round))
	}

	d = d.In(time.Local)
	moved := time.Date(d.Year(), d.Month(), d.Day()+int(whole), d.Hour(), d.Minute(), d.Second(), d.Nanosecond()+ms*int(time.Millisecond), time.Local)
	if moved.Year() < 1900 || moved.Year() > 9999 {
		return exprNum
	}

	return moved
}

// exprDateArithmetic subtracts dates as days and moves a date by a number
// of days, as in a spreadsheet. false where the operation is not one on
// dates.
func exprDateArithmetic(op string, left, right interface{}) (interface{}, bool) {
	if op != "+" && op != "-" {
		return nil, false
	}

	l, lok := exprAsDate(left)
	r, rok := exprAsDate(right)
	switch {
	case lok && rok:
		if op == "-" {
			return exprSerial(l) - exprSerial(r), true
		}

		return nil, false
	case lok:
		n, err := exprToNum(right)
		if err != "" {
			return err, true
		}

		if op == "-" {
			n = -n
		}

		return exprAddDays(l, n), true
	case rok && op == "+":
		n, err := exprToNum(left)
		if err != "" {
			return err, true
		}

		return exprAddDays(r, n), true
	}

	return nil, false
}

// exprComparable is a value placed for comparing: numbers sort before text,
// text before TRUE/FALSE.
type exprComparable struct {
	rank int
	num  float64
	text []uint16
	flag bool
}

func exprComparableOf(v interface{}) (exprComparable, bool) {
	switch val := v.(type) {
	case nil:
		return exprComparable{}, false
	case bool:
		return exprComparable{rank: 2, flag: val}, true
	case float64:
		return exprComparable{num: val}, true
	}

	if d, ok := exprAsDate(v); ok {
		return exprComparable{num: exprSerial(d)}, true
	}

	s, _ := v.(string)
	if n := readExprNumber(s); !math.IsNaN(n) {
		return exprComparable{num: n}, true
	}

	return exprComparable{rank: 1, text: utf16.Encode([]rune(strings.ToLower(s)))}, true
}

// exprCompare orders two values; a blank is 0, "" or FALSE to match the
// other side.
func exprCompare(left, right interface{}) int {
	l, lok := exprComparableOf(left)
	r, rok := exprComparableOf(right)
	switch {
	case !lok && !rok:
		return 0
	case !lok:
		l = exprComparable{rank: r.rank}
	case !rok:
		r = exprComparable{rank: l.rank}
	}

	if l.rank != r.rank {
		return l.rank - r.rank
	}

	switch l.rank {
	case 0:
		return cmp.Compare(l.num, r.num)
	case 1:
		return slices.Compare(l.text, r.text)
	}

	if l.flag == r.flag {
		return 0
	}

	if r.flag {
		return -1
	}

	return 1
}

var exprComparisons = map[string]func(c int) bool{
	"=":  func(c int) bool { return c == 0 },
	"==": func(c int) bool { return c == 0 },
	"<>": func(c int) bool { return c != 0 },
	"!=": func(c int) bool { return c != 0 },
	"<":  func(c int) bool { return c < 0 },
	"<=": func(c int) bool { return c <= 0 },
	">":  func(c int) bool { return c > 0 },
	">=": func(c int) bool { return c >= 0 },
}

func exprBinary(op string, left, right interface{}) interface{} {
	if err := firstExprError(left, right); err != "" {
		return err
	}

	if op == "&" {
		l, _ := exprToText(left)
		r, _ := exprToText(right)

		return exprCappedText(l + r)
	}

	if compare, ok := exprComparisons[op]; ok {
		return compare(exprCompare(left, right))
	}

	if dated, ok := exprDateArithmetic(op, left, right); ok {
		if n, isNumber := dated.(float64); isNumber {
			return exprFinite(n)
		}

		return dated
	}

	a, errA := exprToNum(left)
	b, errB := exprToNum(right)
	if err := firstExprError(errA, errB); err != "" {
		return err
	}

	if (op == "/" || op == "%") && b == 0 {
		return exprDiv0
	}

	switch op {
	case "+":
		return exprFinite(a + b)
	case "-":
		return exprFinite(a - b)
	case "*":
		return exprFinite(a * b)
	case "/":
		return exprFinite(a / b)
	}

	// The product is rounded on its own, as in JavaScript, not fused into
	// the subtraction.
	return exprFinite(a - float64(b*math.Floor(a/b)))
}

func exprDatedif(args []interface{}, _ []*exprNode) interface{} {
	s, errS := exprToDate(exprArg(args, 0))
	e, errE := exprToDate(exprArg(args, 1))
	unit, errUnit := "D", exprError("")
	if exprArg(args, 2) != nil {
		unit, errUnit = exprToText(args[2])
	}

	if err := firstExprError(errS, errE, errUnit); err != "" {
		return err
	}

	if exprSerial(s) > exprSerial(e) {
		return exprNum
	}

	if unit == "" {
		unit = "D"
	}

	switch strings.ToUpper(unit) {
	case "D":
		return exprWallDays(s, e)
	case "M":
		months := (e.Year()-s.Year())*12 + int(e.Month()) - int(s.Month())
		if e.Day() < s.Day() {
			months--
		}

		return float64(months)
	case "Y":
		years := e.Year() - s.Year()
		if e.Month() < s.Month() || e.Month() == s.Month() && e.Day() < s.Day() {
			years--
		}

		return float64(years)
	}

	return exprNum
}

// exprWeekStarts is, for each WEEKDAY type, the day of the week, Sunday
// being 0, that counts as 1.
var exprWeekStarts = map[float64]int{1: 0, 2: 1, 11: 1, 12: 2, 13: 3, 14: 4, 15: 5, 16: 6, 17: 0}

type exprFunction func(args []interface{}, nodes []*exprNode) interface{}

// exprFunctions is BUILTIN_FUNCTIONS in expressionParser.js.
var exprFunctions map[string]exprFunction

func init() {
	exprFunctions = map[string]exprFunction{
		"ROUND":     exprRoundFn(""),
		"ROUNDUP":   exprRoundFn("up"),
		"ROUNDDOWN": exprRoundFn("down"),
		"ABS": func(args []interface{}, _ []*exprNode) interface{} {
			n, err := exprToNum(exprArg(args, 0))
			if err != "" {
				return err
			}

			return math.Abs(n)
		},
		"MIN": exprAggregate(func(nums []float64) float64 {
			if len(nums) == 0 {
				return 0
			}

			return slices.Min(nums)
		}),
		"MAX": exprAggregate(func(nums []float64) float64 {
			if len(nums) == 0 {
				return 0
			}

			return slices.Max(nums)
		}),
		"SUM": exprAggregate(exprSum),
		"AVERAGE": func(args []interface{}, nodes []*exprNode) interface{} {
			nums, err := exprNumbersOf(args, nodes)
			if err != "" {
				return err
			}

			if len(nums) == 0 {
				return exprDiv0
			}

			return exprFinite(exprSum(nums) / float64(len(nums)))
		},
		"PRODUCT": exprAggregate(func(nums []float64) float64 {
			if len(nums) == 0 {
				return 0
			}

			product := 1.0
			for _, n := range nums {
				product *= n
			}

			return product
		}),
		"POWER": func(args []interface{}, _ []*exprNode) interface{} {
			base, errBase := exprToNum(exprArg(args, 0))
			exp, errExp := exprToNum(exprArg(args, 1))
			if err := firstExprError(errBase, errExp); err != "" {
				return err
			}

			if base == 0 && exp < 0 {
				return exprDiv0
			}

			// Cut to 15 digits, where the browser's and Go's powers can
			// differ in the last.
			return exprFinite(exprPrecision15(math.Pow(base, exp)))
		},
		"SQRT": func(args []interface{}, _ []*exprNode) interface{} {
			n, err := exprToNum(exprArg(args, 0))
			if err != "" {
				return err
			}

			if n < 0 {
				return exprNum
			}

			return math.Sqrt(n)
		},
		"IF": func(args []interface{}, _ []*exprNode) interface{} {
			test, err := exprToBool(exprArg(args, 0))
			if err != "" {
				return err
			}

			i := 2
			if test {
				i = 1
			}

			if i < len(args) {
				return args[i]
			}

			return false
		},
		"AND": func(args []interface{}, nodes []*exprNode) interface{} {
			values, err := exprLogicalsOf(args, nodes)
			if err != "" {
				return err
			}

			return !slices.Contains(values, false)
		},
		"OR": func(args []interface{}, nodes []*exprNode) interface{} {
			values, err := exprLogicalsOf(args, nodes)
			if err != "" {
				return err
			}

			return slices.Contains(values, true)
		},
		"NOT": func(args []interface{}, _ []*exprNode) interface{} {
			b, err := exprToBool(exprArg(args, 0))
			if err != "" {
				return err
			}

			return !b
		},
		"TRUE":        func([]interface{}, []*exprNode) interface{} { return true },
		"FALSE":       func([]interface{}, []*exprNode) interface{} { return false },
		"CONCAT":      exprJoinTexts,
		"CONCATENATE": exprJoinTexts,
		"LEN": exprTextFn(func(s string) interface{} {
			return float64(utf16Len(s))
		}),
		"TRIM": exprTextFn(func(s string) interface{} {
			return strings.Join(strings.FieldsFunc(s, isJSSpace), " ")
		}),
		"UPPER": exprTextFn(func(s string) interface{} { return strings.ToUpper(s) }),
		"LOWER": exprTextFn(func(s string) interface{} { return strings.ToLower(s) }),
		"LEFT": func(args []interface{}, _ []*exprNode) interface{} {
			s, errS := exprToText(exprArg(args, 0))
			n, errN := exprWholeArg(args, 1, 1)
			if err := firstExprError(errS, errN); err != "" {
				return err
			}

			if n < 0 {
				return exprValue
			}

			return utf16Slice(s, 0, int(math.Min(n, float64(utf16Len(s)))))
		},
		"RIGHT": func(args []interface{}, _ []*exprNode) interface{} {
			s, errS := exprToText(exprArg(args, 0))
			n, errN := exprWholeArg(args, 1, 1)
			if err := firstExprError(errS, errN); err != "" {
				return err
			}

			if n < 0 {
				return exprValue
			}

			size := utf16Len(s)

			return utf16Slice(s, size-int(math.Min(n, float64(size))), size)
		},
		"MID": func(args []interface{}, _ []*exprNode) interface{} {
			s, errS := exprToText(exprArg(args, 0))
			start, errStart := exprWholeArg(args, 1, 1)
			length, errLength := exprWholeArg(args, 2, 1)
			if err := firstExprError(errS, errStart, errLength); err != "" {
				return err
			}

			if start < 1 || length < 0 {
				return exprValue
			}

			size := float64(utf16Len(s))
			from := math.Min(start-1, size)

			return utf16Slice(s, int(from), int(math.Min(from+length, size)))
		},
		"TAX_TOTAL":  exprTaxFn(func(rate float64) float64 { return 1 + rate/100 }),
		"TAX_AMOUNT": exprTaxFn(func(rate float64) float64 { return rate / 100 }),
		"TODAY": func([]interface{}, []*exprNode) interface{} {
			now := time.Now()
			return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
		},
		"NOW": func([]interface{}, []*exprNode) interface{} {
			return time.UnixMilli(time.Now().UnixMilli())
		},
		"DATE": func(args []interface{}, _ []*exprNode) interface{} {
			var parts [3]float64
			for i := range parts {
				n, err := exprWholeArg(args, i, 0)
				if err != "" {
					return err
				}

				parts[i] = n
			}

			y, m, d := parts[0], parts[1], parts[2]
			if y < 0 || y >= 10000 || math.Abs(m) > 120000 || math.Abs(d) > 3700000 {
				return exprNum
			}

			if y < 1900 {
				y += 1900
			}

			date, ok := exprLocalDate(y, m-1, d)
			if !ok || date.Year() < 1900 || date.Year() > 9999 {
				return exprNum
			}

			return date
		},
		"YEAR":    exprDatePart(func(t time.Time) int { return t.Year() }),
		"MONTH":   exprDatePart(func(t time.Time) int { return int(t.Month()) }),
		"DAY":     exprDatePart(func(t time.Time) int { return t.Day() }),
		"DATEDIF": exprDatedif,
		"WEEKDAY": func(args []interface{}, _ []*exprNode) interface{} {
			d, errD := exprToDate(exprArg(args, 0))
			kind, errKind := 1.0, exprError("")
			if exprArg(args, 1) != nil {
				kind, errKind = exprWholeArg(args, 1, 1)
			}

			if err := firstExprError(errD, errKind); err != "" {
				return err
			}

			day := int(d.Weekday())
			if kind == 3 {
				return float64((day + 6) % 7)
			}

			start, ok := exprWeekStarts[kind]
			if !ok {
				return exprNum
			}

			return float64((day-start+7)%7 + 1)
		},
	}

	maps.Copy(exprFunctions, exprExtraFunctions())
}
