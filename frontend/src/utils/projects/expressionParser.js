// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// A small recursive-descent parser/evaluator for infix arithmetic and
// comparison expressions, layered on top of (not replacing) formulas.js's
// existing curated function-call library. Every formula stored as
// {name, args} keeps evaluating exactly as before via evaluateFormulaForRow;
// this is a second, independent formula shape — {type: "expression", source}
// — for the cases that flat function calls can't express, e.g.
// "([Price] - [Discount]) * [Qty] * (1 + [TaxRate] / 100)".
//
// Grammar (standard precedence, lowest to highest binding):
//   expression := logicalOr
//   logicalOr   := logicalAnd ("||" logicalAnd)*
//   logicalAnd  := equality ("&&" equality)*
//   equality    := comparison (("=="|"!=") comparison)*
//   comparison  := additive (("<"|"<="|">"|">=") additive)*
//   additive    := multiplicative (("+"|"-") multiplicative)*
//   multiplicative := unary (("*"|"/"|"%") unary)*
//   unary       := ("-"|"!")? primary
//   primary     := NUMBER | STRING | "[" field name "]" | IDENT "(" args ")"
//                | "(" expression ")"
//
// Field references use bracket syntax — [Field Name] — since header names
// may contain spaces and punctuation that bare identifiers can't.

import { coerceDate, datedif } from "./dateCoercion";

// Kept at parity with formulas.js's own function library (same names, same
// semantics — LEFT/RIGHT/MID 1-indexed, ROUNDUP/ROUNDDOWN directional,
// TAX_TOTAL/TAX_AMOUNT's exact formulas, date functions via the coerceDate/
// datedif helpers shared through dateCoercion.js) wherever a function makes
// sense without row/column context Advanced mode doesn't have.
const BUILTIN_FUNCTIONS = {
    ROUND: (args) => {
        const n = toNum(args[0]);
        const digits = args.length > 1 ? toNum(args[1]) : 0;

        if (!Number.isFinite(n) || !Number.isFinite(digits)) return NaN;
        const factor = 10 ** digits;

        return Math.round(n * factor) / factor;
    },
    ROUNDUP: (args) => {
        const n = toNum(args[0]);
        const digits = Math.max(0, toNum(args[1] ?? 0) || 0);

        if (!Number.isFinite(n)) return NaN;
        const factor = 10 ** digits;

        return Math.ceil(n * factor) / factor;
    },
    ROUNDDOWN: (args) => {
        const n = toNum(args[0]);
        const digits = Math.max(0, toNum(args[1] ?? 0) || 0);

        if (!Number.isFinite(n)) return NaN;
        const factor = 10 ** digits;

        return Math.floor(n * factor) / factor;
    },
    ABS: (args) => Math.abs(toNum(args[0])),
    MIN: (args) => Math.min(...args.map(toNum)),
    MAX: (args) => Math.max(...args.map(toNum)),
    SUM: (args) => args.map(toNum).reduce((a, b) => a + b, 0),
    AVERAGE: (args) => {
        const nums = args.map(toNum);

        return nums.length ? nums.reduce((a, b) => a + b, 0) / nums.length : 0;
    },
    PRODUCT: (args) => args.map(toNum).reduce((a, b) => a * b, 1),
    POWER: (args) => toNum(args[0]) ** toNum(args[1]),
    SQRT: (args) => Math.sqrt(toNum(args[0])),
    IF: (args) => (truthy(args[0]) ? args[1] : args[2]),
    AND: (args) => args.every(truthy),
    OR: (args) => args.some(truthy),
    NOT: (args) => !truthy(args[0]),
    CONCAT: (args) => args.map((a) => (a == null ? "" : String(a))).join(""),
    CONCATENATE: (args) => args.map((a) => (a == null ? "" : String(a))).join(""),
    LEN: (args) => String(args[0] ?? "").length,
    TRIM: (args) =>
        String(args[0] ?? "")
            .trim()
            .replace(/\s+/g, " "),
    UPPER: (args) => String(args[0] ?? "").toUpperCase(),
    LOWER: (args) => String(args[0] ?? "").toLowerCase(),
    LEFT: (args) => {
        const s = args[0] == null ? "" : String(args[0]);
        const n = parseInt(args[1] ?? 1, 10) || 1;

        return s.slice(0, Math.max(0, n));
    },
    RIGHT: (args) => {
        const s = args[0] == null ? "" : String(args[0]);
        const n = parseInt(args[1] ?? 1, 10) || 1;

        return s.slice(-Math.max(0, n));
    },
    MID: (args) => {
        const s = args[0] == null ? "" : String(args[0]);
        const start1 = parseInt(args[1] ?? 1, 10) || 1;
        const len = Math.max(0, parseInt(args[2] ?? 1, 10) || 1);
        const start0 = Math.max(0, start1 - 1);

        return s.substring(start0, start0 + len);
    },
    // qty * price * (1 + taxRate/100) -- the tax-inclusive total.
    TAX_TOTAL: (args) => {
        const [qty, price, taxRate] = args.map(toNum);

        if (![qty, price, taxRate].every(Number.isFinite)) return NaN;

        return Math.round(qty * price * (1 + taxRate / 100) * 100) / 100;
    },
    // qty * price * taxRate/100 -- the tax portion only.
    TAX_AMOUNT: (args) => {
        const [qty, price, taxRate] = args.map(toNum);

        if (![qty, price, taxRate].every(Number.isFinite)) return NaN;

        return Math.round(qty * price * (taxRate / 100) * 100) / 100;
    },
    TODAY: () => {
        const d = new Date();

        d.setHours(0, 0, 0, 0);

        return d;
    },
    NOW: () => new Date(),
    DATE: (args) => {
        const y = parseInt(args[0], 10) || 0;
        const m = (parseInt(args[1], 10) || 1) - 1;
        const d = parseInt(args[2], 10) || 1;
        const dt = new Date(y, m, d);

        return Number.isNaN(dt.getTime()) ? NaN : dt;
    },
    YEAR: (args) => {
        const d = coerceDate(args[0]);

        return d ? d.getFullYear() : NaN;
    },
    MONTH: (args) => {
        const d = coerceDate(args[0]);

        return d ? d.getMonth() + 1 : NaN;
    },
    DAY: (args) => {
        const d = coerceDate(args[0]);

        return d ? d.getDate() : NaN;
    },
    DATEDIF: (args) => {
        const out = datedif(args[0], args[1], args[2] ?? "D");

        return out == null ? NaN : out;
    },
    WEEKDAY: (args) => {
        const d = coerceDate(args[0]);

        if (!d) return NaN;
        const type = parseInt(args[1] ?? 1, 10) || 1;
        const js = d.getDay(); // 0=Sun..6=Sat

        if (type === 2 || type === 3) return js === 0 ? 7 : js; // Mon=1..Sun=7

        return js + 1; // Sun=1..Sat=7
    },
};

