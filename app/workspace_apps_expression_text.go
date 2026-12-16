// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"maps"
	"regexp"
	"strings"
	"unicode"
)

// The text functions after SUBSTITUTE, mirrored in expressionParser.js.

const (
	exprMaxTextUnits   = 32767
	exprMaxRegexText   = 5000
	exprMaxRegexUnits  = 200
	exprMaxResultUnits = 100000
)

func init() {
	maps.Copy(exprFunctions, map[string]exprFunction{
		"REPLACE":              exprReplace,
		"REPT":                 exprRept,
		"SEARCH":               exprSearch,
		"EXACT":                exprExact,
		"PROPER":               exprProper,
		"REGEX_MATCH":          exprRegexMatch,
		"REGEX_EXTRACT":        exprRegexExtract,
		"REGEX_REPLACE":        exprRegexReplace,
		"ENCODE_URL_COMPONENT": exprEncodeURLComponent,
		"TEXTJOIN":             exprTextJoin,
		"T":                    exprT,
	})
}

// exprMapCase changes the case of the letters of Latin, Greek and Cyrillic
// one code point to one, the same in the browser, whose own mapping also has
// one to many ones (ß to SS) that are left as they are here.
func exprMapCase(s string, upper bool) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(exprMapRune(r, upper))
	}

	return b.String()
}

func exprMapRune(r rune, upper bool) rune {
	if r >= 0x250 && (r < 0x370 || r > 0x4ff) && (r < 0x1e00 || r > 0x1eff) {
		return r
	}

	switch {
	case upper && (r == 0xdf || r == 0x19b || r == 0x149 || r == 0x1f0 || r == 0x390 || r == 0x3b0 || r >= 0x1e96 && r <= 0x1e9a):
		return r
	case !upper && r == 0x130:
		return r
	case upper:
		return unicode.ToUpper(r)
	}

	return unicode.ToLower(r)
}

func exprReplace(args []interface{}, _ []*exprNode) interface{} {
	text, errText := exprToText(exprArg(args, 0))
	start, errStart := exprWholeArg(args, 1, 1)
	count, errCount := exprWholeArg(args, 2, 0)
	repl, errRepl := exprToText(exprArg(args, 3))
	if err := firstExprError(errText, errStart, errCount, errRepl); err != "" {
		return err
	}

	if start < 1 || count < 0 {
		return exprValue
	}

	size := float64(utf16Len(text))
	from := int(min(start-1, size))
	to := int(min(start-1+count, size))

	return utf16Slice(text, 0, from) + repl + utf16Slice(text, to, int(size))
}

// exprRept repeats the text, to at most 32767 UTF-16 units as in a
// spreadsheet.
func exprRept(args []interface{}, _ []*exprNode) interface{} {
	text, errText := exprToText(exprArg(args, 0))
	n, errN := exprWholeArg(args, 1, 0)
	if err := firstExprError(errText, errN); err != "" {
		return err
	}

	if n < 0 {
		return exprValue
	}

	size := utf16Len(text)
	if size == 0 || n == 0 {
		return ""
	}

	if n*float64(size) > exprMaxTextUnits {
		return exprValue
	}

	return strings.Repeat(text, int(n))
}

// exprSearch is FIND without case, and without wildcards.
func exprSearch(args []interface{}, _ []*exprNode) interface{} {
	needle, errNeedle := exprToText(exprArg(args, 0))
	text, errText := exprToText(exprArg(args, 1))
	start, errStart := exprWholeArg(args, 2, 1)
	if err := firstExprError(errNeedle, errText, errStart); err != "" {
		return err
	}

	text = exprMapCase(text, false)
	needle = exprMapCase(needle, false)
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

func exprExact(args []interface{}, _ []*exprNode) interface{} {
	a, errA := exprToText(exprArg(args, 0))
	b, errB := exprToText(exprArg(args, 1))
	if err := firstExprError(errA, errB); err != "" {
		return err
	}

	return a == b
}

// exprProper makes the first letter of each run of letters a capital and
// the others small.
func exprProper(args []interface{}, _ []*exprNode) interface{} {
	text, err := exprToText(exprArg(args, 0))
	if err != "" {
		return err
	}

	var b strings.Builder
	inWord := false
	for _, r := range text {
		isLetter := unicode.IsLetter(r)
		if isLetter {
			r = exprMapRune(r, !inWord)
		}

		inWord = isLetter
		b.WriteRune(r)
	}

	return b.String()
}

func exprEncodeURLComponent(args []interface{}, _ []*exprNode) interface{} {
	text, err := exprToText(exprArg(args, 0))
	if err != "" {
		return err
	}

	const keep = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"
	const hex = "0123456789ABCDEF"

	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if strings.IndexByte(keep, c) >= 0 {
			b.WriteByte(c)
			continue
		}

		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}

	return b.String()
}

