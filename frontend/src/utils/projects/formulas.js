// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { fieldLabel } from "./rows";
import {
    callExpressionFunction,
    evaluateExpression,
    isFormulaError,
    mapFieldRefs,
    expressionReturnsText,
    isTextFunction,
    readNumber,
    validateExpression,
} from "./expressionParser";
import { coerceDate, datedif } from "./dateCoercion";

export const headerKey = (h) => h?.header_name || h?.name || "";

// Internal names are always unique, so a label shared with another field
// gets its internal name added.
export function fieldRefLabel(header, allHeaders) {
    const label = fieldLabel(header);
    const collides = (allHeaders || []).some(
        (h) => h !== header && headerKey(h) !== headerKey(header) && fieldLabel(h) === label,
    );

    return collides ? `${label} (${headerKey(header)})` : label;
}

// A form or app field carries its label as label, a table header as
// display_name.
const refLabelOf = (h) => h?.label || fieldLabel(h);

// resolveFieldRef finds the field a reference typed in the formula editor
// names: a label first, as the editor shows labels, then a label told apart
// by its internal name, then an internal name.
export function resolveFieldRef(refText, allHeaders) {
    const headers = allHeaders || [];
    const text = (refText || "").trim();
    const matches = headers.filter((h) => refLabelOf(h) === text);

    if (matches.length === 1) return matches[0];
    const m = /^(.*) \(([^()]+)\)$/.exec(text);

    if (m) {
        const byInternal = headers.find((h) => headerKey(h) === m[2]);

        if (byInternal) return byInternal;
    }

    return headers.find((h) => headerKey(h) === text) || null;
}

// A saved advanced formula names fields by internal name, which renaming a
// field or giving two fields one label does not change. A reference that
// names no field is kept as it is.
export const expressionWithIds = (source, allHeaders) =>
    mapFieldRefs(source, (ref) => {
        const field = resolveFieldRef(ref, allHeaders);

        return field ? headerKey(field) : ref;
    });

// The editor shows a saved formula's internal names as labels. A label
// holding "]" cannot be written as a reference, so its internal name stays.
export const expressionWithLabels = (source, allHeaders) =>
    mapFieldRefs(source, (ref) => {
        const field = (allHeaders || []).find((h) => headerKey(h) === ref.trim());
        const label = field ? fieldRefLabel(field, allHeaders) : "";

        return label && !label.includes("]") ? label : ref;
    });

export const stripQuotes = (s) =>
    typeof s === "string" &&
    s.length >= 2 &&
    ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'")))
        ? s.slice(1, -1)
        : s;

export const toNumber = (v) => {
    if (typeof v === "number") return Number.isFinite(v) ? v : NaN;
    if (typeof v === "string") {
        const cleaned = v.replace(",", ".").replace(/[^\d.-]/g, "");
        const n = parseFloat(cleaned);

        return Number.isFinite(n) ? n : NaN;
    }

    return NaN;
};

// n with its decimal point moved by places, read from its first fifteen
// digits: the float 3.50 × 1.21 is 4.2349999999999994, but 423.5 at two places.
const shiftDecimals = (n, places) => {
    const [digits, exponent = "0"] = n.toPrecision(15).split("e");

    return Number(`${digits}e${Number(exponent) + places}`);
};

// Rounds n to places decimals as on paper: a half away from zero, so 1.005 is
// 1.01 and -2.5 is -3. It rounds the size, so Math.ceil rounds away from zero
// and Math.floor toward it.
export const roundDecimals = (n, places, round = Math.round) => {
    const shifted = shiftDecimals(Math.abs(n), places);

    // A float this large has no digits left at these places.
    if (shifted > Number.MAX_SAFE_INTEGER) return n;

    return (Math.sign(n) * round(shifted)) / 10 ** places || 0;
};

// Whether a formula reads any field. A field slot left empty when it was set
// up reads none.
const readsFields = (spec) =>
    Array.isArray(spec?.args) &&
    spec.args.some((a) => a?.type === "field" && String(stripQuotes(a.value ?? "")).trim() !== "");

