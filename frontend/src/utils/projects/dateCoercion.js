// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Shared by formulas.js and expressionParser.js, which otherwise couldn't
// both use the same date logic without one importing the other — formulas.js
// already imports evaluateExpression from expressionParser.js, so having
// expressionParser.js import this (not formulas.js) keeps the dependency
// graph a DAG instead of a cycle. Kept dependency-free itself for the same
// reason.

const stripQuotes = (s) =>
    typeof s === "string" &&
    s.length >= 2 &&
    ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'")))
        ? s.slice(1, -1)
        : s;

export const coerceDate = (v) => {
    if (v == null || v === "") return null;
    if (v instanceof Date && !Number.isNaN(v.getTime())) return v;

    if (typeof v === "string") v = stripQuotes(v.trim());

    if (typeof v === "number" || /^-?\d+(\.\d+)?$/.test(String(v))) {
        const n = Number(v);

        if (Number.isFinite(n)) {
            const ms = n >= 1e12 ? n : n * 1000;
            const d = new Date(ms);

            return Number.isNaN(d.getTime()) ? null : d;
        }
    }

    // A date field comes as its day at midnight UTC, which is that day
    // wherever the user is, not the moment it names.
    if (typeof v === "string") {
        const m = v.match(/^(\d{4})-(\d{2})-(\d{2})(?:T00:00:00(?:\.0+)?Z)?$/);

        if (m) {
            const y = parseInt(m[1], 10);
            const mo = parseInt(m[2], 10) - 1;
            const d = parseInt(m[3], 10);
            const dt = new Date(y, mo, d);

            return Number.isNaN(dt.getTime()) ? null : dt;
        }
    }

    const dt = new Date(v);

    return Number.isNaN(dt.getTime()) ? null : dt;
};

export const datedif = (start, end, unit) => {
    const s = coerceDate(start);
    const e = coerceDate(end);

    if (!s || !e) return null;

    const u = String(unit || "D").toUpperCase();

    if (u === "D") return Math.floor((e - s) / 86400000);

    if (u === "M") {
        let months = (e.getFullYear() - s.getFullYear()) * 12 + (e.getMonth() - s.getMonth());

        if (e.getDate() < s.getDate()) months -= 1;

        return months;
    }

    if (u === "Y") {
        let years = e.getFullYear() - s.getFullYear();

        if (
            e.getMonth() < s.getMonth() ||
            (e.getMonth() === s.getMonth() && e.getDate() < s.getDate())
        )
            years -= 1;

        return years;
    }

    return null;
};