// exprTextJoin is TEXTJOIN(delimiter, ignore_empty, text, ...).
func exprTextJoin(args []interface{}, _ []*exprNode) interface{} {
	if len(args) < 3 {
		return exprValue
	}

	delimiter, errDelimiter := exprToText(args[0])
	ignoreEmpty, errIgnore := exprToBool(args[1])
	if err := firstExprError(errDelimiter, errIgnore); err != "" {
		return err
	}

	var parts []string
	for _, a := range args[2:] {
		s, err := exprToText(a)
		if err != "" {
			return err
		}

		if s == "" && ignoreEmpty {
			continue
		}

		parts = append(parts, s)
	}

	return strings.Join(parts, delimiter)
}

// exprT is the text itself, and nothing for what is not text.
func exprT(args []interface{}, _ []*exprNode) interface{} {
	switch v := exprArg(args, 0).(type) {
	case exprError:
		return v
	case string:
		return v
	}

	return ""
}

// The regular expressions are a subset that the browser's engine and Go's
// read the same, so a pattern is checked and written out again for each.
// Left out: flags, look-around, back references, named groups, POSIX and
// Unicode classes, and what lets either engine take exponential time
// (a repeated group holding a repeat or an alternative). Nothing a pattern
// can repeat may match nothing, nor hold a group, if it is repeated more
// than once.

