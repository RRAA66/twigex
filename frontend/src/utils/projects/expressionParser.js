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
//   equality    := comparison (("="|"=="|"<>"|"!=") comparison)*
//   comparison  := concat (("<"|"<="|">"|">=") concat)*
//   concat      := additive ("&" additive)*
//   additive    := multiplicative (("+"|"-") multiplicative)*
//   multiplicative := unary (("*"|"/"|"%") unary)*
//   unary       := ("-"|"!")? primary
//   primary     := NUMBER | STRING | TRUE | FALSE | "[" field name "]"
//                | IDENT "(" args ")" | "(" expression ")"
//
// Field references use bracket syntax — [Field Name] — since header names
// may contain spaces and punctuation that bare identifiers can't.
//
// Values follow spreadsheet rules: an empty or unanswered field is blank, a
// problem such as dividing by zero gives an error value (#DIV/0!, #VALUE!,
// #NUM!) that passes through what uses it. Field values come as text, so text
// that reads as a number counts as one.

import { coerceDate, datedif } from "./dateCoercion";

const DAY_MS = 86400000;
// Day 0 of spreadsheet day numbers.
const SERIAL_EPOCH = Date.UTC(1899, 11, 30);

class FormulaError {
    constructor(code) {
        this.code = code;
    }

    toString() {
        return this.code;
    }
}

const DIV0 = new FormulaError("#DIV/0!");
const VALUE = new FormulaError("#VALUE!");
const NUM = new FormulaError("#NUM!");

export const isFormulaError = (v) => v instanceof FormulaError;

const isBlank = (v) => v === null || v === undefined;

// D, W, M and Y stand for days, weeks, months and years.
const SHORT_UNITS = { d: "days", w: "weeks", m: "months", y: "years" };

const unitName = (unit) => {
    const name = unit.trim().toLowerCase();

    return SHORT_UNITS[name] || name;
};

// The places of the date arguments of the functions that give nothing, not
// #VALUE!, where one of those dates is blank.
const DATE_ARGS = {
    DATEADD: [0],
    WORKDAY: [0],
    NETWORKDAYS: [0, 1],
    DATEDIF: [0, 1],
    YEAR: [0],
    MONTH: [0],
    DAY: [0],
    WEEKDAY: [0],
    HOUR: [0],
    MINUTE: [0],
    SECOND: [0],
    WEEKNUM: [0],
    EOMONTH: [0],
    EDATE: [0],
    DATETIME_DIFF: [0, 1],
    DATETIME_FORMAT: [0],
    IS_BEFORE: [0, 1],
    IS_AFTER: [0, 1],
    IS_SAME: [0, 1],
};

// An error in any argument still comes through.
const hasBlankDate = (name, args) =>
    !args.some(isFormulaError) && (DATE_ARGS[name] || []).some((place) => isBlank(args[place]));

const firstError = (values) => values.find(isFormulaError);

// A number result; -0 is 0, and what is not finite is #NUM!.
const finite = (n) => (Number.isFinite(n) ? n || 0 : NUM);

const CURRENCIES = ["€", "$", "£"];

const allDigits = (s) => /^\d*$/.test(s);

// The whole part with its thousands separators taken out, or null where the
// groups are not of three digits.
function ungroup(whole, sep) {
    const groups = whole.split(sep);

    if (!/^\d{1,3}$/.test(groups[0]) || groups.slice(1).some((g) => !/^\d{3}$/.test(g))) {
        return null;
    }

    return groups.join("");
}

// readNumber reads text as a number the way a spreadsheet reads a typed
// value: spaces, a currency sign and a trailing % are allowed; with both a
// comma and a point the last is the decimal one, a single comma or point is
// decimal, and one repeated separates thousands. NaN where it is not a number.
export function readNumber(text) {
    let s = String(text).replace(/\s/g, "");
    let scale = 1;

    if (s.endsWith("%")) {
        scale = 100;
        s = s.slice(0, -1);
    }

    let currency = CURRENCIES.find((c) => s.startsWith(c) || s.endsWith(c));

    if (currency) s = s.startsWith(currency) ? s.slice(1) : s.slice(0, -1);
    let sign = 1;

    if (s.startsWith("-") || s.startsWith("+")) {
        sign = s[0] === "-" ? -1 : 1;
        s = s.slice(1);
    }

    if (!currency) {
        currency = CURRENCIES.find((c) => s.startsWith(c));
        if (currency) s = s.slice(1);
    }

    let exponent = "0";
    const e = s.search(/[eE]/);

    if (e >= 0) {
        exponent = s.slice(e + 1);
        s = s.slice(0, e);
        if (!/^[+-]?\d+$/.test(exponent)) return NaN;
    }

    if (!/^[\d.,]*$/.test(s) || !/\d/.test(s)) return NaN;
    const dots = s.split(".").length - 1;
    const commas = s.split(",").length - 1;
    let whole = s;
    let fraction = "";

    if (dots && commas) {
        const decimal = s.lastIndexOf(".") > s.lastIndexOf(",") ? "." : ",";

        if ((decimal === "." ? dots : commas) !== 1) return NaN;
        [whole, fraction] = s.split(decimal);
        whole = ungroup(whole, decimal === "." ? "," : ".");
    } else if (dots + commas > 1) {
        whole = ungroup(s, dots ? "." : ",");
    } else if (dots + commas === 1) {
        [whole, fraction] = s.split(dots ? "." : ",");
    }

    if (whole === null || !allDigits(whole) || !allDigits(fraction)) return NaN;
    const n = Number(`${whole || "0"}.${fraction || "0"}e${exponent}`);

    return Number.isFinite(n) ? (sign * n) / scale || 0 : NaN;
}

// A date field's value is text such as "2026-03-15", which would otherwise
// not read as a number.
function asDate(v) {
    if (v instanceof Date) return Number.isNaN(v.getTime()) ? null : v;
    if (typeof v === "string" && /^\d{4}-\d{2}-\d{2}/.test(v.trim())) return coerceDate(v);

    return null;
}

// A date's spreadsheet day number: days since 1899-12-30 on the wall clock,
// with the time of day as a fraction.
function serial(d) {
    const wall = Date.UTC(
        d.getFullYear(),
        d.getMonth(),
        d.getDate(),
        d.getHours(),
        d.getMinutes(),
        d.getSeconds(),
        d.getMilliseconds(),
    );

    return (wall - SERIAL_EPOCH) / DAY_MS;
}

const pad = (n) => String(n).padStart(2, "0");