// formulaArgsFor turns a saved formula's arguments back into what the formula
// editor holds: the header for an argument that names a field, or the value
// typed. A variadic formula marks its field arguments itself; a fixed one
// says in its catalog entry which of its arguments are fields.
export const formulaArgsFor = (formula, spec, headers) =>
    (spec?.args || []).slice(formula.separator ? 1 : 0).map((a, i) => {
        const isField =
            formula.arity === "variadic" ? a.type === "field" : formula.args?.[i]?.kind === "field";

        return isField
            ? headers.find((h) => (h.header_name || h.name) === a.value) || null
            : (a.value ?? "");
    });

// A join saves its separator as the first argument, ahead of its fields.
export const joinSeparatorOf = (spec) => stripQuotes(spec?.args?.[0]?.value ?? ", ");

export const normalizeFormulaSpec = (spec) => {
    if (!spec) return null;
    try {
        return JSON.parse(JSON.stringify(spec));
    } catch {}

    return typeof spec === "object" ? { ...spec } : null;
};

// Returns true when a calculations cell shows a computed value, so editing
// what it stores would change nothing. Only an aggregate over no fields
// shows the value stored in the cell; TODAY or ROUND of constants compute.
export const isComputedCalculations = (header) => {
    if ((header?.header_usage || "").toLowerCase() !== "calculations") return false;
    const spec = normalizeFormulaSpec(header?.formula);
    const aggregate = ["SUM", "AVERAGE", "MIN", "MAX", "PRODUCT"].includes(
        String(spec?.name || "").toUpperCase(),
    );
    const overFields = readsFields(spec);

    return !aggregate || overFields;
};

const resolveArg = (argSpec, row) => {
    if (!argSpec) return null;
    if (argSpec.type === "field") {
        const key = stripQuotes(argSpec.value);

        return row?.[key];
    }

    if (argSpec.type === "const") return stripQuotes(argSpec.value);

    return null;
};

// A select cell holds its option; an Advanced formula reads the option's name,
// as the server and the app page do.
export const optionName = (v) =>
    v && typeof v === "object" && !Array.isArray(v) && !(v instanceof Date) && "name" in v
        ? v.name
        : v;

