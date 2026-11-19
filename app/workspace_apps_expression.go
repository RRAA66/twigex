// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// An advanced formula is worked out here as expressionParser.js works it out
// on screen, so a saved total matches the one the submitter saw. Values carry
// JavaScript's types: nil is undefined, exprNull is null, float64, string,
// bool, time.Time for a Date and exprObject for an array or object.

const (
	maxExpressionLength = 4000
	maxExpressionDepth  = 100
	dayMillis           = 86400000.0
	// The range of a JavaScript Date, in milliseconds either side of 1970.
	maxDateMillis = 8.64e15
)

var errExpression = errors.New("invalid expression")

type exprNull struct{}

type exprObject struct{ text string }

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
	if len(source) > maxExpressionLength {
		return nil, false
	}

	tokens, err := tokenizeExpression(source)
	if err != nil {
		return nil, false
	}

	p := &exprParser{tokens: tokens}
	ast, err := p.parse()
	if err != nil || !expressionNamesKnown(ast, lookup) {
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
	for _, op := range []string{"==", "!=", "<=", ">=", "&&", "||"} {
		if strings.HasPrefix(s, op) {
			return op
		}
	}

	if strings.ContainsRune("-+*/%()<>,!", rune(s[0])) {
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

func jsTrim(s string) string {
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
	{"==", "!="},
	{"<", "<=", ">", ">="},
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
		return p.call(strings.ToUpper(t.text))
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
		if _, ok := lookup(jsTrim(node.name)); !ok {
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

func evalExpressionNode(node *exprNode, lookup func(string) (interface{}, bool)) interface{} {
	switch node.kind {
	case "literal":
		return node.value
	case "field":
		v, _ := lookup(jsTrim(node.name))
		return exprFieldValue(v)
	case "unary":
		v := evalExpressionNode(node.left, lookup)
		if node.op == "-" {
			return -exprNumber(v)
		}

		return !exprTruthy(v)
	case "logical":
		left := evalExpressionNode(node.left, lookup)
		if exprTruthy(left) == (node.op == "&&") {
			return evalExpressionNode(node.right, lookup)
		}

		return left
	case "binary":
		return exprBinary(node.op, evalExpressionNode(node.left, lookup), evalExpressionNode(node.right, lookup))
	}

	args := make([]interface{}, len(node.args))
	for i, a := range node.args {
		args[i] = evalExpressionNode(a, lookup)
	}

	return exprFunctions[node.name](args)
}

// exprFieldValue turns a submitted answer into the value the screen reads.
func exprFieldValue(v interface{}) interface{} {
	switch val := v.(type) {
	case nil, exprNull, float64, string, bool:
		return val
	case []interface{}:
		parts := make([]string, len(val))
		for i, item := range val {
			if _, isNull := item.(exprNull); item != nil && !isNull {
				parts[i] = exprString(exprFieldValue(item))
			}
		}

		return exprObject{text: strings.Join(parts, ",")}
	}

	return exprObject{text: "[object Object]"}
}

func exprBinary(op string, left, right interface{}) interface{} {
	if l, r, ok := exprDates(left, right); ok {
		switch op {
		case "-":
			return jsRound((exprMillis(l) - exprMillis(r)) / dayMillis)
		case "<", "<=", ">", ">=", "==", "!=":
			left, right = exprMillis(l), exprMillis(r)
		}
	} else if moved, ok := exprDateShift(op, left, right); ok {
		return moved
	}

	switch op {
	case "+":
		if exprConcatenates(left) || exprConcatenates(right) {
			return exprString(left) + exprString(right)
		}

		return exprNumber(left) + exprNumber(right)
	case "-":
		return exprNumber(left) - exprNumber(right)
	case "*":
		return exprNumber(left) * exprNumber(right)
	case "/":
		return exprNumber(left) / exprNumber(right)
	case "%":
		return math.Mod(exprNumber(left), exprNumber(right))
	case "==":
		return exprEqual(left, right)
	case "!=":
		return !exprEqual(left, right)
	case "<":
		return exprNumber(left) < exprNumber(right)
	case "<=":
		return exprNumber(left) <= exprNumber(right)
	case ">":
		return exprNumber(left) > exprNumber(right)
	}

	return exprNumber(left) >= exprNumber(right)
}

func exprConcatenates(v interface{}) bool {
	s, ok := v.(string)
	return ok && math.IsNaN(exprNumber(s))
}

func exprEqual(left, right interface{}) bool {
	return exprNumber(left) == exprNumber(right) || exprString(left) == exprString(right)
}

// exprDates answers both sides as dates, where both are.
func exprDates(left, right interface{}) (time.Time, time.Time, bool) {
	l, lok := exprAsDate(left)
	r, rok := exprAsDate(right)

	return l, r, lok && rok
}

// exprDateShift moves a date by a number of days: date + n, date - n or
// n + date.
func exprDateShift(op string, left, right interface{}) (interface{}, bool) {
	if op != "+" && op != "-" {
		return nil, false
	}

	if l, ok := exprAsDate(left); ok {
		n := exprNumber(right)
		if !isFinite(n) {
			return nil, false
		}

		if op == "-" {
			n = -n
		}

		return exprAddDays(l, n), true
	}

	if r, ok := exprAsDate(right); ok && op == "+" {
		n := exprNumber(left)
		if !isFinite(n) {
			return nil, false
		}

		return exprAddDays(r, n), true
	}

	return nil, false
}

// exprAsDate reads a Date, or text that starts as a date field's value does,
// as asDate in expressionParser.js; other text such as "2026" is a number.
func exprAsDate(v interface{}) (time.Time, bool) {
	switch val := v.(type) {
	case time.Time:
		return val, true
	case string:
		t := jsTrim(val)
		if len(t) >= 10 && isDigit(t[0]) && isDigit(t[1]) && isDigit(t[2]) && isDigit(t[3]) && t[4] == '-' &&
			isDigit(t[5]) && isDigit(t[6]) && t[7] == '-' && isDigit(t[8]) && isDigit(t[9]) {
			return coerceExprDate(val)
		}
	}

	return time.Time{}, false
}

// exprAddDays moves a date as setDate(getDate() + n) does, which drops what
// is after the point of the new day of the month.
func exprAddDays(d time.Time, n float64) interface{} {
	day := math.Trunc(float64(d.Day()) + n)
	if math.Abs(day) > maxDateMillis/dayMillis {
		return math.NaN()
	}

	moved := time.Date(d.Year(), d.Month(), int(day), d.Hour(), d.Minute(), d.Second(), d.Nanosecond(), time.Local)
	if !exprDateInRange(moved) {
		return math.NaN()
	}

	return moved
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
	case bool:
		if val {
			return time.UnixMilli(1), true
		}

		return time.UnixMilli(0), true
	case exprObject:
		return parseExprDate(val.text)
	case string:
		if val == "" {
			return time.Time{}, false
		}

		s := stripFormulaQuotes(jsTrim(val))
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

// exprNumber is toNum in expressionParser.js.
func exprNumber(v interface{}) float64 {
	switch val := v.(type) {
	case bool:
		if val {
			return 1
		}

		return 0
	case float64, string:
		if n, ok := formulaNumber(val); ok {
			return n
		}
	}

	return math.NaN()
}

func exprTruthy(v interface{}) bool {
	switch val := v.(type) {
	case nil, exprNull:
		return false
	case string:
		return val != "" && val != "0"
	case float64:
		return val != 0 && !math.IsNaN(val)
	case bool:
		return val
	}

	return true
}

// exprFalsy is JavaScript's own falsiness, which unlike exprTruthy takes the
// text "0" as true.
func exprFalsy(v interface{}) bool {
	if s, ok := v.(string); ok {
		return s == ""
	}

	return !exprTruthy(v)
}

// exprString is String(v).
func exprString(v interface{}) string {
	switch val := v.(type) {
	case nil:
		return "undefined"
	case exprNull:
		return "null"
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case float64:
		return jsNumberString(val)
	case time.Time:
		name, _ := val.Zone()
		return val.Format("Mon Jan 02 2006 15:04:05 GMT-0700") + " (" + name + ")"
	case exprObject:
		return val.text
	}

	return ""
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

// exprParseInt is parseInt(v, 10), NaN where no digits lead.
func exprParseInt(v interface{}) float64 {
	s := strings.TrimLeftFunc(exprString(v), isJSSpace)
	sign := 1.0
	if s != "" && (s[0] == '-' || s[0] == '+') {
		if s[0] == '-' {
			sign = -1
		}

		s = s[1:]
	}

	end := 0
	for end < len(s) && isDigit(s[end]) {
		end++
	}

	if end == 0 {
		return math.NaN()
	}

	n, _ := strconv.ParseFloat(s[:end], 64)

	return sign * n
}

// exprCount is parseInt(v ?? fallback, 10) || fallback.
func exprCount(args []interface{}, i int, fallback float64) float64 {
	n := exprParseInt(exprArgOr(args, i, fallback))
	if math.IsNaN(n) || n == 0 {
		return fallback
	}

	return n
}

// exprArgOr is args[i] ?? fallback.
func exprArgOr(args []interface{}, i int, fallback interface{}) interface{} {
	if i >= len(args) {
		return fallback
	}

	if _, isNull := args[i].(exprNull); args[i] == nil || isNull {
		return fallback
	}

	return args[i]
}

func exprArg(args []interface{}, i int) interface{} {
	if i < len(args) {
		return args[i]
	}

	return nil
}

func exprNumbers(args []interface{}) []float64 {
	nums := make([]float64, len(args))
	for i, a := range args {
		nums[i] = exprNumber(a)
	}

	return nums
}

// exprText is String(v ?? "") and also the a == null ? "" : String(a) of
// LEFT, RIGHT, MID and CONCAT.
func exprText(v interface{}) string {
	if _, isNull := v.(exprNull); v == nil || isNull {
		return ""
	}

	return exprString(v)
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

func exprRound(args []interface{}, roundFn func(float64) float64, digits float64) interface{} {
	n := exprNumber(exprArg(args, 0))
	if !isFinite(n) || !isFinite(digits) {
		return math.NaN()
	}

	factor := math.Pow(10, digits)

	return roundFn(n*factor) / factor
}

// exprRoundDigits is Math.max(0, toNum(args[1] ?? 0) || 0).
func exprRoundDigits(args []interface{}) float64 {
	d := exprNumber(exprArgOr(args, 1, 0.0))
	if math.IsNaN(d) {
		d = 0
	}

	return math.Max(0, d)
}

func exprMinMax(args []interface{}, pick func(a, b float64) float64, start float64) interface{} {
	result := start
	for _, n := range exprNumbers(args) {
		if math.IsNaN(n) {
			return math.NaN()
		}

		result = pick(result, n)
	}

	return result
}

func exprTax(args []interface{}, factor func(rate float64) float64) interface{} {
	nums := exprNumbers(args)
	for len(nums) < 3 {
		nums = append(nums, math.NaN())
	}

	qty, price, rate := nums[0], nums[1], nums[2]
	if !isFinite(qty) || !isFinite(price) || !isFinite(rate) {
		return math.NaN()
	}

	return jsRound(qty*price*factor(rate)*100) / 100
}

func exprDatePart(args []interface{}, part func(time.Time) int) interface{} {
	d, ok := coerceExprDate(exprArg(args, 0))
	if !ok {
		return math.NaN()
	}

	return float64(part(d.In(time.Local)))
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

func exprDatedif(args []interface{}) interface{} {
	s, sok := coerceExprDate(exprArg(args, 0))
	e, eok := coerceExprDate(exprArg(args, 1))
	if !sok || !eok {
		return math.NaN()
	}

	s, e = s.In(time.Local), e.In(time.Local)
	unit := exprArgOr(args, 2, "D")
	if exprFalsy(unit) {
		unit = "D"
	}

	switch strings.ToUpper(exprString(unit)) {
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

	return math.NaN()
}

func exprConcat(args []interface{}) interface{} {
	var b strings.Builder
	for _, a := range args {
		b.WriteString(exprText(a))
	}

	return b.String()
}

// exprFunctions is BUILTIN_FUNCTIONS in expressionParser.js.
var exprFunctions map[string]func(args []interface{}) interface{}

func init() {
	exprFunctions = map[string]func(args []interface{}) interface{}{
		"ROUND": func(args []interface{}) interface{} {
			digits := 0.0
			if len(args) > 1 {
				digits = exprNumber(args[1])
			}

			return exprRound(args, jsRound, digits)
		},
		"ROUNDUP": func(args []interface{}) interface{} {
			return exprRound(args, math.Ceil, exprRoundDigits(args))
		},
		"ROUNDDOWN": func(args []interface{}) interface{} {
			return exprRound(args, math.Floor, exprRoundDigits(args))
		},
		"ABS": func(args []interface{}) interface{} {
			return math.Abs(exprNumber(exprArg(args, 0)))
		},
		"MIN": func(args []interface{}) interface{} {
			return exprMinMax(args, math.Min, math.Inf(1))
		},
		"MAX": func(args []interface{}) interface{} {
			return exprMinMax(args, math.Max, math.Inf(-1))
		},
		"SUM": func(args []interface{}) interface{} {
			sum := 0.0
			for _, n := range exprNumbers(args) {
				sum += n
			}

			return sum
		},
		"AVERAGE": func(args []interface{}) interface{} {
			if len(args) == 0 {
				return 0.0
			}

			sum := 0.0
			for _, n := range exprNumbers(args) {
				sum += n
			}

			return sum / float64(len(args))
		},
		"PRODUCT": func(args []interface{}) interface{} {
			product := 1.0
			for _, n := range exprNumbers(args) {
				product *= n
			}

			return product
		},
		"POWER": func(args []interface{}) interface{} {
			base, exp := exprNumber(exprArg(args, 0)), exprNumber(exprArg(args, 1))
			// Go's Pow answers 1 for these; JavaScript's ** answers NaN.
			if math.IsNaN(exp) || math.Abs(base) == 1 && math.IsInf(exp, 0) {
				return math.NaN()
			}

			return math.Pow(base, exp)
		},
		"SQRT": func(args []interface{}) interface{} {
			return math.Sqrt(exprNumber(exprArg(args, 0)))
		},
		"IF": func(args []interface{}) interface{} {
			if exprTruthy(exprArg(args, 0)) {
				return exprArg(args, 1)
			}

			return exprArg(args, 2)
		},
		"AND": func(args []interface{}) interface{} {
			for _, a := range args {
				if !exprTruthy(a) {
					return false
				}
			}

			return true
		},
		"OR": func(args []interface{}) interface{} {
			for _, a := range args {
				if exprTruthy(a) {
					return true
				}
			}

			return false
		},
		"NOT": func(args []interface{}) interface{} {
			return !exprTruthy(exprArg(args, 0))
		},
		"CONCAT":      exprConcat,
		"CONCATENATE": exprConcat,
		"LEN": func(args []interface{}) interface{} {
			return float64(utf16Len(exprText(exprArg(args, 0))))
		},
		"TRIM": func(args []interface{}) interface{} {
			return strings.Join(strings.FieldsFunc(exprText(exprArg(args, 0)), isJSSpace), " ")
		},
		"UPPER": func(args []interface{}) interface{} {
			return strings.ToUpper(exprText(exprArg(args, 0)))
		},
		"LOWER": func(args []interface{}) interface{} {
			return strings.ToLower(exprText(exprArg(args, 0)))
		},
		"LEFT": func(args []interface{}) interface{} {
			s := exprText(exprArg(args, 0))
			n := exprCount(args, 1, 1)

			return utf16Slice(s, 0, int(math.Min(math.Max(0, n), float64(utf16Len(s)))))
		},
		"RIGHT": func(args []interface{}) interface{} {
			s := exprText(exprArg(args, 0))
			n := math.Min(math.Max(0, exprCount(args, 1, 1)), float64(utf16Len(s)))
			if n == 0 {
				return s
			}

			return utf16Slice(s, utf16Len(s)-int(n), utf16Len(s))
		},
		"MID": func(args []interface{}) interface{} {
			s := exprText(exprArg(args, 0))
			size := float64(utf16Len(s))
			start := math.Min(math.Max(0, exprCount(args, 1, 1)-1), size)
			length := math.Max(0, exprCount(args, 2, 1))

			return utf16Slice(s, int(start), int(math.Min(start+length, size)))
		},
		"TAX_TOTAL": func(args []interface{}) interface{} {
			return exprTax(args, func(rate float64) float64 { return 1 + rate/100 })
		},
		"TAX_AMOUNT": func(args []interface{}) interface{} {
			return exprTax(args, func(rate float64) float64 { return rate / 100 })
		},
		"TODAY": func([]interface{}) interface{} {
			now := time.Now()
			return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
		},
		"NOW": func([]interface{}) interface{} {
			return time.UnixMilli(time.Now().UnixMilli())
		},
		"DATE": func(args []interface{}) interface{} {
			y := exprParseInt(exprArg(args, 0))
			if math.IsNaN(y) {
				y = 0
			}

			d, ok := exprLocalDate(y, exprCount(args, 1, 1)-1, exprCount(args, 2, 1))
			if !ok {
				return math.NaN()
			}

			return d
		},
		"YEAR": func(args []interface{}) interface{} {
			return exprDatePart(args, func(t time.Time) int { return t.Year() })
		},
		"MONTH": func(args []interface{}) interface{} {
			return exprDatePart(args, func(t time.Time) int { return int(t.Month()) })
		},
		"DAY": func(args []interface{}) interface{} {
			return exprDatePart(args, func(t time.Time) int { return t.Day() })
		},
		"DATEDIF": exprDatedif,
		"WEEKDAY": func(args []interface{}) interface{} {
			d, ok := coerceExprDate(exprArg(args, 0))
			if !ok {
				return math.NaN()
			}

			weekday := float64(d.In(time.Local).Weekday())
			if kind := exprCount(args, 1, 1); kind == 2 || kind == 3 {
				if weekday == 0 {
					return 7.0
				}

				return weekday
			}

			return weekday + 1
		},
	}
}