export function dateText(d) {
    const day = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

    if (!d.getHours() && !d.getMinutes() && !d.getSeconds() && !d.getMilliseconds()) return day;

    return `${day} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// A number as text keeps 15 significant digits, so 0.1 + 0.2 is "0.3".
const numberText = (n) => String(Number(n.toPrecision(15)));

function toNum(v) {
    if (isFormulaError(v)) return v;
    if (isBlank(v)) return 0;
    if (typeof v === "number") return v;
    if (typeof v === "boolean") return v ? 1 : 0;
    if (v instanceof Date) return serial(v);

    const n = readNumber(v);

    if (!Number.isNaN(n)) return n;
    const d = asDate(v);

    return d ? serial(d) : VALUE;
}

function toText(v) {
    if (isFormulaError(v)) return v;
    if (isBlank(v)) return "";
    if (typeof v === "boolean") return v ? "TRUE" : "FALSE";
    if (typeof v === "number") return numberText(v);
    if (v instanceof Date) return dateText(v);

    return String(v);
}

function toBool(v) {
    if (isFormulaError(v)) return v;
    if (isBlank(v)) return false;
    if (typeof v === "boolean") return v;
    if (typeof v === "number") return v !== 0;
    if (v instanceof Date) return true;

    const word = String(v).trim().toUpperCase();

    if (word === "TRUE" || word === "FALSE") return word === "TRUE";
    const n = readNumber(v);

    return Number.isNaN(n) ? VALUE : n !== 0;
}

// A date argument: a blank or a yes/no is not one, nor text other than a
// day count or one starting as a date field's value does, which the
// browser's own date reading would otherwise guess at.
function toDate(v) {
    if (isFormulaError(v)) return v;
    if (isBlank(v) || typeof v === "boolean") return VALUE;
    if (typeof v === "string" && !/^\s*["']?(-?\d+(\.\d+)?\s*["']?\s*$|\d{4}-\d{2})/.test(v)) {
        return VALUE;
    }

    if (isSmallNumber(v)) return VALUE;

    return coerceDate(v) || VALUE;
}

// Below this a number is a count, not a moment, and would read as the first
// days of 1970.
const MIN_EPOCH_SECONDS = 1e8;

function isSmallNumber(v) {
    if (typeof v === "number") return Math.abs(v) < MIN_EPOCH_SECONDS;
    if (typeof v !== "string") return false;
    const s = v
        .trim()
        .replace(/^["']|["']$/g, "")
        .trim();

    return /^-?\d+(\.\d+)?$/.test(s) && Math.abs(Number(s)) < MIN_EPOCH_SECONDS;
}

// An argument's whole number, or its fallback when it is left out.
function wholeArg(args, i, fallback) {
    if (i >= args.length) return fallback;
    const n = toNum(args[i]);

    return isFormulaError(n) ? n : Math.trunc(n);
}

const pow10 = (k) => Number(`1e${k}`);

// Rounds to digits places as a spreadsheet does: half away from zero, on the
// number cut to 15 significant digits, so 2.345 is 2.35.
function roundTo(n, digits, mode) {
    const p = pow10(Math.abs(digits));
    const scaled = digits >= 0 ? Math.abs(n) * p : Math.abs(n) / p;

    if (!Number.isFinite(scaled) || scaled === 0) return finite(n);
    const x = Number(scaled.toPrecision(15));
    let r = Math.floor(x + 0.5);

    if (mode === "up") r = Math.ceil(x);
    if (mode === "down") r = Math.floor(x);

    return finite(Math.sign(n) * (digits >= 0 ? r / p : r * p));
}

function roundFn(mode) {
    return (args) => {
        const n = toNum(args[0]);
        const digits = wholeArg(args, 1, 0);
        const err = firstError([n, digits]);

        return err || roundTo(n, digits, mode);
    };
}

// The numbers a SUM-like function works on. A field's blank or text is
// skipped, as a spreadsheet skips them in a cell range; a value written in
// the formula must be a number.
function numbersOf(args, nodes) {
    const nums = [];

    for (const [i, v] of args.entries()) {
        if (isFormulaError(v)) return v;
        if (nodes[i]?.type === "field") {
            const n = typeof v === "string" ? readNumber(v) : v;

            if (typeof n === "number" && !Number.isNaN(n)) nums.push(n);
            continue;
        }

        const n = toNum(v);

        if (isFormulaError(n)) return n;
        nums.push(n);
    }

    return nums;
}

// The yes/no values AND and OR work on, skipping a field's blank or text as
// numbersOf does. #VALUE! when there are none.
function logicalsOf(args, nodes) {
    const values = [];

    for (const [i, v] of args.entries()) {
        const b = toBool(v);

        if (nodes[i]?.type === "field" && !isFormulaError(v)) {
            if (!isBlank(v) && !isFormulaError(b)) values.push(b);
            continue;
        }

        if (isFormulaError(b)) return b;
        values.push(b);
    }

    return values.length ? values : VALUE;
}

function aggregate(reduce) {
    return (args, nodes) => {
        const nums = numbersOf(args, nodes);

        return isFormulaError(nums) ? nums : finite(reduce(nums));
    };
}

function textFn(fn) {
    return (args) => {
        const s = toText(args[0]);

        return isFormulaError(s) ? s : fn(s);
    };
}

function joinTexts(args) {
    const texts = args.map(toText);

    return firstError(texts) || texts.join("");
}

function taxFn(factor) {
    return (args) => {
        const nums = [0, 1, 2].map((i) => toNum(args[i]));
        const err = firstError(nums);

        if (err) return err;
        const [qty, price, rate] = nums;

        return roundTo(qty * price * factor(rate), 2);
    };
}

function datePart(part) {
    return (args) => {
        const d = toDate(args[0]);

        return isFormulaError(d) ? d : part(d);
    };
}

// EDATE: the day is kept, or the last day of the month where it has fewer.
function addMonths(date, months) {
    if (Math.abs(months) > 120000) return NUM;
    const total = date.getFullYear() * 12 + date.getMonth() + months;
    const year = Math.floor(total / 12);
    const month = total - year * 12;

    if (year < 1900 || year > 9999) return NUM;
    const last = new Date(year, month + 1, 0).getDate();

    return new Date(
        year,
        month,
        Math.min(date.getDate(), last),
        date.getHours(),
        date.getMinutes(),
        date.getSeconds(),
        date.getMilliseconds(),
    );
}

// A date's day on the wall clock, counted from 1970-01-01.
const dayNumber = (d) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / DAY_MS;

// 1970-01-01 was a Thursday.
const isWorkday = (day) => {
    const weekday = ((day % 7) + 7 + 4) % 7;

    return weekday !== 0 && weekday !== 6;
};

// FLOOR or CEILING to a multiple of the significance, 1 when left out. A
// positive number with a negative significance is #NUM!; a zero significance
// gives 0 for CEILING and #DIV/0! for FLOOR.
function multipleFn(ceiling) {
    return (args) => {
        const n = toNum(args[0]);
        const sig = args.length > 1 ? toNum(args[1]) : 1;
        const err = firstError([n, sig]);

        if (err) return err;
        if (sig === 0) return ceiling ? 0 : DIV0;
        if (n > 0 && sig < 0) return NUM;
        const steps = Number((n / sig).toPrecision(15));

        return Number(((ceiling ? Math.ceil(steps) : Math.floor(steps)) * sig).toPrecision(15));
    };
}

// WEEKDAY's types: the day of the week, Sunday being 0, that counts as 1.
const WEEK_STARTS = { 1: 0, 2: 1, 11: 1, 12: 2, 13: 3, 14: 4, 15: 5, 16: 6, 17: 0 };

const BUILTIN_FUNCTIONS = {
    ROUND: roundFn(),
    ROUNDUP: roundFn("up"),
    ROUNDDOWN: roundFn("down"),
    ABS: (args) => {
        const n = toNum(args[0]);

        return isFormulaError(n) ? n : Math.abs(n);
    },
    MIN: aggregate((nums) => (nums.length ? Math.min(...nums) : 0)),
    MAX: aggregate((nums) => (nums.length ? Math.max(...nums) : 0)),
    SUM: aggregate((nums) => nums.reduce((a, b) => a + b, 0)),
    AVERAGE: (args, nodes) => {
        const nums = numbersOf(args, nodes);

        if (isFormulaError(nums)) return nums;

        return nums.length ? finite(nums.reduce((a, b) => a + b, 0) / nums.length) : DIV0;
    },
    PRODUCT: aggregate((nums) => (nums.length ? nums.reduce((a, b) => a * b, 1) : 0)),
    POWER: (args) => {
        const [base, exp] = [toNum(args[0]), toNum(args[1])];
        const err = firstError([base, exp]);

        if (err) return err;
        if (base === 0 && exp < 0) return DIV0;

        // Cut to 15 digits, where the browser's and the server's powers can
        // differ in the last.
        return finite(Number((base ** exp).toPrecision(15)));
    },
    SQRT: (args) => {
        const n = toNum(args[0]);

        if (isFormulaError(n)) return n;

        return n < 0 ? NUM : Math.sqrt(n);
    },
    IF: (args) => {
        const test = toBool(args[0]);

        if (isFormulaError(test)) return test;
        const i = test ? 1 : 2;

        return i < args.length ? args[i] : false;
    },
    AND: (args, nodes) => {
        const values = logicalsOf(args, nodes);

        return isFormulaError(values) ? values : values.every(Boolean);
    },
    OR: (args, nodes) => {
        const values = logicalsOf(args, nodes);

        return isFormulaError(values) ? values : values.some(Boolean);
    },
    NOT: (args) => {
        const b = toBool(args[0]);

        return isFormulaError(b) ? b : !b;
    },
    TRUE: () => true,
    FALSE: () => false,
    CONCAT: joinTexts,
    CONCATENATE: joinTexts,
    LEN: textFn((s) => s.length),
    TRIM: textFn((s) => s.trim().replace(/\s+/g, " ")),
    UPPER: textFn((s) => s.toUpperCase()),
    LOWER: textFn((s) => s.toLowerCase()),
    LEFT: (args) => {
        const s = toText(args[0]);
        const n = wholeArg(args, 1, 1);
        const err = firstError([s, n]);

        if (err) return err;

        return n < 0 ? VALUE : s.slice(0, n);
    },
    RIGHT: (args) => {
        const s = toText(args[0]);
        const n = wholeArg(args, 1, 1);
        const err = firstError([s, n]);

        if (err) return err;
        if (n < 0) return VALUE;

        return n === 0 ? "" : s.slice(-n);
    },
    MID: (args) => {
        const s = toText(args[0]);
        const start = wholeArg(args, 1, 1);
        const len = wholeArg(args, 2, 1);
        const err = firstError([s, start, len]);

        if (err) return err;
        if (start < 1 || len < 0) return VALUE;

        return s.substring(start - 1, start - 1 + len);
    },
    TAX_TOTAL: taxFn((rate) => 1 + rate / 100),
    TAX_AMOUNT: taxFn((rate) => rate / 100),
    TODAY: () => {
        const d = new Date();

        d.setHours(0, 0, 0, 0);

        return d;
    },
    NOW: () => new Date(),
    DATE: (args) => {
        const parts = [0, 1, 2].map((i) => wholeArg(args, i, 0));
        const err = firstError(parts);

        if (err) return err;
        let [y, m, d] = parts;

        if (y < 0 || y >= 10000 || Math.abs(m) > 120000 || Math.abs(d) > 3700000) return NUM;
        if (y < 1900) y += 1900;
        const dt = new Date(y, m - 1, d);
        const year = dt.getFullYear();

        return year >= 1900 && year <= 9999 ? dt : NUM;
    },
    YEAR: datePart((d) => d.getFullYear()),
    MONTH: datePart((d) => d.getMonth() + 1),
    DAY: datePart((d) => d.getDate()),
    DATEDIF: (args) => {
        const start = toDate(args[0]);
        const end = toDate(args[1]);
        const unit = isBlank(args[2]) ? "D" : toText(args[2]);
        const err = firstError([start, end, unit]);

        if (err) return err;
        if (serial(start) > serial(end)) return NUM;
        const out = datedif(start, end, unit || "D");

        return out == null ? NUM : out;
    },
    WEEKDAY: (args) => {
        const d = toDate(args[0]);
        const type = isBlank(args[1]) ? 1 : wholeArg(args, 1, 1);
        const err = firstError([d, type]);

        if (err) return err;
        if (type === 3) return (d.getDay() + 6) % 7;
        const start = WEEK_STARTS[type];

        return start === undefined ? NUM : ((d.getDay() - start + 7) % 7) + 1;
    },
    IFERROR: (args) => (isFormulaError(args[0]) ? (args[1] ?? null) : args[0]),
    ISBLANK: (args) => isBlank(args[0]),
    SWITCH: (args) => {
        if (args.length < 3) return VALUE;
        if (isFormulaError(args[0])) return args[0];
        let rest = args.slice(1);

        while (rest.length >= 2) {
            if (!isFormulaError(rest[0]) && compare(args[0], rest[0]) === 0) return rest[1];
            rest = rest.slice(2);
        }

        return rest.length === 1 ? rest[0] : VALUE;
    },
    MOD: (args) => binary("%", args[0] ?? null, args[1] ?? null),
    INT: (args) => {
        const n = toNum(args[0]);

        return isFormulaError(n) ? n : Math.floor(Number(n.toPrecision(15)));
    },
    FLOOR: multipleFn(false),
    CEILING: multipleFn(true),
    VALUE: (args) => (typeof args[0] === "boolean" ? VALUE : toNum(args[0])),
    DATEADD: (args) => {
        const d = toDate(args[0]);
        const n = toNum(args[1]);
        const unit = isBlank(args[2]) ? "days" : toText(args[2]);
        const err = firstError([d, n, unit]);

        if (err) return err;

        switch (unitName(unit)) {
            case "days":
            case "day":
                return addDays(d, n);
            case "months":
            case "month":
                return addMonths(d, Math.trunc(n));
            case "years":
            case "year":
                return addMonths(d, Math.trunc(n) * 12);
            default:
                return NUM;
        }
    },
    // From a weekend day the move starts from the working day it leads away
    // from, so Saturday plus one is Monday and Saturday minus one is Friday.
    WORKDAY: (args) => {
        const d = toDate(args[0]);
        const days = wholeArg(args, 1, 0);
        const err = firstError([d, days]);

        if (err) return err;
        if (days === 0) return d;
        if (Math.abs(days) > 3700000) return NUM;
        const step = days < 0 ? -1 : 1;
        const origin = dayNumber(d);
        let day = origin;

        while (!isWorkday(day)) day -= step;
        const remaining = Math.abs(days);

        day += Math.floor(remaining / 5) * 7 * step;
        for (let i = 0; i < remaining % 5; i++) {
            day += step;
            while (!isWorkday(day)) day += step;
        }

        return addDays(d, day - origin);
    },
    NETWORKDAYS: (args) => {
        const start = toDate(args[0]);
        const end = toDate(args[1]);
        const err = firstError([start, end]);

        if (err) return err;
        let from = dayNumber(start);
        let to = dayNumber(end);
        const sign = to < from ? -1 : 1;

        if (to < from) [from, to] = [to, from];
        const size = to - from + 1;
        const weeks = Math.floor(size / 7);
        let count = weeks * 5;

        for (let i = 0; i < size % 7; i++) {
            if (isWorkday(from + weeks * 7 + i)) count++;
        }

        return sign * count;
    },
    // A case-sensitive search. Not found, and a start past the end, are
    // #VALUE!.
    FIND: (args) => {
        const needle = toText(args[0]);
        const text = toText(args[1]);
        const start = wholeArg(args, 2, 1);
        const err = firstError([needle, text, start]);

        if (err) return err;
        if (start < 1 || start > text.length) return VALUE;
        const at = text.indexOf(needle, start - 1);

        return at < 0 ? VALUE : at + 1;
    },
    // Replaces every match of old, or only the nth when it is given. An empty
    // old leaves the text as it is.
    SUBSTITUTE: (args) => {
        const text = toText(args[0]);
        const old = toText(args[1]);
        const repl = toText(args[2]);
        const nth = wholeArg(args, 3, 0);
        const err = firstError([text, old, repl, nth]);

        if (err) return err;
        if (args.length > 3 && nth < 1) return VALUE;
        if (old === "") return text;

        if (args.length <= 3) {
            const parts = text.split(old);
            const grown = (parts.length - 1) * (repl.length - old.length);

            return text.length + grown > MAX_RESULT_UNITS ? VALUE : parts.join(repl);
        }

        let from = 0;

        for (let i = 1; i <= nth; i++) {
            const at = text.indexOf(old, from);

            if (at < 0) return text;
            if (i === nth) return text.slice(0, at) + repl + text.slice(at + old.length);
            from = at + old.length;
        }

        return text;
    },
};

// Changes the case of the letters of Latin, Greek and Cyrillic one code point
// to one, as the server does; one to many ones (ß to SS) stay as they are.
function mapCase(s, upper) {
    let out = "";

    for (const ch of s) {
        const c = ch.codePointAt(0);
        const inRange = c < 0x250 || (c >= 0x370 && c <= 0x4ff) || (c >= 0x1e00 && c <= 0x1eff);
        const skip = upper
            ? c === 0xdf ||
              c === 0x19b ||
              c === 0x149 ||
              c === 0x1f0 ||
              c === 0x390 ||
              c === 0x3b0 ||
              (c >= 0x1e96 && c <= 0x1e9a)
            : c === 0x130;

        if (!inRange || skip) {
            out += ch;
            continue;
        }

        out += upper ? ch.toUpperCase() : ch.toLowerCase();
    }

    return out;
}

const MAX_TEXT_UNITS = 32767;
const MAX_REGEX_TEXT = 5000;
const MAX_REGEX_UNITS = 200;
const MAX_RESULT_UNITS = 100000;
const RX_META = "^$.*+?()[]{}|\\/";

// The regular expressions are a subset that this engine and Go's read the
// same (see exprRegexpOf in workspace_apps_expression_text.go), so a pattern
// is checked and written out again for each. null where it is not one.
function regexpOf(pattern) {
    if (pattern === "" || pattern.length > MAX_REGEX_UNITS) return null;
    const p = Array.from(pattern);
    let i = 0;
    let groups = 0;
    let quants = 0;
    const at = (k = 0) => (i + k < p.length ? p[i + k] : "");

    function number() {
        let n = 0;
        let digits = 0;

        while (/^[0-9]$/.test(at())) {
            n = n * 10 + Number(at());
            digits++;
            i++;
            if (digits > 3) return -1;
        }

        return digits > 0 && n <= 100 ? n : -1;
    }

    // *, +, ?, {n}, {n,} or {n,m}, with a ? after for the fewest.
    function quantifier() {
        let text;
        let least;
        let most;

        switch (at()) {
            case "*":
                [least, most, text] = [0, 1000, "*"];
                i++;
                break;
            case "+":
                [least, most, text] = [1, 1000, "+"];
                i++;
                break;
            case "?":
                [least, most, text] = [0, 1, "?"];
                i++;
                break;
            case "{": {
                const start = i;

                i++;
                least = number();
                if (least < 0) return false;
                most = least;
                if (at() === ",") {
                    i++;
                    most = 1000;
                    if (at() !== "}") {
                        most = number();
                        if (most < least) return false;
                    }
                }

                if (at() !== "}") return false;
                i++;
                text = p.slice(start, i).join("");
                break;
            }

            default:
                return null;
        }

        if (at() === "?") {
            i++;
            text += "?";
        }

        if ("*+?{".includes(at() || " ")) return false;

        return { text, least, most };
    }

    function unit(first) {
        const c = at();

        i++;
        if (c === "" || c === "[" || c === "]") return null;
        if (c === "-") {
            if (!first && at() !== "]") return null;

            return { text: "\\-", r: c, single: true };
        }

        if (c === "\\") {
            const e = at();

            i++;
            if (e === "d" || e === "w" || e === "s") return { text: `\\${e}` };
            if (e === "n") return { text: "\\n", r: "\n", single: true };
            if (e === "r") return { text: "\\r", r: "\r", single: true };
            if (e === "t") return { text: "\\t", r: "\t", single: true };
            if (e !== "" && (RX_META + "-").includes(e)) {
                return { text: `\\${e}`, r: e, single: true };
            }

            return null;
        }

        if (c === "^") return { text: "\\^", r: c, single: true };

        return { text: c, r: c, single: true };
    }

    function charClass() {
        let out = "[";

        if (at() === "^") {
            out += "^";
            i++;
        }

        const head = out.length;
        let first = true;

        while (i < p.length && at() !== "]") {
            const u = unit(first);

            if (!u) return null;
            first = false;
            if (u.single && at() === "-" && at(1) !== "]" && at(1) !== "") {
                i++;
                const v = unit(false);

                if (!v || !v.single || v.r.codePointAt(0) < u.r.codePointAt(0)) return null;
                out += `${u.text}-${v.text}`;
                continue;
            }

            out += u.text;
        }

        if (i >= p.length || out.length === head) return null;
        i++;

        return `${out}]`;
    }

    // One thing a quantifier may follow, and what it was: "c" a capture group,
    // "a" a zero width one such as ^, "o" any other.
    function atom(depth) {
        const c = at();

        i++;
        switch (c) {
            case "(": {
                let kind = "c";
                let head = "(";

                if (at() === "?") {
                    if (at(1) !== ":") return null;
                    i += 2;
                    kind = "o";
                    head = "(?:";
                } else if (++groups > 9) {
                    return null;
                }

                const inner = alt(depth + 1);

                if (!inner || at() !== ")") return null;
                i++;
                if (kind === "c") inner.caps++;

                return { text: `${head}${inner.text})`, info: inner, kind };
            }

            case "[": {
                const text = charClass();

                return text && { text, info: {}, kind: "o" };
            }

            case ".":
                return { text: "[^\\n\\r\\u2028\\u2029]", info: {}, kind: "o" };
            case "^":
            case "$":
                return { text: c, info: { nullable: true }, kind: "a" };
            case "\\": {
                const e = at();

                i++;
                if ("dDwWsS".includes(e || " ")) return { text: `\\${e}`, info: {}, kind: "o" };
                if (e === "b" || e === "B") {
                    return { text: `\\${e}`, info: { nullable: true }, kind: "a" };
                }

                if ("nrt".includes(e || " ")) return { text: `\\${e}`, info: {}, kind: "o" };
                if (e !== "" && RX_META.includes(e)) return { text: `\\${e}`, info: {}, kind: "o" };

                return null;
            }

            case "":
            case "*":
            case "+":
            case "?":
            case "{":
            case "}":
            case "]":
            case "|":
            case ")":
                return null;
            default:
                return { text: c, info: {}, kind: "o" };
        }
    }

    function quantified(depth) {
        const a = atom(depth);

        if (!a) return null;
        const q = quantifier();

        if (q === false) return null;
        if (q === null) return a;
        const inner = (a.info.caps || 0) - (a.kind === "c" ? 1 : 0);

        if (
            a.kind === "a" ||
            a.info.nullable ||
            (q.most > 1 && (a.info.quant || a.info.alt || inner > 0))
        ) {
            return null;
        }

        if (++quants > 6) return null;

        return {
            text: a.text + q.text,
            info: { ...a.info, quant: true, nullable: q.least === 0 },
        };
    }

    function seq(depth) {
        let text = "";
        const info = { nullable: true, caps: 0, quant: false, alt: false };

        while (i < p.length && at() !== "|" && !(at() === ")" && depth > 0)) {
            const a = quantified(depth);

            if (!a) return null;
            text += a.text;
            info.nullable = info.nullable && !!a.info.nullable;
            info.caps += a.info.caps || 0;
            info.quant = info.quant || !!a.info.quant;
            info.alt = info.alt || !!a.info.alt;
        }

        return { text, ...info };
    }

    function alt(depth) {
        if (depth > 5) return null;
        let text = "";
        const info = { nullable: false, caps: 0, quant: false, alt: false };

        for (;;) {
            const s = seq(depth);

            if (!s) return null;
            text += s.text;
            info.nullable = info.nullable || s.nullable;
            info.caps += s.caps;
            info.quant = info.quant || s.quant;
            info.alt = info.alt || s.alt;
            if (at() !== "|") return { text, ...info };
            i++;
            text += "|";
            info.alt = true;
        }
    }

    const out = alt(0);

    if (!out || i !== p.length) return null;

    try {
        return new RegExp(out.text, "gu");
    } catch {
        return null;
    }
}

// The text and the compiled pattern, or the error to give.
function regexArgs(args) {
    const text = toText(args[0]);
    const pattern = toText(args[1]);
    const err = firstError([text, pattern]);

    if (err) return { fail: err };
    if (text.length > MAX_REGEX_TEXT) return { fail: VALUE };
    const re = regexpOf(pattern);

    return re ? { text, re } : { fail: VALUE };
}

Object.assign(BUILTIN_FUNCTIONS, {
    REPLACE: (args) => {
        const text = toText(args[0]);
        const start = wholeArg(args, 1, 1);
        const count = wholeArg(args, 2, 0);
        const repl = toText(args[3]);
        const err = firstError([text, start, count, repl]);

        if (err) return err;
        if (start < 1 || count < 0) return VALUE;

        return text.slice(0, start - 1) + repl + text.slice(start - 1 + count);
    },
    // At most 32767 UTF-16 units, as in a spreadsheet.
    REPT: (args) => {
        const text = toText(args[0]);
        const n = wholeArg(args, 1, 0);
        const err = firstError([text, n]);

        if (err) return err;
        if (n < 0) return VALUE;
        if (text.length === 0 || n === 0) return "";

        return n * text.length > MAX_TEXT_UNITS ? VALUE : text.repeat(n);
    },
    // FIND without case, and without wildcards.
    SEARCH: (args) => {
        const needle = toText(args[0]);
        const text = toText(args[1]);
        const start = wholeArg(args, 2, 1);
        const err = firstError([needle, text, start]);

        if (err) return err;
        const folded = mapCase(text, false);

        if (start < 1 || start > folded.length) return VALUE;
        const at = folded.indexOf(mapCase(needle, false), start - 1);

        return at < 0 ? VALUE : at + 1;
    },
    EXACT: (args) => {
        const a = toText(args[0]);
        const b = toText(args[1]);

        return firstError([a, b]) || a === b;
    },
    // The first letter of each run of letters a capital, the others small.
    PROPER: textFn((s) => {
        let inWord = false;
        let out = "";

        for (const ch of s) {
            const isLetter = /^\p{L}$/u.test(ch);

            out += isLetter ? mapCase(ch, !inWord) : ch;
            inWord = isLetter;
        }

        return out;
    }),
    ENCODE_URL_COMPONENT: (args) => {
        const s = toText(args[0]);

        if (isFormulaError(s)) return s;

        try {
            return encodeURIComponent(s);
        } catch {
            return VALUE;
        }
    },
    // TEXTJOIN(delimiter, ignore_empty, text, ...).
    TEXTJOIN: (args) => {
        if (args.length < 3) return VALUE;
        const delimiter = toText(args[0]);
        const ignoreEmpty = toBool(args[1]);
        const texts = args.slice(2).map(toText);
        const err = firstError([delimiter, ignoreEmpty, ...texts]);

        if (err) return err;

        return texts.filter((s) => s !== "" || !ignoreEmpty).join(delimiter);
    },
    // The text itself, and nothing for what is not text.
    T: (args) => (isFormulaError(args[0]) || typeof args[0] === "string" ? args[0] : ""),
    REGEX_MATCH: (args) => {
        const { text, re, fail } = regexArgs(args);

        if (fail) return fail;
        re.lastIndex = 0;

        return re.test(text);
    },
    // The first match, or its first group where the pattern has one; nothing
    // where it does not match.
    REGEX_EXTRACT: (args) => {
        const { text, re, fail } = regexArgs(args);

        if (fail) return fail;
        re.lastIndex = 0;
        const m = re.exec(text);

        if (!m) return "";

        return (m.length > 1 ? m[1] : m[0]) ?? "";
    },
    // Replaces every match; $0 to $9 in the replacement are the match and its
    // groups, $$ is a $. A match with nothing in it right after the one before
    // is skipped, as the server's side does.
    REGEX_REPLACE: (args) => {
        const { text, re, fail } = regexArgs(args);
        const repl = toText(args[2]);

        if (fail) return fail;
        if (isFormulaError(repl)) return repl;
        let out = "";
        let last = 0;

        for (const m of text.matchAll(re)) {
            const end = m.index + m[0].length;

            if (m[0] === "" && m.index === last && last > 0) continue;
            out += text.slice(last, m.index);
            for (let i = 0; i < repl.length; i++) {
                const next = repl[i + 1];

                if (repl[i] !== "$" || next === undefined) {
                    out += repl[i];
                } else if (next === "$") {
                    out += "$";
                    i++;
                } else if (next >= "0" && next <= "9") {
                    out += m[Number(next)] ?? "";
                    i++;
                } else {
                    out += "$";
                }
            }

            last = end;
            if (out.length > MAX_RESULT_UNITS) return VALUE;
        }

        out += text.slice(last);

        return out.length > MAX_RESULT_UNITS ? VALUE : out;
    },
});

// Powers and logarithms are cut to 15 digits, where this engine's and Go's can
// differ in the last.
const cut15 = (n) => Number(n.toPrecision(15));

// EVEN and ODD round away from zero to the next even or odd whole number.
function evenOdd(odd) {
    return (args) => {
        const n = toNum(args[0]);

        if (isFormulaError(n)) return n;
        const abs = Math.abs(cut15(n));
        let r = Math.ceil(abs / 2) * 2;

        if (odd) {
            r = Math.ceil(abs);
            if (r % 2 === 0) r++;
        }

        return n < 0 ? -r : r;
    };
}

Object.assign(BUILTIN_FUNCTIONS, {
    EXP: (args) => {
        const n = toNum(args[0]);

        return isFormulaError(n) ? n : cut15(Math.exp(n));
    },
    LN: (args) => {
        const n = toNum(args[0]);

        if (isFormulaError(n)) return n;

        return n <= 0 ? NUM : cut15(Math.log(n));
    },
    // The base is 10 when left out. A base of 1 is #DIV/0!.
    LOG: (args) => {
        const n = toNum(args[0]);
        const base = isBlank(args[1]) ? 10 : toNum(args[1]);
        const err = firstError([n, base]);

        if (err) return err;
        if (n <= 0 || base <= 0) return NUM;
        if (base === 1) return DIV0;

        return cut15(Math.log(n) / Math.log(base));
    },
    LOG10: (args) => {
        const n = toNum(args[0]);

        if (isFormulaError(n)) return n;

        return n <= 0 ? NUM : cut15(Math.log(n) / Math.LN10);
    },
    SIGN: (args) => {
        const n = toNum(args[0]);

        return isFormulaError(n) ? n : Math.sign(n);
    },
    TRUNC: roundFn("down"),
    EVEN: evenOdd(false),
    ODD: evenOdd(true),
    PI: () => Math.PI,
    // The middle of the numbers, or the mean of the two middle ones; #NUM!
    // where there are none.
    MEDIAN: (args, nodes) => {
        const nums = numbersOf(args, nodes);

        if (isFormulaError(nums)) return nums;
        if (!nums.length) return NUM;
        nums.sort((a, b) => a - b);
        const mid = Math.floor(nums.length / 2);

        return nums.length % 2 ? nums[mid] : (nums[mid - 1] + nums[mid]) / 2;
    },
    // The arguments that are numbers or dates, a number as text being one; a
    // yes/no, an error and a blank are not.
    COUNT: (args) =>
        args.filter(
            (v) =>
                (typeof v === "number" && !Number.isNaN(v)) ||
                v instanceof Date ||
                (typeof v === "string" && (!Number.isNaN(readNumber(v)) || !!asDate(v))),
        ).length,
    // The arguments that are not blank, an error and an empty text written in
    // the formula included.
    COUNTA: (args) => args.filter((v) => !isBlank(v)).length,
});

// A date's wall clock as milliseconds, as if it were UTC.
const wallMillis = (d) =>
    Date.UTC(
        d.getFullYear(),
        d.getMonth(),
        d.getDate(),
        d.getHours(),
        d.getMinutes(),
        d.getSeconds(),
        d.getMilliseconds(),
    );

// The whole months from the earlier to the later of two dates, the later
// one's day and time having to be reached.
function monthsBetween(a, b) {
    if (wallMillis(a) > wallMillis(b)) [a, b] = [b, a];
    const timeOf = (d) =>
        ((d.getHours() * 60 + d.getMinutes()) * 60 + d.getSeconds()) * 1000 + d.getMilliseconds();
    const months = (b.getFullYear() - a.getFullYear()) * 12 + b.getMonth() - a.getMonth();

    return b.getDate() < a.getDate() || (b.getDate() === a.getDate() && timeOf(b) < timeOf(a))
        ? months - 1
        : months;
}

// A date argument and a whole number of months.
function monthsArgs(args) {
    const d = toDate(args[0]);
    const months = wholeArg(args, 1, 0);

    return { d, months, err: firstError([d, months]) };
}

function compareDates(test) {
    return (args) => {
        const a = toDate(args[0]);
        const b = toDate(args[1]);

        return firstError([a, b]) || test(wallMillis(a), wallMillis(b));
    };
}

const MONTH_NAMES = [
    "January",
    "February",
    "March",
    "April",
    "May",
    "June",
    "July",
    "August",
    "September",
    "October",
    "November",
    "December",
];
const WEEKDAY_NAMES = [
    "Sunday",
    "Monday",
    "Tuesday",
    "Wednesday",
    "Thursday",
    "Friday",
    "Saturday",
];
// Longest first, so YYYY is not YY twice.
const FORMAT_TOKENS = [
    "YYYY",
    "YY",
    "MMMM",
    "MMM",
    "MM",
    "M",
    "DD",
    "D",
    "dddd",
    "ddd",
    "HH",
    "H",
    "hh",
    "h",
    "mm",
    "ss",
    "A",
];

function formatToken(token, d) {
    const pad2 = (n) => String(n).padStart(2, "0");
    const hour12 = d.getHours() % 12 || 12;

    switch (token) {
        case "YYYY":
            return String(d.getFullYear());
        case "YY":
            return pad2(d.getFullYear() % 100);
        case "MMMM":
            return MONTH_NAMES[d.getMonth()];
        case "MMM":
            return MONTH_NAMES[d.getMonth()].slice(0, 3);
        case "MM":
            return pad2(d.getMonth() + 1);
        case "M":
            return String(d.getMonth() + 1);
        case "DD":
            return pad2(d.getDate());
        case "D":
            return String(d.getDate());
        case "dddd":
            return WEEKDAY_NAMES[d.getDay()];
        case "ddd":
            return WEEKDAY_NAMES[d.getDay()].slice(0, 3);
        case "HH":
            return pad2(d.getHours());
        case "H":
            return String(d.getHours());
        case "hh":
            return pad2(hour12);
        case "h":
            return String(hour12);
        case "mm":
            return pad2(d.getMinutes());
        case "ss":
            return pad2(d.getSeconds());
        default:
            return d.getHours() < 12 ? "AM" : "PM";
    }
}

Object.assign(BUILTIN_FUNCTIONS, {
    HOUR: datePart((d) => d.getHours()),
    MINUTE: datePart((d) => d.getMinutes()),
    SECOND: datePart((d) => d.getSeconds()),
    // WEEKNUM(date, type): type 1 and 2, 11 to 17 name the day a week starts
    // on, as WEEKDAY's types do, and week 1 holds 1 January; 21 is the ISO week.
    WEEKNUM: (args) => {
        const d = toDate(args[0]);
        const kind = isBlank(args[1]) ? 1 : wholeArg(args, 1, 1);
        const err = firstError([d, kind]);

        if (err) return err;
        const day = dayNumber(d);

        if (kind === 21) {
            const thursday = day + 4 - (((d.getDay() + 6) % 7) + 1);
            const year = new Date(thursday * DAY_MS).getUTCFullYear();

            return Math.floor((thursday - Date.UTC(year, 0, 1) / DAY_MS) / 7) + 1;
        }

        const start = WEEK_STARTS[kind];

        if (start === undefined) return NUM;
        const jan1 = new Date(d.getFullYear(), 0, 1);
        const offset = (jan1.getDay() - start + 7) % 7;

        return Math.floor((day - dayNumber(jan1) + offset) / 7) + 1;
    },
    // The last day of the month the given months from the date's, without a
    // time.
    EOMONTH: (args) => {
        const { d, months, err } = monthsArgs(args);

        if (err) return err;
        const moved = addMonths(new Date(d.getFullYear(), d.getMonth(), 1), months);

        return isFormulaError(moved)
            ? moved
            : new Date(moved.getFullYear(), moved.getMonth() + 1, 0);
    },
    // The date the given months on, without a time.
    EDATE: (args) => {
        const { d, months, err } = monthsArgs(args);

        return err || addMonths(new Date(d.getFullYear(), d.getMonth(), d.getDate()), months);
    },
    // The first date minus the second in whole units, negative where the
    // first is earlier. Units: milliseconds, seconds, minutes, hours, days,
    // weeks, months, quarters, years; days when left out.
    DATETIME_DIFF: (args) => {
        const a = toDate(args[0]);
        const b = toDate(args[1]);
        const unit = isBlank(args[2]) ? "days" : toText(args[2]);
        const err = firstError([a, b, unit]);

        if (err) return err;
        const span = wallMillis(a) - wallMillis(b);
        const sign = span < 0 ? -1 : 1;

        switch (unitName(unit)) {
            case "milliseconds":
            case "millisecond":
                return span;
            case "seconds":
            case "second":
                return Math.trunc(span / 1000);
            case "minutes":
            case "minute":
                return Math.trunc(span / 60000);
            case "hours":
            case "hour":
                return Math.trunc(span / 3600000);
            case "days":
            case "day":
                return Math.trunc(span / DAY_MS);
            case "weeks":
            case "week":
                return Math.trunc(span / (7 * DAY_MS));
            case "months":
            case "month":
                return sign * monthsBetween(a, b);
            case "quarters":
            case "quarter":
                return sign * Math.trunc(monthsBetween(a, b) / 3);
            case "years":
            case "year":
                return sign * Math.trunc(monthsBetween(a, b) / 12);
            default:
                return NUM;
        }
    },
    // Writes a date by a pattern of YYYY YY MMMM MMM MM M DD D dddd ddd HH H
    // hh h mm ss A, anything else being kept as it is and [text] being kept
    // without its brackets. English names; YYYY-MM-DD when the pattern is left
    // out.
    DATETIME_FORMAT: (args) => {
        const d = toDate(args[0]);
        const pattern = isBlank(args[1]) ? "YYYY-MM-DD" : toText(args[1]);
        const err = firstError([d, pattern]);

        if (err) return err;
        let rest = pattern;
        let out = "";

        while (rest) {
            const end = rest.indexOf("]");

            if (rest[0] === "[" && end > 0) {
                out += rest.slice(1, end);
                rest = rest.slice(end + 1);
                continue;
            }

            const token = FORMAT_TOKENS.find((t) => rest.startsWith(t));
            const size = token ? token.length : String.fromCodePoint(rest.codePointAt(0)).length;

            out += token ? formatToken(token, d) : rest.slice(0, size);
            rest = rest.slice(size);
        }

        return out;
    },
    IS_BEFORE: compareDates((a, b) => a < b),
    IS_AFTER: compareDates((a, b) => a > b),
    // Whether both are in the same year, month, day, hour, minute or second;
    // to the millisecond when the unit is left out.
    IS_SAME: (args) => {
        const a = toDate(args[0]);
        const b = toDate(args[1]);
        const unit = isBlank(args[2]) ? "milliseconds" : toText(args[2]);
        const err = firstError([a, b, unit]);

        if (err) return err;
        const [wallA, wallB] = [wallMillis(a), wallMillis(b)];
        const sameBy = (size) => Math.floor(wallA / size) === Math.floor(wallB / size);

        switch (unitName(unit)) {
            case "milliseconds":
            case "millisecond":
                return wallA === wallB;
            case "seconds":
            case "second":
                return sameBy(1000);
            case "minutes":
            case "minute":
                return sameBy(60000);
            case "hours":
            case "hour":
                return sameBy(3600000);
            case "days":
            case "day":
                return sameBy(DAY_MS);
            case "months":
            case "month":
                return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth();
            case "years":
            case "year":
                return a.getFullYear() === b.getFullYear();
            default:
                return NUM;
        }
    },
});

Object.assign(BUILTIN_FUNCTIONS, {
    // IFS(test, value, test, value, ...): the value of the first test that
    // holds. #VALUE! where none does, as SWITCH has no #N/A to give, and where
    // a test has no value.
    IFS: (args) => {
        if (args.length === 0 || args.length % 2 === 1) return VALUE;

        for (let i = 0; i < args.length; i += 2) {
            const test = toBool(args[i]);

            if (isFormulaError(test)) return test;
            if (test) return args[i + 1];
        }

        return VALUE;
    },
    // Whether an odd number of the values hold, a field's blank or text being
    // skipped as AND and OR skip them.
    XOR: (args, nodes) => {
        const values = logicalsOf(args, nodes);

        return isFormulaError(values) ? values : values.filter(Boolean).length % 2 === 1;
    },
    BLANK: () => null,
    // Whether the value is a number, or text that reads as one; a date, a
    // yes/no and a blank are not.
    ISNUMBER: (args) => {
        const v = args[0];

        if (typeof v === "number") return !Number.isNaN(v);

        return typeof v === "string" && !Number.isNaN(readNumber(v));
    },
    // Whether the value is text that does not read as a number or a date.
    ISTEXT: (args) => {
        const v = args[0];

        return typeof v === "string" && Number.isNaN(readNumber(v)) && !asDate(v);
    },
    ISERROR: (args) => isFormulaError(args[0]),
});

// The names of the functions a formula may call.
export const expressionFunctionNames = () => Object.keys(BUILTIN_FUNCTIONS);

// A Simple calculation works some functions out with the Advanced one's own,
// so both give the same answer.
export const callExpressionFunction = (name, args) => BUILTIN_FUNCTIONS[name](args);

// A field's value as a formula reads it: nothing typed is blank, and a list
// of choices is its items joined by commas.
function fieldValue(v) {
    if (Array.isArray(v)) v = v.map((item) => (item == null ? "" : String(item))).join(",");
    if (isBlank(v) || v === "") return null;
    if (typeof v === "object" && !(v instanceof Date)) return String(v);

    return v;
}

function addDays(date, days) {
    const whole = Math.floor(days);

    if (Math.abs(whole) > 3700000) return NUM;
    const moved = new Date(date);

    moved.setDate(moved.getDate() + whole);
    if (days !== whole) {
        moved.setMilliseconds(moved.getMilliseconds() + Math.round((days - whole) * DAY_MS));
    }

    const year = moved.getFullYear();

    return year >= 1900 && year <= 9999 ? moved : NUM;
}

// Dates subtract as days and move by a number of days, as in a spreadsheet.
// undefined where the operation is not one on dates.
function dateArithmetic(op, left, right) {
    if (op !== "+" && op !== "-") return undefined;
    const l = asDate(left);
    const r = asDate(right);

    if (l && r) return op === "-" ? serial(l) - serial(r) : undefined;
    if (l) {
        const n = toNum(right);

        return isFormulaError(n) ? n : addDays(l, op === "+" ? n : -n);
    }

    if (r && op === "+") {
        const n = toNum(left);

        return isFormulaError(n) ? n : addDays(r, n);
    }

    return undefined;
}

// A value placed for comparing: numbers sort before text, text before
// TRUE/FALSE, and a blank is 0, "" or FALSE to match the other side.
function comparable(v) {
    if (isBlank(v)) return null;
    if (typeof v === "boolean") return [2, v];
    if (typeof v === "number") return [0, v];

    const d = asDate(v);

    if (d) return [0, serial(d)];
    const n = readNumber(v);

    return Number.isNaN(n) ? [1, String(v).toLowerCase()] : [0, n];
}

const BLANK_AS = [0, "", false];

function compare(left, right) {
    let l = comparable(left);
    let r = comparable(right);

    if (!l && !r) return 0;
    l = l || [r[0], BLANK_AS[r[0]]];
    r = r || [l[0], BLANK_AS[l[0]]];
    if (l[0] !== r[0]) return l[0] - r[0];
    if (l[1] === r[1]) return 0;

    return l[1] < r[1] ? -1 : 1;
}

const COMPARISONS = {
    "=": (c) => c === 0,
    "==": (c) => c === 0,
    "<>": (c) => c !== 0,
    "!=": (c) => c !== 0,
    "<": (c) => c < 0,
    "<=": (c) => c <= 0,
    ">": (c) => c > 0,
    ">=": (c) => c >= 0,
};

// Nested text functions could otherwise grow a value until the tab runs out
// of memory.
const cappedText = (text) => (text.length > MAX_RESULT_UNITS ? VALUE : text);

function binary(op, left, right) {
    const err = firstError([left, right]);

    if (err) return err;
    if (op === "&") return cappedText(toText(left) + toText(right));
    if (COMPARISONS[op]) return COMPARISONS[op](compare(left, right));

    const dated = dateArithmetic(op, left, right);

    if (dated !== undefined) return typeof dated === "number" ? finite(dated) : dated;
    const a = toNum(left);
    const b = toNum(right);
    const numErr = firstError([a, b]);

    if (numErr) return numErr;
    if ((op === "/" || op === "%") && b === 0) return DIV0;

    switch (op) {
        case "+":
            return finite(a + b);
        case "-":
            return finite(a - b);
        case "*":
            return finite(a * b);
        case "/":
            return finite(a / b);
        default:
            return finite(a - b * Math.floor(a / b));
    }
}

const TOKEN_PATTERN =
    /\s*(?:(\d+\.?\d*)|(\[[^\]]*\])|("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')|([A-Za-z_][A-Za-z0-9_]*)|(==|!=|<=|>=|<>|&&|\|\||[-+*/%()<>,!=&]))/y;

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

        while (peek().type === "op" && ["=", "==", "<>", "!="].includes(peek().value)) {
            const op = advance().value;

            left = { type: "binary", op, left, right: parseComparison() };
        }

        return left;
    }

    function parseComparison() {
        let left = parseConcat();

        while (peek().type === "op" && ["<", "<=", ">", ">="].includes(peek().value)) {
            const op = advance().value;

            left = { type: "binary", op, left, right: parseConcat() };
        }

        return left;
    }

    function parseConcat() {
        let left = parseAdditive();

        while (peek().type === "op" && peek().value === "&") {
            advance();
            left = { type: "binary", op: "&", left, right: parseAdditive() };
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
            const word = t.value.toUpperCase();

            if (
                (word === "TRUE" || word === "FALSE") &&
                !(peek().type === "op" && peek().value === "(")
            ) {
                return { type: "literal", value: word === "TRUE" };
            }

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

        if (t.type === "eof") throw new ParseError("unexpected_end");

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
            return fieldValue(resolveField(node.name));
        case "unary": {
            const v = evaluateNode(node.operand, resolveField);

            if (node.op === "-") {
                const n = toNum(v);

                return isFormulaError(n) ? n : finite(-n);
            }

            const b = toBool(v);

            return isFormulaError(b) ? b : !b;
        }

        case "logical": {
            const left = toBool(evaluateNode(node.left, resolveField));
            const right = toBool(evaluateNode(node.right, resolveField));
            const err = firstError([left, right]);

            if (err) return err;

            return node.op === "&&" ? left && right : left || right;
        }

        case "binary":
            return binary(
                node.op,
                evaluateNode(node.left, resolveField),
                evaluateNode(node.right, resolveField),
            );

        case "call": {
            const fn = BUILTIN_FUNCTIONS[node.name];

            if (!fn) throw new ParseError("unknown_function", { name: node.name });
            const args = node.args.map((a) => evaluateNode(a, resolveField));

            if (hasBlankDate(node.name, args)) return null;
            const result = fn(args, node.args);

            if (typeof result === "number") return finite(result);

            return typeof result === "string" ? cappedText(result) : result;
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

const TEXT_FUNCTIONS = new Set([
    "JOIN",
    "CONCAT",
    "CONCATENATE",
    "TEXTJOIN",
    "LEFT",
    "RIGHT",
    "MID",
    "TRIM",
    "UPPER",
    "LOWER",
    "PROPER",
    "REPLACE",
    "SUBSTITUTE",
    "REPT",
    "T",
    "TEXT",
    "DATETIME_FORMAT",
]);

const CHOICE_FUNCTIONS = new Set(["IF", "IFERROR", "IFS", "SWITCH"]);

function nodeReturnsText(node) {
    if (!node) return false;

    // An empty text is how a number column shows a blank, not a text result.
    if (node.type === "literal") return typeof node.value === "string" && node.value !== "";
    if (node.type === "binary") return node.op === "&";
    if (node.type !== "call") return false;
    if (TEXT_FUNCTIONS.has(node.name)) return true;

    if (node.name === "IF") return node.args.slice(1, 3).some(nodeReturnsText);

    return CHOICE_FUNCTIONS.has(node.name) && node.args.some(nodeReturnsText);
}

export const isTextFunction = (name) => TEXT_FUNCTIONS.has(String(name).toUpperCase());

// Whether an Advanced formula's result is text, from its top-level function.
export function expressionReturnsText(source) {
    try {
        return nodeReturnsText(parse(tokenize(source)));
    } catch {
        return false;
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