// The submissions export works a Simple calculation out the same way on the
// server, in app/workspace_form_calculation.go, so a change here belongs there
// too.
export const evaluateFormulaForRow = (header, row, allHeaders = []) => {
    const spec = header?.formula;

    if (!spec || (!spec.name && spec.type !== "expression" && spec.type !== "rollup")) return "";

    // A rollup is worked out by the server from the linked rows and comes in
    // the row, under the column's own name.
    if (spec.type === "rollup") return row?.[headerKey(header)] ?? "";

    if (spec.type === "expression") {
        if (!spec.source) return "";
        const fieldOf = (refText) =>
            (allHeaders || []).find((h) => headerKey(h) === refText.trim());

        // A reference to no field shows nothing, as the server leaves it.
        if (!validateExpression(spec.source, fieldOf).ok) return "";
        const result = evaluateExpression(spec.source, (refText) => {
            const field = fieldOf(refText);

            return field ? optionName(row?.[headerKey(field)]) : undefined;
        });

        if (!result.ok) return "";
        const value = result.value;

        if (isFormulaError(value)) return value.code;
        if (typeof value === "boolean") return value ? "TRUE" : "FALSE";

        return value ?? "";
    }

    const rawArgs = Array.isArray(spec.args) ? spec.args.map((a) => resolveArg(a, row)) : [];
    const fn = String(spec.name).toUpperCase();

    const isAggregator = ["SUM", "AVERAGE", "MIN", "MAX", "PRODUCT"].includes(fn);
    const hasFieldArgs = readsFields(spec);

    if (isAggregator && hasFieldArgs) {
        const nums = rawArgs.map(toNumber).filter(Number.isFinite);

        switch (fn) {
            case "SUM":
                return nums.reduce((acc, n) => acc + n, 0);
            case "AVERAGE":
                return nums.length ? nums.reduce((a, b) => a + b, 0) / nums.length : 0;
            case "MIN":
                return nums.length ? Math.min(...nums) : "";
            case "MAX":
                return nums.length ? Math.max(...nums) : "";
            case "PRODUCT":
                return nums.length ? nums.reduce((a, b) => a * b, 1) : "";
        }
    }

    if (isAggregator && !hasFieldArgs) {
        const key = headerKey(header);
        const v = toNumber(row?.[key]);

        return Number.isFinite(v) ? v : "";
    }

    switch (fn) {
        case "SUM": {
            const nums = rawArgs.map(toNumber).filter(Number.isFinite);

            return nums.reduce((acc, n) => acc + n, 0);
        }

        case "AVERAGE": {
            const nums = rawArgs.map(toNumber).filter(Number.isFinite);

            return nums.length ? nums.reduce((a, b) => a + b, 0) / nums.length : 0;
        }

        case "PRODUCT": {
            const nums = rawArgs.map(toNumber).filter(Number.isFinite);

            return nums.length ? nums.reduce((a, b) => a * b, 1) : 0;
        }

        // Like SUM, a field with no number is skipped, so the first number left
        // is the one the rest come off.
        case "SUBTRACT": {
            const nums = rawArgs.map(toNumber).filter(Number.isFinite);

            return nums.length ? nums.slice(1).reduce((a, b) => a - b, nums[0]) : "";
        }

        // Unlike SUBTRACT an empty value is not skipped: leaving out a divisor
        // would change the answer, so it makes the result empty, as a zero does.
        case "DIVIDE": {
            const nums = rawArgs.map(toNumber);

            if (!nums.length || !nums.every(Number.isFinite)) return "";
            if (nums.slice(1).includes(0)) return "";

            return nums.slice(1).reduce((a, b) => a / b, nums[0]);
        }

        case "MIN": {
            const nums = rawArgs.map(toNumber).filter(Number.isFinite);

            return nums.length ? Math.min(...nums) : "";
        }

        case "MAX": {
            const nums = rawArgs.map(toNumber).filter(Number.isFinite);

            return nums.length ? Math.max(...nums) : "";
        }

        case "ROUND": {
            const n = toNumber(rawArgs[0]);
            const d = Math.max(0, parseInt(rawArgs[1] ?? 0, 10) || 0);

            if (!Number.isFinite(n)) return "";

            return roundDecimals(n, d);
        }

        case "ROUNDUP": {
            const n = toNumber(rawArgs[0]);
            const d = Math.max(0, parseInt(rawArgs[1] ?? 0, 10) || 0);

            if (!Number.isFinite(n)) return "";

            return roundDecimals(n, d, Math.ceil);
        }

        case "ROUNDDOWN": {
            const n = toNumber(rawArgs[0]);
            const d = Math.max(0, parseInt(rawArgs[1] ?? 0, 10) || 0);

            if (!Number.isFinite(n)) return "";

            return roundDecimals(n, d, Math.floor);
        }

        case "ABS": {
            const n = toNumber(rawArgs[0]);

            return Number.isFinite(n) ? Math.abs(n) : "";
        }

        case "POWER": {
            const base = toNumber(rawArgs[0]);
            const exp = toNumber(rawArgs[1]);

            return Number.isFinite(base) && Number.isFinite(exp) ? Math.pow(base, exp) : "";
        }

        case "TAX_TOTAL": {
            const [qty, price, taxRate] = rawArgs.map(toNumber);

            if (![qty, price, taxRate].every(Number.isFinite)) return "";

            return roundDecimals(qty * price * (1 + taxRate / 100), 2);
        }

        case "TAX_AMOUNT": {
            const [qty, price, taxRate] = rawArgs.map(toNumber);

            if (![qty, price, taxRate].every(Number.isFinite)) return "";

            return roundDecimals(qty * price * (taxRate / 100), 2);
        }

        case "IF": {
            const test = !!rawArgs[0];

            return test ? rawArgs[1] : rawArgs[2];
        }

        case "AND": {
            return rawArgs.every((v) => !!v);
        }

        case "OR": {
            return rawArgs.some((v) => !!v);
        }

        case "NOT": {
            return !rawArgs[0];
        }

        case "CONCATENATE": {
            return rawArgs.map((v) => (v == null ? "" : String(v))).join("");
        }

        case "LEFT": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);
            const n = parseInt(rawArgs[1] ?? 1, 10) || 1;

            return s.slice(0, Math.max(0, n));
        }

        case "RIGHT": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);
            const n = parseInt(rawArgs[1] ?? 1, 10) || 1;

            return s.slice(-Math.max(0, n));
        }

        case "MID": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);
            const start1 = parseInt(rawArgs[1] ?? 1, 10) || 1;
            const len = Math.max(0, parseInt(rawArgs[2] ?? 1, 10) || 1);
            const start0 = Math.max(0, start1 - 1);

            return s.substring(start0, start0 + len);
        }

        case "LEN": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);

            return s.length;
        }

        case "TRIM": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);

            return s.trim().replace(/\s+/g, " ");
        }

        case "UPPER": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);

            return s.toUpperCase();
        }

        case "LOWER": {
            const s = rawArgs[0] == null ? "" : String(rawArgs[0]);

            return s.toLowerCase();
        }

        case "TODAY": {
            const d = new Date();

            d.setHours(0, 0, 0, 0);

            return d;
        }

        case "NOW": {
            return new Date();
        }

        case "DATE": {
            const y = parseInt(rawArgs[0], 10) || 0;
            const m = (parseInt(rawArgs[1], 10) || 1) - 1;
            const d = parseInt(rawArgs[2], 10) || 1;
            const dt = new Date(y, m, d);

            return Number.isNaN(dt.getTime()) ? "" : dt;
        }

        case "YEAR": {
            const d = coerceDate(rawArgs[0]);

            return d ? d.getFullYear() : "";
        }

        case "MONTH": {
            const d = coerceDate(rawArgs[0]);

            return d ? d.getMonth() + 1 : "";
        }

        case "DAY": {
            const d = coerceDate(rawArgs[0]);

            return d ? d.getDate() : "";
        }

        case "DATEDIF": {
            const unit = stripQuotes(String(rawArgs[2] ?? "D"));
            const out = datedif(rawArgs[0], rawArgs[1], unit);

            return out == null ? "" : out;
        }

        case "WEEKDAY": {
            const d = coerceDate(rawArgs[0]);

            if (!d) return "";
            const type = parseInt(rawArgs[1] ?? 1, 10) || 1;
            const js = d.getDay(); // 0=Sun..6=Sat

            if (type === 2 || type === 3) return js === 0 ? 7 : js; // Mon=1..Sun=7

            return js + 1; // Sun=1..Sat=7
        }

        case "DATEADD":
        case "WORKDAY":
        case "NETWORKDAYS": {
            const out = callExpressionFunction(fn, rawArgs);

            return isFormulaError(out) ? "" : out;
        }

        case "JOIN": {
            const [separator, ...values] = rawArgs;
            const out = callExpressionFunction("TEXTJOIN", [
                separator,
                true,
                ...values.map(optionName),
            ]);

            return isFormulaError(out) ? "" : out;
        }

        default:
            return "";
    }
};

