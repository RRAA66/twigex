// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Advanced-mode formulas, stored as {type: "expression", source}, for what the
// flat function calls in formulas.js cannot express, such as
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
import { toNumber } from "./formulas";

const DAY_MS = 86400000;

// Same names and semantics as formulas.js's functions, where a function
// makes sense without row or column context.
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
    TAX_TOTAL: (args) => {
        const [qty, price, taxRate] = args.map(toNum);

        if (![qty, price, taxRate].every(Number.isFinite)) return NaN;

        return Math.round(qty * price * (1 + taxRate / 100) * 100) / 100;
    },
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
        const js = d.getDay();

        if (type === 2 || type === 3) return js === 0 ? 7 : js;

        return js + 1;
    },
};

function toNum(v) {
    if (typeof v === "boolean") return v ? 1 : 0;

    return toNumber(v);
}

// A date field's value is text such as "2026-03-15", which would otherwise
// read as the number 2026.
function asDate(v) {
    if (v instanceof Date) return Number.isNaN(v.getTime()) ? null : v;
    if (typeof v === "string" && /^\d{4}-\d{2}-\d{2}/.test(v.trim())) return coerceDate(v);

    return null;
}

function addDays(date, days) {
    const moved = new Date(date);

    moved.setDate(moved.getDate() + days);

    return moved;
}

// Dates compare and subtract as whole days, as in a spreadsheet.
function dateArithmetic(op, left, right) {
    const l = asDate(left);
    const r = asDate(right);

    if (l && r) {
        if (op === "-") return Math.round((l - r) / DAY_MS);
        if (["<", "<=", ">", ">=", "==", "!="].includes(op)) return [l.getTime(), r.getTime()];

        return undefined;
    }

    if (l && (op === "+" || op === "-") && Number.isFinite(toNum(right))) {
        return addDays(l, op === "+" ? toNum(right) : -toNum(right));
    }

    if (r && op === "+" && Number.isFinite(toNum(left))) return addDays(r, toNum(left));

    return undefined;
}

function truthy(v) {
    if (typeof v === "string") return v !== "" && v !== "0";

    return !!v;
}

const TOKEN_PATTERN =
    /\s*(?:(\d+\.?\d*)|(\[[^\]]*\])|("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')|([A-Za-z_][A-Za-z0-9_]*)|(==|!=|<=|>=|&&|\|\||[-+*/%()<>,!]))/y;

class ParseError extends Error {
    constructor(key, params = {}) {
        super(key);
        this.key = `projects.grid_view.formula_error.${key}`;
        this.params = params;
    }
}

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

            throw new ParseError("unexpected_character", { char: source[pos], position: pos });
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

function parse(tokens) {
    let pos = 0;
    const peek = () => tokens[pos];
    const advance = () => tokens[pos++];

    function expect(type, value) {
        const t = peek();

        if (t.type !== type || (value !== undefined && t.value !== value)) {
            if (type === "eof") throw new ParseError("unexpected_token", { token: t.value });

            throw new ParseError("expected", { expected: value });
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

        throw new ParseError("unexpected_token", { token: t.value ?? "" });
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
            let left = evaluateNode(node.left, resolveField);
            let right = evaluateNode(node.right, resolveField);
            const dated = dateArithmetic(node.op, left, right);

            if (Array.isArray(dated)) [left, right] = dated;
            else if (dated !== undefined) return dated;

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
                    throw new ParseError("unexpected_token", { token: node.op });
            }
        }

        case "call": {
            const fn = BUILTIN_FUNCTIONS[node.name];

            if (!fn) throw new ParseError("unknown_function", { name: node.name });

            return fn(node.args.map((a) => evaluateNode(a, resolveField)));
        }

        default:
            throw new ParseError("unexpected_token", { token: node.type });
    }
}

function errorOf(err) {
    if (err instanceof ParseError) return { key: err.key, params: err.params };

    return { key: "projects.grid_view.formula_error.invalid", params: {} };
}

function checkNode(node, isField) {
    if (node.type === "call" && !BUILTIN_FUNCTIONS[node.name]) {
        throw new ParseError("unknown_function", { name: node.name });
    }

    if (node.type === "field" && isField && !isField(node.name)) {
        throw new ParseError("unknown_field", { name: node.name });
    }

    for (const child of [node.operand, node.left, node.right, ...(node.args || [])]) {
        if (child) checkNode(child, isField);
    }
}

// Never throws, so a bad formula cannot break the UI it renders in. An
// error is {key, params}, a translation key and its values.
export function evaluateExpression(source, resolveField) {
    try {
        const ast = parse(tokenize(source));
        const value = evaluateNode(ast, resolveField || (() => undefined));

        return { ok: true, value };
    } catch (err) {
        return { ok: false, error: errorOf(err) };
    }
}

// isField, when given, says whether a [reference] names a field.
export function validateExpression(source, isField) {
    try {
        checkNode(parse(tokenize(source)), isField);

        return { ok: true };
    } catch (err) {
        return { ok: false, error: errorOf(err) };
    }
}

// mapFieldRefs rewrites each [reference] with mapRef's answer and leaves the
// rest of the text, quoted strings included, as it was.
export function mapFieldRefs(source, mapRef) {
    let out = "";
    let pos = 0;

    while (pos < source.length) {
        const ch = source[pos];

        if (ch === '"' || ch === "'") {
            let end = pos + 1;

            while (end < source.length && source[end] !== ch) {
                end += source[end] === "\\" ? 2 : 1;
            }

            out += source.slice(pos, end + 1);
            pos = end + 1;
            continue;
        }

        const close = ch === "[" ? source.indexOf("]", pos) : -1;

        if (close === -1) {
            out += ch;
            pos++;
            continue;
        }

        out += `[${mapRef(source.slice(pos + 1, close))}]`;
        pos = close + 1;
    }

    return out;
}