function toNum(v) {
    if (typeof v === "number") return v;
    if (typeof v === "boolean") return v ? 1 : 0;
    if (typeof v === "string") {
        const n = parseFloat(v.replace(",", "."));

        return Number.isFinite(n) ? n : NaN;
    }

    return NaN;
}

function truthy(v) {
    if (typeof v === "string") return v !== "" && v !== "0";

    return !!v;
}

const TOKEN_PATTERN =
    /\s*(?:(\d+\.?\d*)|(\[[^\]]*\])|("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')|([A-Za-z_][A-Za-z0-9_]*)|(==|!=|<=|>=|&&|\|\||[-+*/%()<>,!]))/y;

class ParseError extends Error {}

function tokenize(source) {
    const tokens = [];
    let pos = 0;

    TOKEN_PATTERN.lastIndex = 0;
    while (pos < source.length) {
        TOKEN_PATTERN.lastIndex = pos;
        const m = TOKEN_PATTERN.exec(source);

        if (!m || m.index !== pos) {
            if (/\s/.test(source[pos])) {
                pos++;
                continue;
            }

            throw new ParseError(`Unexpected character "${source[pos]}" at position ${pos}`);
        }

        const [full, number, field, string, ident, op] = m;

        if (number !== undefined) tokens.push({ type: "number", value: parseFloat(number) });
        else if (field !== undefined) tokens.push({ type: "field", value: field.slice(1, -1) });
        else if (string !== undefined) {
            tokens.push({
                type: "string",
                value: string.slice(1, -1).replace(/\\(.)/g, "$1"),
            });
        } else if (ident !== undefined) tokens.push({ type: "ident", value: ident });
        else if (op !== undefined) tokens.push({ type: "op", value: op });
        pos += full.length;
    }

    tokens.push({ type: "eof", value: null });

    return tokens;
}

// parse is a recursive-descent parser producing an AST per the grammar
// documented at the top of this file.
function parse(tokens) {
    let pos = 0;
    const peek = () => tokens[pos];
    const advance = () => tokens[pos++];

    function expect(type, value) {
        const t = peek();

        if (t.type !== type || (value !== undefined && t.value !== value)) {
            throw new ParseError(`Expected ${value ?? type} but got "${t.value ?? t.type}"`);
        }

        return advance();
    }

    function parseExpression() {
        return parseLogicalOr();
    }

    function parseLogicalOr() {
        let left = parseLogicalAnd();

        while (peek().type === "op" && peek().value === "||") {
            advance();
            left = { type: "logical", op: "||", left, right: parseLogicalAnd() };
        }

        return left;
    }

    function parseLogicalAnd() {
        let left = parseEquality();

        while (peek().type === "op" && peek().value === "&&") {
            advance();
            left = { type: "logical", op: "&&", left, right: parseEquality() };
        }

        return left;
    }

    function parseEquality() {
        let left = parseComparison();

        while (peek().type === "op" && ["==", "!="].includes(peek().value)) {
            const op = advance().value;

            left = { type: "binary", op, left, right: parseComparison() };
        }

        return left;
    }

    function parseComparison() {
        let left = parseAdditive();

        while (peek().type === "op" && ["<", "<=", ">", ">="].includes(peek().value)) {
            const op = advance().value;

            left = { type: "binary", op, left, right: parseAdditive() };
        }

        return left;
    }

    function parseAdditive() {
        let left = parseMultiplicative();

        while (peek().type === "op" && ["+", "-"].includes(peek().value)) {
            const op = advance().value;

            left = { type: "binary", op, left, right: parseMultiplicative() };
        }

        return left;
    }

    function parseMultiplicative() {
        let left = parseUnary();

        while (peek().type === "op" && ["*", "/", "%"].includes(peek().value)) {
            const op = advance().value;

            left = { type: "binary", op, left, right: parseUnary() };
        }

        return left;
    }

    function parseUnary() {
        if (peek().type === "op" && (peek().value === "-" || peek().value === "!")) {
            const op = advance().value;

            return { type: "unary", op, operand: parseUnary() };
        }

        return parsePrimary();
    }

    function parsePrimary() {
        const t = peek();

        if (t.type === "number") {
            advance();

            return { type: "literal", value: t.value };
        }

        if (t.type === "string") {
            advance();

            return { type: "literal", value: t.value };
        }

        if (t.type === "field") {
            advance();

            return { type: "field", name: t.value };
        }

        if (t.type === "ident") {
            advance();
            expect("op", "(");
            const args = [];

            if (!(peek().type === "op" && peek().value === ")")) {
                args.push(parseExpression());
                while (peek().type === "op" && peek().value === ",") {
                    advance();
                    args.push(parseExpression());
                }
            }

            expect("op", ")");

            return { type: "call", name: t.value.toUpperCase(), args };
        }

        if (t.type === "op" && t.value === "(") {
            advance();
            const inner = parseExpression();

            expect("op", ")");

            return inner;
        }

        throw new ParseError(`Unexpected token "${t.value ?? t.type}"`);
    }

    const ast = parseExpression();

    expect("eof");

    return ast;
}

function evaluateNode(node, resolveField) {
    switch (node.type) {
        case "literal":
            return node.value;
        case "field":
            return resolveField(node.name);
        case "unary": {
            const v = evaluateNode(node.operand, resolveField);

            return node.op === "-" ? -toNum(v) : !truthy(v);
        }

        case "logical": {
            const left = evaluateNode(node.left, resolveField);

            if (node.op === "&&")
                return truthy(left) ? evaluateNode(node.right, resolveField) : left;

            return truthy(left) ? left : evaluateNode(node.right, resolveField);
        }

        case "binary": {
            const left = evaluateNode(node.left, resolveField);
            const right = evaluateNode(node.right, resolveField);

            switch (node.op) {
                case "+":
                    // String concatenation when either side is non-numeric text,
                    // arithmetic otherwise — matches spreadsheet convention.
                    if (typeof left === "string" && Number.isNaN(toNum(left))) return left + right;
                    if (typeof right === "string" && Number.isNaN(toNum(right)))
                        return left + right;

                    return toNum(left) + toNum(right);
                case "-":
                    return toNum(left) - toNum(right);
                case "*":
                    return toNum(left) * toNum(right);
                case "/":
                    return toNum(left) / toNum(right);
                case "%":
                    return toNum(left) % toNum(right);
                case "==":
                    return toNum(left) === toNum(right) || String(left) === String(right);
                case "!=":
                    return !(toNum(left) === toNum(right) || String(left) === String(right));
                case "<":
                    return toNum(left) < toNum(right);
                case "<=":
                    return toNum(left) <= toNum(right);
                case ">":
                    return toNum(left) > toNum(right);
                case ">=":
                    return toNum(left) >= toNum(right);
                default:
                    throw new ParseError(`Unknown operator "${node.op}"`);
            }
        }

        case "call": {
            const fn = BUILTIN_FUNCTIONS[node.name];

            if (!fn) throw new ParseError(`Unknown function "${node.name}"`);

            return fn(node.args.map((a) => evaluateNode(a, resolveField)));
        }

        default:
            throw new ParseError(`Unknown node type "${node.type}"`);
    }
}

// Parses and evaluates an expression in one step. resolveField(name) is
// called for each [Field Name] reference and should return that field's
// current raw value (string/number) for the row being evaluated — the same
// shape evaluateFormulaForRow's callers already have on hand.
// Returns { ok: true, value } on success, { ok: false, error } on a parse
// or evaluation error — never throws, so a bad formula can't break the UI
// it's rendered in.
export function evaluateExpression(source, resolveField) {
    try {
        const ast = parse(tokenize(source));
        const value = evaluateNode(ast, resolveField || (() => undefined));

        return { ok: true, value };
    } catch (err) {
        return { ok: false, error: err instanceof Error ? err.message : String(err) };
    }
}

// Validates an expression without needing row data — used by the formula
// editor to show a syntax error as the user types, before any field values
// exist to evaluate against.
export function validateExpression(source) {
    try {
        parse(tokenize(source));

        return { ok: true };
    } catch (err) {
        return { ok: false, error: err instanceof Error ? err.message : String(err) };
    }
}