const fieldsRead = (spec) => {
    if (spec.type !== "expression") {
        return (spec.args || [])
            .filter((a) => a?.type === "field")
            .map((a) => String(stripQuotes(a.value ?? "")).trim());
    }

    const names = [];

    mapFieldRefs(String(spec.source || ""), (ref) => {
        names.push(ref.trim());

        return ref;
    });

    return names;
};

// A calculation that reads a field the user's role hides is worked out by the
// server, which has that field, so its row brings the result to show.
const readsUnseenField = (header, spec, allHeaders) => {
    if (!headerKey(header) || !allHeaders?.length) return false;

    const seen = new Set(allHeaders.map(headerKey));

    return fieldsRead(spec).some((name) => name !== "" && !seen.has(name));
};

const servedResult = (header, row) => {
    const v = row?.[headerKey(header)];

    if (typeof v === "string" && v.trim() !== "" && Number.isFinite(Number(v))) return Number(v);

    return v ?? "";
};

const rowResult = (header, spec, row, allHeaders) =>
    readsUnseenField(header, spec, allHeaders)
        ? servedResult(header, row)
        : evaluateFormulaForRow({ ...header, formula: spec }, row, allHeaders);

export const calculateRowValueForRow = (header, row, allHeaders = []) => {
    if (!row) return "";
    if ((header?.header_usage || "").toLowerCase() !== "calculations") return "";

    const spec = normalizeFormulaSpec(header?.formula);

    if (!spec || (!spec.name && spec.type !== "expression" && spec.type !== "rollup")) return "";

    return rowResult(header, spec, row, allHeaders);
};