const rxSpaces = `\t\n\x0b\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

type rxInfo struct {
	nullable bool
	caps     int
	quant    bool
	alt      bool
}

type rxParser struct {
	p      []rune
	i      int
	groups int
	quants int
}

// exprRegexpOf compiles a pattern of the subset, nil where it is not one.
func exprRegexpOf(pattern string) *regexp.Regexp {
	if pattern == "" || utf16Len(pattern) > exprMaxRegexUnits {
		return nil
	}

	p := &rxParser{p: []rune(pattern)}
	out, _, ok := p.alt(0)
	if !ok || p.i != len(p.p) {
		return nil
	}

	re, err := regexp.Compile(out)
	if err != nil {
		return nil
	}

	return re
}

func (p *rxParser) more() bool { return p.i < len(p.p) }

func (p *rxParser) at(k int) rune {
	if p.i+k < len(p.p) {
		return p.p[p.i+k]
	}

	return 0
}

func (p *rxParser) alt(depth int) (string, rxInfo, bool) {
	if depth > 5 {
		return "", rxInfo{}, false
	}

	var out strings.Builder
	info := rxInfo{}
	for {
		seq, seqInfo, ok := p.seq(depth)
		if !ok {
			return "", rxInfo{}, false
		}

		out.WriteString(seq)
		info.nullable = info.nullable || seqInfo.nullable
		info.caps += seqInfo.caps
		info.quant = info.quant || seqInfo.quant
		info.alt = info.alt || seqInfo.alt
		if p.more() && p.at(0) == '|' {
			p.i++
			out.WriteByte('|')
			info.alt = true

			continue
		}

		return out.String(), info, true
	}
}

func (p *rxParser) seq(depth int) (string, rxInfo, bool) {
	var out strings.Builder
	info := rxInfo{nullable: true}
	for p.more() && p.at(0) != '|' && (p.at(0) != ')' || depth == 0) {
		text, atom, ok := p.quantified(depth)
		if !ok {
			return "", rxInfo{}, false
		}

		out.WriteString(text)
		info.nullable = info.nullable && atom.nullable
		info.caps += atom.caps
		info.quant = info.quant || atom.quant
		info.alt = info.alt || atom.alt
	}

	return out.String(), info, true
}

func (p *rxParser) quantified(depth int) (string, rxInfo, bool) {
	text, atom, kind, ok := p.atom(depth)
	if !ok {
		return "", rxInfo{}, false
	}

	quant, least, most, found, ok := p.quantifier()
	if !ok {
		return "", rxInfo{}, false
	}

	if !found {
		return text, atom, true
	}

	// A group's own capture is not one inside it.
	inner := atom.caps
	if kind == 'c' {
		inner--
	}

	if kind == 'a' || atom.nullable || most > 1 && (atom.quant || atom.alt || inner > 0) {
		return "", rxInfo{}, false
	}

	if p.quants++; p.quants > 6 {
		return "", rxInfo{}, false
	}

	atom.quant = true
	atom.nullable = least == 0

	return text + quant, atom, true
}

// quantifier reads *, +, ?, {n}, {n,} or {n,m}, with a ? after for the
// fewest. Another one right after is not a pattern.
func (p *rxParser) quantifier() (text string, least, most int, found, ok bool) {
	if !p.more() {
		return "", 0, 0, false, true
	}

	switch p.at(0) {
	case '*':
		least, most = 0, 1000
		p.i++
		text = "*"
	case '+':
		least, most = 1, 1000
		p.i++
		text = "+"
	case '?':
		least, most = 0, 1
		p.i++
		text = "?"
	case '{':
		start := p.i
		p.i++
		a, okA := p.number()
		if !okA {
			return "", 0, 0, false, false
		}

		least, most = a, a
		if p.at(0) == ',' {
			p.i++
			most = 1000
			if p.at(0) != '}' {
				b, okB := p.number()
				if !okB || b < a {
					return "", 0, 0, false, false
				}

				most = b
			}
		}

		if p.at(0) != '}' {
			return "", 0, 0, false, false
		}

		p.i++
		text = string(p.p[start:p.i])
	default:
		return "", 0, 0, false, true
	}

	if p.more() && p.at(0) == '?' {
		p.i++
		text += "?"
	}

	if p.more() {
		switch p.at(0) {
		case '*', '+', '?', '{':
			return "", 0, 0, false, false
		}
	}

	return text, least, most, true, true
}

func (p *rxParser) number() (int, bool) {
	n, digits := 0, 0
	for p.more() && p.at(0) >= '0' && p.at(0) <= '9' {
		n = n*10 + int(p.at(0)-'0')
		digits++
		p.i++
		if digits > 3 {
			return 0, false
		}
	}

	return n, digits > 0 && n <= 100
}

// atom reads one thing a quantifier may follow, and says what it was: 'c' a
// capture group, 'a' a zero width one such as ^, 'o' any other.
func (p *rxParser) atom(depth int) (string, rxInfo, rune, bool) {
	c := p.at(0)
	p.i++
	switch c {
	case '(':
		kind, head := 'c', "("
		if p.at(0) == '?' {
			if p.at(1) != ':' {
				return "", rxInfo{}, 0, false
			}

			p.i += 2
			kind, head = 'o', "(?:"
		} else if p.groups++; p.groups > 9 {
			return "", rxInfo{}, 0, false
		}

		body, info, ok := p.alt(depth + 1)
		if !ok || p.at(0) != ')' {
			return "", rxInfo{}, 0, false
		}

		p.i++
		if kind == 'c' {
			info.caps++
		}

		return head + body + ")", info, kind, true
	case '[':
		text, ok := p.class()

		return text, rxInfo{}, 'o', ok
	case '.':
		return `[^\n\r\x{2028}\x{2029}]`, rxInfo{}, 'o', true
	case '^', '$':
		return string(c), rxInfo{nullable: true}, 'a', true
	case '\\':
		e := p.at(0)
		p.i++
		switch e {
		case 'd', 'D', 'w', 'W':
			return `\` + string(e), rxInfo{}, 'o', true
		case 's':
			return `[` + rxSpaces + `]`, rxInfo{}, 'o', true
		case 'S':
			return `[^` + rxSpaces + `]`, rxInfo{}, 'o', true
		case 'b', 'B':
			return `\` + string(e), rxInfo{nullable: true}, 'a', true
		case 'n', 'r', 't':
			return `\` + string(e), rxInfo{}, 'o', true
		}

		if e != 0 && strings.ContainsRune(`^$.*+?()[]{}|\/`, e) {
			return `\` + string(e), rxInfo{}, 'o', true
		}

		return "", rxInfo{}, 0, false
	case 0, '*', '+', '?', '{', '}', ']', '|', ')':
		return "", rxInfo{}, 0, false
	}

	return string(c), rxInfo{}, 'o', true
}

type rxUnit struct {
	text   string
	r      rune
	single bool
}

// class reads what is after a [ up to its ].
func (p *rxParser) class() (string, bool) {
	var out strings.Builder
	out.WriteByte('[')
	if p.at(0) == '^' {
		out.WriteByte('^')
		p.i++
	}

	first := true
	for p.more() && p.at(0) != ']' {
		u, ok := p.unit(first)
		if !ok {
			return "", false
		}

		first = false
		if u.single && p.at(0) == '-' && p.at(1) != ']' && p.at(1) != 0 {
			p.i++
			v, ok := p.unit(false)
			if !ok || !v.single || v.r < u.r {
				return "", false
			}

			out.WriteString(u.text + "-" + v.text)

			continue
		}

		out.WriteString(u.text)
	}

	if !p.more() || out.Len() == 1 || out.String() == "[^" {
		return "", false
	}

	p.i++
	out.WriteByte(']')

	return out.String(), true
}

func (p *rxParser) unit(first bool) (rxUnit, bool) {
	c := p.at(0)
	p.i++
	switch c {
	case 0, '[', ']':
		return rxUnit{}, false
	case '-':
		if !first && p.at(0) != ']' {
			return rxUnit{}, false
		}

		return rxUnit{`\-`, '-', true}, true
	case '\\':
		e := p.at(0)
		p.i++
		switch e {
		case 'd', 'w':
			return rxUnit{text: `\` + string(e)}, true
		case 's':
			return rxUnit{text: rxSpaces}, true
		case 'n':
			return rxUnit{`\n`, '\n', true}, true
		case 'r':
			return rxUnit{`\r`, '\r', true}, true
		case 't':
			return rxUnit{`\t`, '\t', true}, true
		}

		if e != 0 && strings.ContainsRune(`^$.*+?()[]{}|\/-`, e) {
			return rxUnit{`\` + string(e), e, true}, true
		}

		return rxUnit{}, false
	case '^':
		return rxUnit{`\^`, c, true}, true
	}

	return rxUnit{string(c), c, true}, true
}

// exprRegexArgs reads the text and the pattern, and compiles the pattern.
func exprRegexArgs(args []interface{}) (string, *regexp.Regexp, interface{}) {
	text, errText := exprToText(exprArg(args, 0))
	pattern, errPattern := exprToText(exprArg(args, 1))
	if err := firstExprError(errText, errPattern); err != "" {
		return "", nil, err
	}

	if utf16Len(text) > exprMaxRegexText {
		return "", nil, exprValue
	}

	re := exprRegexpOf(pattern)
	if re == nil {
		return "", nil, exprValue
	}

	return text, re, nil
}

func exprRegexMatch(args []interface{}, _ []*exprNode) interface{} {
	text, re, fail := exprRegexArgs(args)
	if fail != nil {
		return fail
	}

	return re.MatchString(text)
}

// exprRegexExtract is the first match, or its first group where the pattern
// has one; nothing where it does not match.
func exprRegexExtract(args []interface{}, _ []*exprNode) interface{} {
	text, re, fail := exprRegexArgs(args)
	if fail != nil {
		return fail
	}

	m := re.FindStringSubmatchIndex(text)
	if m == nil {
		return ""
	}

	k := 0
	if re.NumSubexp() > 0 {
		k = 1
	}

	if m[2*k] < 0 {
		return ""
	}

	return text[m[2*k]:m[2*k+1]]
}

// exprRegexReplace replaces every match; $0 to $9 in the replacement are the
// match and its groups, $$ is a $. A match with nothing in it right after
// the one before is skipped, as FindAll does and the browser's side does.
func exprRegexReplace(args []interface{}, _ []*exprNode) interface{} {
	text, re, fail := exprRegexArgs(args)
	if fail != nil {
		return fail
	}

	repl, err := exprToText(exprArg(args, 2))
	if err != "" {
		return err
	}

	var out strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		out.WriteString(text[last:m[0]])
		for i := 0; i < len(repl); i++ {
			if repl[i] != '$' || i+1 == len(repl) {
				out.WriteByte(repl[i])
				continue
			}

			next := repl[i+1]
			switch {
			case next == '$':
				out.WriteByte('$')
				i++
			case next >= '0' && next <= '9':
				if k := int(next - '0'); 2*k+1 < len(m) && m[2*k] >= 0 {
					out.WriteString(text[m[2*k]:m[2*k+1]])
				}

				i++
			default:
				out.WriteByte('$')
			}
		}

		last = m[1]
		if utf16Len(out.String()) > exprMaxResultUnits {
			return exprValue
		}
	}

	out.WriteString(text[last:])
	if utf16Len(out.String()) > exprMaxResultUnits {
		return exprValue
	}

	return out.String()
}