// The decimals a number shows in: as many as its field names, or up to two.
const shownDecimals = (header) =>
    header?.decimals != null && header.decimals !== ""
        ? Math.max(0, parseInt(header.decimals, 10) || 0)
        : 2;

const AMOUNT_FUNCTIONS = [
    "SUM",
    "AVERAGE",
    "MIN",
    "MAX",
    "PRODUCT",
    "SUBTRACT",
    "DIVIDE",
    "ABS",
    "TAX_TOTAL",
    "TAX_AMOUNT",
];

const isDecimalField = (header) => (header?.header_usage || "").toLowerCase() === "decimal";

// amountColumns names the Simple calculations that work out an amount from a
// decimal field. They show that field's two decimals, so 3.5 shows as 3.50
// beside it.
export const amountColumns = (headers) => {
    const decimals = new Set(headers.filter(isDecimalField).map(headerKey));

    const readsDecimal = (header) => {
        if ((header?.header_usage || "").toLowerCase() !== "calculations") return false;

        const spec = normalizeFormulaSpec(header.formula);

        if (!AMOUNT_FUNCTIONS.includes(String(spec?.name || "").toUpperCase())) return false;

        return (spec.args || []).some(
            (a) => a?.type === "field" && decimals.has(stripQuotes(a.value)),
        );
    };

    return new Set(headers.filter(readsDecimal).map(headerKey));
};

// lookupsOfDecimals names the lookups of a decimal field in another table.
// They show that field's two decimals.
export const lookupsOfDecimals = (headers, tables) => {
    const isLookupOfDecimal = (header) => {
        const spec = normalizeFormulaSpec(header?.formula);

        if (spec?.type !== "rollup") return false;

        const arg = (type) => (spec.args || []).find((a) => a?.type === type)?.value;

        if (String(arg("op") || "").toUpperCase() !== "LOOKUP") return false;

        const source = (tables || [])
            .find((table) => table.id === arg("table"))
            ?.headers?.find((h) => headerKey(h) === stripQuotes(arg("source") || ""));

        return isDecimalField(source);
    };

    return new Set(headers.filter(isLookupOfDecimal).map(headerKey));
};

const NUMERIC_ROLLUP_OPS = ["SUM", "AVERAGE", "MIN", "MAX"];

const isNumericRollup = (header) => {
    const spec = normalizeFormulaSpec(header?.formula);

    if (spec?.type !== "rollup") return false;

    const op = (spec.args || []).find((a) => a?.type === "op");

    return NUMERIC_ROLLUP_OPS.includes(String(op?.value || "").toUpperCase());
};

export const formatCellValue = (v, header) => {
    // The server sends a rollup as text and its footer total as a number; a
    // numeric one shows two decimals.
    const isNumeric =
        typeof v === "number"
            ? Number.isFinite(v)
            : typeof v === "string" && v.trim() !== "" && Number.isFinite(Number(v));

    if (isNumeric && isNumericRollup(header)) {
        const places = shownDecimals(header);

        return roundDecimals(Number(v), places).toFixed(places);
    }

    if (v instanceof Date && !Number.isNaN(v.getTime())) {
        const dd = String(v.getDate()).padStart(2, "0");
        const mm = String(v.getMonth() + 1).padStart(2, "0");
        const yyyy = v.getFullYear();
        const dateStr = `${dd}.${mm}.${yyyy}`;

        const hasTime =
            v.getHours() !== 0 ||
            v.getMinutes() !== 0 ||
            v.getSeconds() !== 0 ||
            v.getMilliseconds() !== 0;

        if (hasTime) {
            const HH = String(v.getHours()).padStart(2, "0");
            const MI = String(v.getMinutes()).padStart(2, "0");

            return `${dateStr} ${HH}:${MI}`;
        }

        return dateStr;
    }

    if (typeof v === "number" && Number.isFinite(v)) {
        // A field that names its decimals shows that many; otherwise up to
        // two, so 1.25 + 1.25 is 2.5, not 3.
        const places = shownDecimals(header);
        const rounded = roundDecimals(v, places);

        if (header?.decimals != null && header.decimals !== "") return rounded.toFixed(places);

        // An Advanced calculation shows two, as its totals and the app's
        // export do; a Simple one up to two.
        if (header?.formula && normalizeFormulaSpec(header.formula)?.type === "expression") {
            return rounded.toFixed(2);
        }

        return String(rounded);
    }

    if (v === null || v === undefined || v === "") return " ";

    return String(v);
};

// The footer of an aggregate column applies the column's own function to its
// rows' results: the average of the averages, not their sum. Row PRODUCTs are
// added, so a Quantity x Price column totals to the sum of its row totals.
const combineTotals = (name, nums) => {
    if (!nums.length) return "";

    switch (name) {
        case "SUM":
        case "PRODUCT":
            return nums.reduce((a, b) => a + b, 0);
        case "AVERAGE":
            return nums.reduce((a, b) => a + b, 0) / nums.length;
        case "MIN":
            return Math.min(...nums);
        case "MAX":
            return Math.max(...nums);
        default:
            return "";
    }
};

// A row's result as its cell shows it, so the total adds up what is shown.
const shownResult = (header, spec, row, allHeaders) => {
    const v = rowResult(header, spec, row, allHeaders);

    return typeof v === "number" && Number.isFinite(v)
        ? roundDecimals(v, shownDecimals(header))
        : toNumber(v);
};

const isDateHeader = (h) =>
    (h?.header_type || "").toUpperCase() === "DATE" || h?.header_usage === "date";

// The value a calculations column shows under its rows.
export const columnTotal = (header, rows, allHeaders = []) => {
    if (!Array.isArray(rows)) return "";

    if ((header?.header_usage || "").toLowerCase() !== "calculations") return "";

    const spec = normalizeFormulaSpec(header?.formula);

    if (!spec || (!spec.name && spec.type !== "expression" && spec.type !== "rollup")) return "";

    if (spec.type === "rollup") return "";

    if (spec.type === "expression") {
        const values = rows.map((row) => rowResult(header, spec, row, allHeaders));

        // Whether the result is a date is decided with every date field filled in,
        // so a column whose rows all have an empty date is still known to hold
        // dates, which are not added up. A date difference stays a number.
        const dateKeys = (allHeaders || []).filter(isDateHeader).map(headerKey);
        const filled = (row) => {
            const copy = { ...row };

            for (const k of dateKeys) if (!copy[k]) copy[k] = "2000-01-01";

            return copy;
        };
        const holdsDates = [
            ...values,
            ...rows.map((row) =>
                evaluateFormulaForRow({ ...header, formula: spec }, filled(row), allHeaders),
            ),
        ].some((v) => v instanceof Date);

        if (holdsDates) return "";

        if (expressionReturnsText(spec.source)) return "";

        // A text that is not wholly a number is no number, so the column is
        // text; an error code is left out of the sum as before.
        const isText = values.some(
            (v) =>
                typeof v === "string" &&
                v.trim() !== "" &&
                !v.startsWith("#") &&
                !Number.isFinite(readNumber(v)),
        );

        if (isText) return "";

        const nums = values
            .map((v) => (typeof v === "number" ? roundDecimals(v, 2) : readNumber(v)))
            .filter(Number.isFinite);

        return nums.length ? nums.reduce((a, b) => a + b, 0) : "";
    }

    const name = String(spec.name).toUpperCase();
    const AGGREGATORS = new Set(["SUM", "AVERAGE", "MIN", "MAX", "PRODUCT"]);

    const hasFieldArgs = readsFields(spec);
    const isVariadicAggregator = AGGREGATORS.has(name) && hasFieldArgs;

    if (isVariadicAggregator) {
        const nums = rows
            .map((row) => shownResult(header, spec, row, allHeaders))
            .filter(Number.isFinite);

        return combineTotals(name, nums);
    }

    if (AGGREGATORS.has(name) && !hasFieldArgs) {
        const key = headerKey(header);
        const nums = rows.map((row) => toNumber(row?.[key])).filter(Number.isFinite);

        return combineTotals(name, nums);
    }

    // The ratios of rows do not add up to a ratio of the whole, and a text
    // has no sum.
    if (name === "DIVIDE" || isTextFunction(name)) return "";

    const nums = rows
        .map((row) => shownResult(header, spec, row, allHeaders))
        .filter(Number.isFinite);

    if (!nums.length) return "";

    return nums.reduce((a, b) => a + b, 0);
};
