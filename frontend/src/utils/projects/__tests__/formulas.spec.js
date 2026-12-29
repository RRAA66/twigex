// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import {
    amountColumns,
    calculateRowValueForRow,
    evaluateFormulaForRow,
    fieldRefLabel,
    formatCellValue,
    columnTotal,
    expressionWithIds,
    expressionWithLabels,
    formulaArgsFor,
    isComputedCalculations,
    resolveFieldRef,
    roundDecimals,
    stripQuotes,
} from "../formulas";
import { POPULAR_FORMULAS } from "@/constants/formulasCatalog.js";

const calc = (formula, extra = {}) => ({
    name: "total",
    header_usage: "calculations",
    formula,
    ...extra,
});
const fields = (...names) => names.map((value) => ({ type: "field", value }));

const header = (name, args) => ({ formula: { name, args } });
const constArg = (value) => ({ type: "const", value: String(value) });
const fieldArg = (name) => ({ type: "field", value: name });

describe("calculateRowValueForRow", () => {
    it("adds the fields a SUM names", () => {
        const header = calc({ name: "SUM", args: fields("hours", "extra") });

        expect(calculateRowValueForRow(header, { hours: "2.5", extra: 4 })).toBe(6.5);
    });

    it("skips a field that holds no number", () => {
        const header = calc({ name: "SUM", args: fields("hours", "extra") });

        expect(calculateRowValueForRow(header, { hours: "3", extra: "" })).toBe(3);
    });

    it("averages the fields an AVERAGE names", () => {
        const header = calc({ name: "AVERAGE", args: fields("a", "b") });

        expect(calculateRowValueForRow(header, { a: 2, b: 4 })).toBe(3);
    });

    it("reads its own stored value for an aggregate over no fields", () => {
        const header = calc({ name: "SUM", args: [] });

        expect(calculateRowValueForRow(header, { total: "12" })).toBe(12);
    });

    it("works out a function of constants", () => {
        const header = calc({
            name: "ROUND",
            args: [
                { type: "const", value: "2.345" },
                { type: "const", value: "2" },
            ],
        });

        expect(calculateRowValueForRow(header, {})).toBe(2.35);
    });

    it("skips an unanswered field in a PRODUCT, as a spreadsheet does", () => {
        const header = calc({ name: "PRODUCT", args: fields("qty", "price") });

        expect(calculateRowValueForRow(header, { qty: 2, price: "" })).toBe(2);
        expect(calculateRowValueForRow(header, { qty: 2, price: null })).toBe(2);
        expect(calculateRowValueForRow(header, { qty: 2 })).toBe(2);
        expect(calculateRowValueForRow(header, { qty: "", price: "" })).toBe("");
        expect(calculateRowValueForRow(header, { qty: 2, price: "3.5" })).toBe(7);
    });

    it("multiplies by a constant beside a field", () => {
        const header = calc({
            name: "PRODUCT",
            args: [...fields("net"), { type: "const", value: "1.21" }],
        });

        expect(formatCellValue(calculateRowValueForRow(header, { net: "3.50" }))).toBe("4.24");
        expect(calculateRowValueForRow(header, { net: "" })).toBe(1.21);
    });

    it("rounds a half away from zero by its written digits", () => {
        const round = (value, digits) =>
            calculateRowValueForRow(
                calc({
                    name: "ROUND",
                    args: [
                        { type: "const", value },
                        { type: "const", value: digits },
                    ],
                }),
                {},
            );

        expect(round("1.005", "2")).toBe(1.01);
        expect(round("2.675", "2")).toBe(2.68);
        expect(round("1.255", "2")).toBe(1.26);
        expect(round("-1.005", "2")).toBe(-1.01);
        expect(round("0.5", "0")).toBe(1);
        expect(round("-2.5", "0")).toBe(-3);
    });

    it("rounds up away from zero and down toward it without float noise", () => {
        const fn = (name, value, digits) =>
            calculateRowValueForRow(
                calc({
                    name,
                    args: [
                        { type: "const", value },
                        { type: "const", value: digits },
                    ],
                }),
                {},
            );

        expect(fn("ROUNDUP", "1.1", "1")).toBe(1.1);
        expect(fn("ROUNDUP", "0.07", "2")).toBe(0.07);
        expect(fn("ROUNDUP", "1.11", "1")).toBe(1.2);
        expect(fn("ROUNDUP", "-1.11", "1")).toBe(-1.2);
        expect(fn("ROUNDDOWN", "1.19", "1")).toBe(1.1);
        expect(fn("ROUNDDOWN", "-1.19", "1")).toBe(-1.1);
    });

    it("is empty for a field that is not a calculation", () => {
        expect(calculateRowValueForRow({ name: "x", header_usage: "text" }, { x: 1 })).toBe("");
    });
});

describe("isComputedCalculations", () => {
    it("is true for an aggregate over fields", () => {
        expect(isComputedCalculations(calc({ name: "SUM", args: fields("a") }))).toBe(true);
    });

    it("is false for an aggregate over no fields, which is typed in", () => {
        expect(isComputedCalculations(calc({ name: "SUM", args: [] }))).toBe(false);
    });

    it("is true for any other function", () => {
        expect(isComputedCalculations(calc({ name: "TODAY", args: [] }))).toBe(true);
    });

    it("is false for a field that is not a calculation", () => {
        expect(isComputedCalculations({ header_usage: "text" })).toBe(false);
    });
});

describe("formatCellValue", () => {
    it("shows up to two decimals", () => {
        expect(formatCellValue(2.5)).toBe("2.5");
        expect(formatCellValue(1 / 3)).toBe("0.33");
    });

    it("shows the decimals a field names", () => {
        expect(formatCellValue(2.5, { decimals: 2 })).toBe("2.50");
    });

    it("shows an Advanced calculation with two decimals, as its total does", () => {
        const advanced = { formula: { type: "expression", source: "[Qty] * [Price]" } };

        expect(formatCellValue(2498, advanced)).toBe("2498.00");
        expect(formatCellValue(617.5, advanced)).toBe("617.50");
    });

    it("rounds an Advanced calculation's half by its written digits too", () => {
        const advanced = { formula: { type: "expression", source: "[Net] * [VAT]" } };

        expect(formatCellValue(3.5 * 1.21, advanced)).toBe("4.24");
        expect(formatCellValue(1.005, advanced)).toBe("1.01");
    });

    it("leaves a Simple calculation as the grid always showed it", () => {
        const simple = { formula: { name: "PRODUCT", args: [] } };

        expect(formatCellValue(2498, simple)).toBe("2498");
        expect(formatCellValue(617.5, simple)).toBe("617.5");
    });

    it("rounds a half away from zero by its written digits", () => {
        expect(formatCellValue(3.5 * 1.21)).toBe("4.24");
        expect(formatCellValue(1.005)).toBe("1.01");
        expect(formatCellValue(2.675)).toBe("2.68");
        expect(formatCellValue(1.255)).toBe("1.26");
        expect(formatCellValue(-4.235)).toBe("-4.24");
        expect(formatCellValue(-1.005, { decimals: 2 })).toBe("-1.01");
        expect(formatCellValue(1.005, { decimals: 2 })).toBe("1.01");
        expect(formatCellValue(0.5, { decimals: 0 })).toBe("1");
        expect(formatCellValue(-0.5, { decimals: 0 })).toBe("-1");
        expect(formatCellValue(-0.001)).toBe("0");
    });

    it("shows nothing for an empty value", () => {
        expect(formatCellValue("").trim()).toBe("");
        expect(formatCellValue(null).trim()).toBe("");
    });
});

describe("a field slot left empty", () => {
    const header = calc({ name: "SUM", args: fields("") });

    it("counts as no field, so the value is typed in", () => {
        expect(isComputedCalculations(header)).toBe(false);
    });

    it("reads the stored value", () => {
        expect(calculateRowValueForRow(header, { total: "7" })).toBe(7);
    });
});

describe("columnTotal of an Advanced calculation", () => {
    const vat = {
        name: "gross",
        header_usage: "calculations",
        formula: { type: "expression", source: "[net] * [vat]" },
    };
    const headers = [{ name: "net" }, { name: "vat" }, vat];

    it("works 3.50 × 1.21 out as 4.24 and adds the rows as they are shown", () => {
        expect(evaluateFormulaForRow(vat, { net: 3.5, vat: 1.21 }, headers)).toBeCloseTo(4.235, 10);
        expect(
            formatCellValue(evaluateFormulaForRow(vat, { net: 3.5, vat: 1.21 }, headers), vat),
        ).toBe("4.24");

        const rows = [
            { net: 3.5, vat: 1.21 },
            { net: 3.5, vat: 1.21 },
            { net: 0.07, vat: 0.21 },
        ];

        // 4.24 + 4.24 + 0.01 as shown, where the raw results add to 8.4847.
        expect(columnTotal(vat, rows, headers)).toBeCloseTo(8.49, 10);
        expect(formatCellValue(columnTotal(vat, rows, headers), vat)).toBe("8.49");
    });

    it("gives a date result no total, even when a row with an empty date gives a number", () => {
        const invoiceDate = { name: "inv", header_usage: "date" };
        const days = { name: "days", header_usage: "number" };
        const due = {
            name: "due",
            header_usage: "calculations",
            formula: { type: "expression", source: "[inv] + [days]" },
        };
        const dateHeaders = [invoiceDate, days, due];
        const rows = [
            { inv: "", days: "30" },
            { inv: "2026-11-30", days: "30" },
        ];

        expect(columnTotal(due, rows, dateHeaders)).toBe("");
    });
    it("gives a date result no total when no row has a date", () => {
        const invoiceDate = { name: "inv", header_usage: "date" };
        const days = { name: "days", header_usage: "number" };
        const due = {
            name: "due",
            header_usage: "calculations",
            formula: { type: "expression", source: "[inv] + [days]" },
        };
        const rows = [
            { inv: "", days: "30" },
            { inv: "", days: "5" },
        ];

        expect(columnTotal(due, rows, [invoiceDate, days, due])).toBe("");
    });

    it("still totals the days between two dates", () => {
        const inv = { name: "inv", header_usage: "date" };
        const dueDate = { name: "dd", header_usage: "date" };
        const gap = {
            name: "gap",
            header_usage: "calculations",
            formula: { type: "expression", source: "[dd] - [inv]" },
        };
        const rows = [
            { inv: "2026-11-01", dd: "2026-11-11" },
            { inv: "2026-11-01", dd: "2026-11-06" },
        ];

        expect(columnTotal(gap, rows, [inv, dueDate, gap])).toBe(15);
    });
});

describe("columnTotal", () => {
    const rows = [
        { a: 1, b: 2, total: "4" },
        { a: 3, b: 4, total: "6" },
        { a: "", b: "x", total: "" },
    ];

    it("adds a SUM over fields across the rows", () => {
        expect(columnTotal(calc({ name: "SUM", args: fields("a", "b") }), rows)).toBe(10);
    });

    it("averages each row's AVERAGE, counting a row with no numbers as 0", () => {
        expect(columnTotal(calc({ name: "AVERAGE", args: fields("a", "b") }), rows)).toBeCloseTo(
            5 / 3,
        );
    });

    it("takes the smallest of a MIN over fields, skipping a row with no numbers", () => {
        expect(columnTotal(calc({ name: "MIN", args: fields("a", "b") }), rows)).toBe(1);
    });

    it("adds each row's PRODUCT across the rows, not multiplies them", () => {
        expect(columnTotal(calc({ name: "PRODUCT", args: fields("a", "b") }), rows)).toBe(14);
    });

    it("adds the typed values of a PRODUCT over no fields", () => {
        expect(columnTotal(calc({ name: "PRODUCT", args: [] }), rows)).toBe(10);
    });

    it("adds a ROUND column's rows in their order, as before Advanced calculations", () => {
        const round = calc({ name: "ROUND", args: [fieldArg("v"), constArg(1)] });
        const values = [0.1, 2.5, 0, 4, 3.3, -1.2, 10];

        expect(
            columnTotal(
                round,
                values.map((v) => ({ v })),
            ),
        ).toBe(values.reduce((a, b) => a + b, 0));
    });

    it("combines the typed values of an aggregate over no fields", () => {
        expect(columnTotal(calc({ name: "MAX", args: [] }), rows)).toBe(6);
    });

    it("adds the row results as they are shown", () => {
        const vat = calc({
            name: "PRODUCT",
            args: [...fields("net"), { type: "const", value: "0.21" }],
        });
        const nets = [{ net: "0.07" }, { net: "0.07" }, { net: "0.07" }];

        expect(formatCellValue(calculateRowValueForRow(vat, nets[0]))).toBe("0.01");
        expect(formatCellValue(columnTotal(vat, nets))).toBe("0.03");
    });

    it("adds the row results to the decimals the column names", () => {
        const whole = calc({ name: "PRODUCT", args: fields("a", "b") }, { decimals: 0 });
        const halves = [
            { a: 0.5, b: 1 },
            { a: 0.5, b: 1 },
        ];

        expect(columnTotal(whole, halves)).toBe(2);
    });

    it("adds a PRODUCT row with an unanswered field as the product of the rest", () => {
        const total = calc({ name: "PRODUCT", args: fields("qty", "price") });

        expect(
            columnTotal(total, [
                { qty: 2, price: "3" },
                { qty: 1, price: "" },
            ]),
        ).toBe(7);
        expect(columnTotal(total, [{ qty: "", price: "" }])).toBe("");
    });

    it("gives a DIVIDE column no total, as a ratio does not add up", () => {
        const ratio = calc({ name: "DIVIDE", args: fields("a", "b") });

        expect(calculateRowValueForRow(ratio, { a: 6, b: 4 })).toBe(1.5);
        expect(columnTotal(ratio, rows)).toBe("");
    });

    it("is empty for a column that is not a calculation, or without rows", () => {
        expect(columnTotal({ name: "a", header_usage: "number" }, rows)).toBe("");
        expect(columnTotal(calc({ name: "SUM", args: [] }), null)).toBe("");
    });

    it("is empty for a decimal column, whatever its values", () => {
        const price = { name: "price", header_usage: "decimal" };

        expect(columnTotal(price, [{ price: "3.50" }, { price: "0.10" }])).toBe("");
        expect(columnTotal(price, [{ price: "" }, {}])).toBe("");
    });
});

describe("amountColumns", () => {
    const headers = [
        { name: "qty", header_usage: "number" },
        { name: "price", header_usage: "decimal" },
        calc({ name: "PRODUCT", args: fields("qty", "price") }, { name: "net" }),
        calc({ name: "SUM", args: fields("qty") }, { name: "count" }),
        calc({ name: "ABS", args: fields("price") }, { name: "size" }),
        calc(
            { name: "ROUND", args: [...fields("price"), { type: "value", value: "0" }] },
            {
                name: "whole",
            },
        ),
        calc({ name: "MAX", args: [] }, { name: "typed" }),
    ];

    it("names the amount calculations that read a decimal field", () => {
        expect([...amountColumns(headers)]).toEqual(["net", "size"]);
    });

    it("names a subtraction or division that reads a decimal field", () => {
        const both = [
            { name: "price", header_usage: "decimal" },
            calc({ name: "SUBTRACT", args: fields("price", "price") }, { name: "left" }),
            calc({ name: "DIVIDE", args: fields("price", "price") }, { name: "share" }),
        ];

        expect([...amountColumns(both)]).toEqual(["left", "share"]);
    });

    it("names a tax amount that reads a decimal field", () => {
        const rate = { type: "value", value: "21" };
        const taxed = [
            ...headers,
            calc({ name: "TAX_TOTAL", args: [...fields("qty", "price"), rate] }, { name: "gross" }),
            calc({ name: "TAX_AMOUNT", args: [...fields("qty", "price"), rate] }, { name: "vat" }),
        ];

        expect([...amountColumns(taxed)]).toEqual(["net", "size", "gross", "vat"]);
    });

    it("names none without a decimal field", () => {
        expect(amountColumns(headers.filter((h) => h.name !== "price")).size).toBe(0);
    });
});

describe("evaluateFormulaForRow — math functions", () => {
    it("ROUNDUP/ROUNDDOWN/ABS/POWER", () => {
        expect(evaluateFormulaForRow(header("ROUNDUP", [constArg(2.21), constArg(1)]), {})).toBe(
            2.3,
        );
        expect(evaluateFormulaForRow(header("ROUNDDOWN", [constArg(2.29), constArg(1)]), {})).toBe(
            2.2,
        );
        expect(evaluateFormulaForRow(header("ABS", [constArg(-5)]), {})).toBe(5);
        expect(evaluateFormulaForRow(header("POWER", [constArg(2), constArg(3)]), {})).toBe(8);
    });

    it("ROUND/ROUNDUP/ROUNDDOWN/ABS/POWER are empty for non-numeric input", () => {
        expect(evaluateFormulaForRow(header("ROUND", [constArg("abc"), constArg(1)]), {})).toBe("");
        expect(evaluateFormulaForRow(header("ABS", [constArg("abc")]), {})).toBe("");
        expect(evaluateFormulaForRow(header("POWER", [constArg("abc"), constArg(2)]), {})).toBe("");
    });

    it("TAX_TOTAL/TAX_AMOUNT compute invoice-style tax math (qty, price, taxRate%)", () => {
        expect(
            evaluateFormulaForRow(
                header("TAX_TOTAL", [constArg(2), constArg(10), constArg(21)]),
                {},
            ),
        ).toBe(24.2);
        expect(
            evaluateFormulaForRow(
                header("TAX_AMOUNT", [constArg(2), constArg(10), constArg(21)]),
                {},
            ),
        ).toBe(4.2);
    });

    it("TAX_TOTAL/TAX_AMOUNT round their cents by the written digits: 3.50 at 21% is 4.24", () => {
        expect(
            evaluateFormulaForRow(
                header("TAX_TOTAL", [constArg(1), constArg(3.5), constArg(21)]),
                {},
            ),
        ).toBe(4.24);
        expect(
            evaluateFormulaForRow(
                header("TAX_AMOUNT", [constArg(1), constArg(3.5), constArg(21)]),
                {},
            ),
        ).toBe(0.74);
    });

    it("TAX_TOTAL/TAX_AMOUNT are empty for non-numeric input, like ROUND/ABS/POWER", () => {
        expect(
            evaluateFormulaForRow(
                header("TAX_TOTAL", [constArg("not-a-number"), constArg(10), constArg(21)]),
                {},
            ),
        ).toBe("");
        expect(evaluateFormulaForRow(header("TAX_AMOUNT", [constArg(2), constArg(10)]), {})).toBe(
            "",
        ); // missing taxRate arg
    });
});

describe("evaluateFormulaForRow — IF/AND/OR/NOT read raw JS truthiness, not parsed booleans", () => {
    it("a field value of 0 is falsy", () => {
        expect(
            evaluateFormulaForRow(
                header("IF", [fieldArg("flag"), constArg("yes"), constArg("no")]),
                {
                    flag: 0,
                },
            ),
        ).toBe("no");
        expect(evaluateFormulaForRow(header("NOT", [fieldArg("flag")]), { flag: 0 })).toBe(true);
    });

    it('a typed constant "0" is a non-empty string, so it is truthy — a real gotcha for anyone expecting numeric semantics', () => {
        expect(
            evaluateFormulaForRow(
                header("IF", [constArg("0"), constArg("yes"), constArg("no")]),
                {},
            ),
        ).toBe("yes");
        expect(evaluateFormulaForRow(header("NOT", [constArg("0")]), {})).toBe(false);
    });

    it("AND/OR short-circuit on real falsy values only (empty string, 0, null)", () => {
        expect(evaluateFormulaForRow(header("AND", [constArg("x"), constArg("")]), {})).toBe(false);
        expect(evaluateFormulaForRow(header("OR", [constArg(""), constArg("y")]), {})).toBe(true);
    });
});

describe("evaluateFormulaForRow — string functions", () => {
    it("CONCATENATE/LEFT/RIGHT/MID/LEN/TRIM/UPPER/LOWER", () => {
        expect(
            evaluateFormulaForRow(header("CONCATENATE", [constArg("foo"), constArg("bar")]), {}),
        ).toBe("foobar");
        expect(evaluateFormulaForRow(header("LEFT", [constArg("hello"), constArg(3)]), {})).toBe(
            "hel",
        );
        expect(evaluateFormulaForRow(header("RIGHT", [constArg("hello"), constArg(3)]), {})).toBe(
            "llo",
        );
        expect(
            evaluateFormulaForRow(header("MID", [constArg("hello"), constArg(2), constArg(3)]), {}),
        ).toBe("ell");
        expect(evaluateFormulaForRow(header("LEN", [constArg("hello")]), {})).toBe(5);
        expect(evaluateFormulaForRow(header("TRIM", [constArg("  a   b  ")]), {})).toBe("a b");
        expect(evaluateFormulaForRow(header("UPPER", [constArg("abc")]), {})).toBe("ABC");
        expect(evaluateFormulaForRow(header("LOWER", [constArg("ABC")]), {})).toBe("abc");
    });
});

describe("evaluateFormulaForRow — date functions", () => {
    it("DATE/YEAR/MONTH/DAY", () => {
        const d = evaluateFormulaForRow(
            header("DATE", [constArg(2026), constArg(3), constArg(15)]),
            {},
        );

        expect(d).toBeInstanceOf(Date);
        expect(d.getFullYear()).toBe(2026);
        expect(d.getMonth()).toBe(2);
        expect(d.getDate()).toBe(15);

        expect(evaluateFormulaForRow(header("YEAR", [constArg("2026-03-15")]), {})).toBe(2026);
        expect(evaluateFormulaForRow(header("MONTH", [constArg("2026-03-15")]), {})).toBe(3);
        expect(evaluateFormulaForRow(header("DAY", [constArg("2026-03-15")]), {})).toBe(15);
    });

    it("DATEDIF computes whole days/months/years between two dates", () => {
        const args = (unit) => [fieldArg("start"), fieldArg("end"), constArg(unit)];
        const row = { start: "2026-01-01", end: "2026-03-15" };

        expect(evaluateFormulaForRow(header("DATEDIF", args("D")), row)).toBe(73);
        expect(evaluateFormulaForRow(header("DATEDIF", args("M")), row)).toBe(2);
        expect(evaluateFormulaForRow(header("DATEDIF", args("Y")), row)).toBe(0);
    });

    it("DATEDIF handles a month/year boundary crossing", () => {
        const args = (unit) => [fieldArg("start"), fieldArg("end"), constArg(unit)];
        const row = { start: "2025-12-20", end: "2026-01-05" };

        expect(evaluateFormulaForRow(header("DATEDIF", args("D")), row)).toBe(16);
        expect(evaluateFormulaForRow(header("DATEDIF", args("M")), row)).toBe(0);
        expect(evaluateFormulaForRow(header("DATEDIF", args("Y")), row)).toBe(0);
    });

    describe("DATEDIF in days in Riga, which moves its clocks on 29 March and 25 October", () => {
        const days = (start, end) =>
            evaluateFormulaForRow(
                header("DATEDIF", [fieldArg("start"), fieldArg("end"), constArg("D")]),
                { start, end },
            );

        beforeAll(() => {
            vi.stubEnv("TZ", "Europe/Riga");
        });

        afterAll(() => {
            vi.unstubAllEnvs();
        });

        it("counts the day summer time starts as a whole day", () => {
            expect(days("2026-03-01", "2026-04-01")).toBe(31);
            expect(days("2026-03-28", "2026-03-30")).toBe(2);
            expect(days("2026-04-01", "2026-03-01")).toBe(-31);
        });

        it("counts the day summer time ends as a whole day", () => {
            expect(days("2026-10-01", "2026-11-01")).toBe(31);
            expect(days("2026-10-24", "2026-10-26")).toBe(2);
            expect(days("2026-11-01", "2026-10-01")).toBe(-31);
            expect(days("2026-10-25T01:30", "2026-10-26T01:30")).toBe(1);
        });
    });

    it("WEEKDAY supports both numbering types", () => {
        const jsDay = new Date(2026, 2, 15).getDay(); // 0=Sun..6=Sat

        expect(
            evaluateFormulaForRow(header("WEEKDAY", [constArg("2026-03-15"), constArg(1)]), {}),
        ).toBe(jsDay + 1); // type 1: Sun=1..Sat=7
        expect(
            evaluateFormulaForRow(header("WEEKDAY", [constArg("2026-03-15"), constArg(2)]), {}),
        ).toBe(jsDay === 0 ? 7 : jsDay); // type 2: Mon=1..Sun=7
    });

    it("TODAY returns midnight today; NOW returns the current moment", () => {
        const today = evaluateFormulaForRow(header("TODAY", []), {});

        expect(today).toBeInstanceOf(Date);
        expect(today.getHours()).toBe(0);
        expect(today.getMinutes()).toBe(0);

        expect(evaluateFormulaForRow(header("NOW", []), {})).toBeInstanceOf(Date);
    });
});

describe("evaluateFormulaForRow — no general expression parser", () => {
    it("falls back to an empty string for an unrecognized function name", () => {
        // Infix syntax belongs to Advanced mode only.
        expect(evaluateFormulaForRow(header("MULTIPLY", [constArg(2), constArg(3)]), {})).toBe("");
    });

    it("is empty when no formula, or no formula name, is configured", () => {
        expect(evaluateFormulaForRow({ formula: null }, {})).toBe("");
        expect(evaluateFormulaForRow({}, {})).toBe("");
        expect(evaluateFormulaForRow(header("", []), {})).toBe("");
    });
});

describe("roundDecimals", () => {
    it("rounds the classic float halves up", () => {
        expect(roundDecimals(4.235, 2)).toBe(4.24);
        expect(roundDecimals(3.5 * 1.21, 2)).toBe(4.24);
        expect(roundDecimals(1.005, 2)).toBe(1.01);
        expect(roundDecimals(2.675, 2)).toBe(2.68);
        expect(roundDecimals(1.255, 2)).toBe(1.26);
    });

    it("rounds a negative half away from zero, without a negative zero", () => {
        expect(roundDecimals(-4.235, 2)).toBe(-4.24);
        expect(roundDecimals(-0.5, 0)).toBe(-1);
        expect(Object.is(roundDecimals(-0.001, 2), 0)).toBe(true);
    });

    it("keeps a value already at its decimals and handles large or tiny ones", () => {
        expect(roundDecimals(4.24, 2)).toBe(4.24);
        expect(roundDecimals(1234567.89 * 1.21, 2)).toBe(1493827.15);
        expect(roundDecimals(1e21, 2)).toBe(1e21);
        expect(roundDecimals(1e-7, 2)).toBe(0);
    });
});

describe("formulaArgsFor", () => {
    const headers = [{ name: "c1" }, { header_name: "c2", name: "x" }];

    it("gives a variadic formula's field arguments their headers", () => {
        const spec = {
            args: [
                { type: "field", value: "c1" },
                { type: "constant", value: 3 },
                { type: "field", value: "gone" },
            ],
        };

        expect(formulaArgsFor({ arity: "variadic" }, spec, headers)).toEqual([headers[0], 3, null]);
    });

    it("reads a fixed formula's field arguments from its catalog entry", () => {
        const formula = { args: [{ kind: "field" }, { kind: "number" }] };
        const spec = { args: [{ value: "c2" }, { value: undefined }] };

        expect(formulaArgsFor(formula, spec, headers)).toEqual([headers[1], ""]);
    });
});

describe("fieldRefLabel / resolveFieldRef", () => {
    const price = { name: "price", display_name: "Price" };
    const price2 = { name: "price_usd", display_name: "Price" };
    const qty = { name: "qty", display_name: "Qty" };

    it("uses the plain display label when it's unique", () => {
        expect(fieldRefLabel(qty, [qty, price])).toBe("Qty");
    });

    it("disambiguates with the internal name when two fields share a label", () => {
        expect(fieldRefLabel(price, [price, price2, qty])).toBe("Price (price)");
        expect(fieldRefLabel(price2, [price, price2, qty])).toBe("Price (price_usd)");
    });

    it("resolves a plain label back to its header when unique", () => {
        expect(resolveFieldRef("Qty", [qty, price])).toBe(qty);
    });

    it("resolves a disambiguated 'Label (internal)' reference by internal name", () => {
        expect(resolveFieldRef("Price (price_usd)", [price, price2, qty])).toBe(price2);
    });

    it("returns null for an ambiguous label with no disambiguation", () => {
        expect(resolveFieldRef("Price", [price, price2, qty])).toBe(null);
    });

    it("returns null for a reference that matches nothing", () => {
        expect(resolveFieldRef("Nope", [qty, price])).toBe(null);
    });

    it("resolves a label before an internal name, as the editor shows labels", () => {
        const renamed = { name: "Qty", display_name: "Amount" };

        expect(resolveFieldRef("price_usd", [price, price2, qty])).toBe(price2);
        expect(resolveFieldRef("Qty", [qty, renamed])).toBe(qty);
    });

    it("resolves the label of a form or app field", () => {
        const field = { header_name: "qty", label: "Quantity" };

        expect(resolveFieldRef("Quantity", [field])).toBe(field);
    });
});

describe("evaluateFormulaForRow — Advanced (expression) formulas", () => {
    const qty = { name: "qty", display_name: "Qty" };
    const price = { name: "price", display_name: "Price" };

    it("evaluates an expression formula against the row via field ids", () => {
        const header = { formula: { type: "expression", source: "[qty] * [price]" } };

        expect(evaluateFormulaForRow(header, { qty: 3, price: 2.5 }, [qty, price])).toBe(7.5);
    });

    it("keeps working after a field it reads is renamed", () => {
        const renamed = { name: "qty", display_name: "Amount" };
        const header = { formula: { type: "expression", source: "[qty] * 2" } };

        expect(evaluateFormulaForRow(header, { qty: 4 }, [renamed])).toBe(8);
    });

    it("reads the right field when two fields share a label", () => {
        const price2 = { name: "price_usd", display_name: "Price" };
        const header = { formula: { type: "expression", source: "[price_usd] * [qty]" } };
        const row = { price: 100, price_usd: 3, qty: 2 };

        expect(evaluateFormulaForRow(header, row, [price, price2, qty])).toBe(6);
    });

    it("does not read a field by its label", () => {
        const header = { formula: { type: "expression", source: "[Qty] * 2" } };

        expect(evaluateFormulaForRow(header, { qty: 3 }, [qty])).toBe("");
    });

    it("returns an empty string when the expression fails to resolve or parse", () => {
        const header = { formula: { type: "expression", source: "[Nope] * 2" } };

        expect(evaluateFormulaForRow(header, {}, [])).toBe("");
    });

    it("shows an error value, TRUE/FALSE and a blank as a spreadsheet does", () => {
        const show = (source, row) =>
            evaluateFormulaForRow({ formula: { type: "expression", source } }, row, [qty]);

        expect(show("[qty] / 0", { qty: 3 })).toBe("#DIV/0!");
        expect(show("[qty] > 2", { qty: 3 })).toBe("TRUE");
        expect(show("[qty]", { qty: "" })).toBe("");
    });

    it("reads a select field's option by its name", () => {
        const category = { name: "category", display_name: "Category", single_select: true };
        const header = {
            formula: { type: "expression", source: '[notes] & " / " & [category]' },
        };
        const row = { notes: "n1", category: { id: "b3b59144", name: "Urgent", color: "red" } };

        expect(evaluateFormulaForRow(header, row, [category, { name: "notes" }])).toBe(
            "n1 / Urgent",
        );
    });

    it("columnTotal skips rows whose expression gives an error", () => {
        const header = {
            header_usage: "calculations",
            formula: { type: "expression", source: "6 / [qty]" },
        };
        const rows = [{ qty: 1 }, { qty: 0 }, { qty: "2" }];

        expect(columnTotal(header, rows, [qty])).toBe(9);
    });

    it("returns an empty string for an expression formula with no source", () => {
        const header = { formula: { type: "expression", source: "" } };

        expect(evaluateFormulaForRow(header, {}, [])).toBe("");
    });

    it("calculateRowValueForRow computes an expression formula on a calculations field", () => {
        const header = {
            header_usage: "calculations",
            formula: { type: "expression", source: "[qty] * [price]" },
        };

        expect(calculateRowValueForRow(header, { qty: 2, price: 5 }, [qty, price])).toBe(10);
    });

    it("columnTotal sums an expression formula's per-row values", () => {
        const header = {
            header_usage: "calculations",
            formula: { type: "expression", source: "[qty] * 2" },
        };
        const rows = [{ qty: 1 }, { qty: 2 }, { qty: 3 }];

        expect(columnTotal(header, rows, [qty])).toBe(12);
    });
});

describe("expressionWithIds / expressionWithLabels", () => {
    const price = { name: "price", display_name: "Price" };
    const price2 = { name: "price_usd", display_name: "Price" };
    const qty = { name: "qty", display_name: "Qty" };
    const headers = [price, price2, qty];

    it("saves the labels a person typed as field ids", () => {
        expect(expressionWithIds("[Qty] * [Price (price_usd)]", headers)).toBe(
            "[qty] * [price_usd]",
        );
    });

    it("shows saved field ids as labels, told apart where two are the same", () => {
        expect(expressionWithLabels("[qty] * [price_usd] + [price]", headers)).toBe(
            "[Qty] * [Price (price_usd)] + [Price (price)]",
        );
    });

    it("shows a renamed field's new label", () => {
        const renamed = { name: "qty", display_name: "Amount" };

        expect(expressionWithLabels("[qty] * 2", [renamed])).toBe("[Amount] * 2");
        expect(expressionWithIds("[Amount] * 2", [renamed])).toBe("[qty] * 2");
    });

    it("leaves a reference it cannot place as it is", () => {
        expect(expressionWithIds("[Nope] + [Price]", headers)).toBe("[Nope] + [Price]");
        expect(expressionWithLabels("[gone] * 2", headers)).toBe("[gone] * 2");
    });

    it("leaves text in quotes alone", () => {
        expect(expressionWithIds("IF([Qty] > 1, \"[Qty]\", '[Qty]')", headers)).toBe(
            "IF([qty] > 1, \"[Qty]\", '[Qty]')",
        );
    });

    it("keeps the id of a field whose label the syntax cannot hold", () => {
        const odd = { name: "odd", display_name: "a]b" };

        expect(expressionWithLabels("[odd] * 2", [odd])).toBe("[odd] * 2");
        expect(expressionWithIds("[odd] * 2", [odd])).toBe("[odd] * 2");
    });
});

describe("a rollup column", () => {
    const rollupHeader = {
        header_name: "billed",
        header_usage: "calculations",
        formula: { type: "rollup", name: "ROLLUP", args: [] },
    };

    it("shows the value the server worked out and is not edited in the grid", () => {
        expect(calculateRowValueForRow(rollupHeader, { billed: "14.5" })).toBe("14.5");
        expect(isComputedCalculations(rollupHeader)).toBe(true);
    });

    it("shows the value when the saved formula has no name", () => {
        const unnamed = { ...rollupHeader, formula: { type: "rollup", args: [] } };

        expect(calculateRowValueForRow(unnamed, { billed: "14.5" })).toBe("14.5");
    });

    it("shows a numeric rollup with two decimals, like other calculations", () => {
        const rollupOf = (op) => ({
            ...rollupHeader,
            formula: {
                type: "rollup",
                name: "ROLLUP",
                args: [
                    { type: "table", value: "t" },
                    { type: "link", value: "l" },
                    { type: "source", value: "s" },
                    { type: "op", value: op },
                ],
            },
        });

        for (const op of ["SUM", "AVERAGE", "MIN", "MAX"]) {
            expect(formatCellValue("1512.5", rollupOf(op))).toBe("1512.50");
            expect(formatCellValue("1377", rollupOf(op))).toBe("1377.00");
        }

        expect(formatCellValue("3", rollupOf("COUNT"))).toBe("3");
        expect(formatCellValue("a, b", rollupOf("JOIN"))).toBe("a, b");
    });

    it("shows a rollup total the server sends as a number with two decimals", () => {
        const rollupOf = (op) => ({
            ...rollupHeader,
            formula: {
                type: "rollup",
                name: "ROLLUP",
                args: [
                    { type: "table", value: "t" },
                    { type: "link", value: "l" },
                    { type: "source", value: "s" },
                    { type: "op", value: op },
                ],
            },
        });

        expect(formatCellValue(73.2, rollupOf("SUM"))).toBe("73.20");
        expect(formatCellValue(23, rollupOf("MAX"))).toBe("23.00");
        expect(formatCellValue(3, rollupOf("COUNT"))).toBe("3");
    });

    it("leaves its total to the server", () => {
        expect(columnTotal(rollupHeader, [{ billed: "14.5" }, { billed: "3" }])).toBe("");
    });
});

// The server checks the same inputs and outputs in its Go tests (the vectors
// of TestSimpleSubtractDivide), so the browser and the server agree.
const SUBTRACT_DIVIDE_VECTORS = [
    ["SUBTRACT", [10, 3, 2], 5],
    ["SUBTRACT", [10], 10],
    ["SUBTRACT", ["10", "2.5"], 7.5],
    ["SUBTRACT", [10, "", 4], 6],
    ["SUBTRACT", ["", 10, 4], 6],
    ["SUBTRACT", ["", ""], ""],
    ["SUBTRACT", [], ""],
    ["DIVIDE", [20, 4, 5], 1],
    ["DIVIDE", [10, 4], 2.5],
    ["DIVIDE", [10], 10],
    ["DIVIDE", [10, 0], ""],
    ["DIVIDE", [10, 2, 0], ""],
    ["DIVIDE", [0, 5], 0],
    ["DIVIDE", [10, ""], ""],
    ["DIVIDE", ["", 5], ""],
    ["DIVIDE", [], ""],
];

describe("SUBTRACT and DIVIDE", () => {
    it.each(SUBTRACT_DIVIDE_VECTORS)("%s of %j is %j", (name, values, want) => {
        const names = values.map((_, i) => `f${i}`);
        const row = Object.fromEntries(values.map((v, i) => [`f${i}`, v]));

        expect(calculateRowValueForRow(calc({ name, args: fields(...names) }), row)).toBe(want);
    });

    it("subtracts typed constants too", () => {
        const args = ["9", "4"].map((value) => ({ type: "const", value }));

        expect(calculateRowValueForRow(calc({ name: "SUBTRACT", args }), {})).toBe(5);
    });

    it("is offered by the formula list with the fields picked in order", () => {
        const names = POPULAR_FORMULAS.filter((f) => f.fieldsOnly).map((f) => f.name);

        expect(names).toEqual(["SUBTRACT", "DIVIDE", "JOIN"]);
    });
});

describe("the four added Simple functions", () => {
    const named = (name) => POPULAR_FORMULAS.find((f) => f.name === name);

    it("brings the list to 24, in three groups", () => {
        expect(POPULAR_FORMULAS).toHaveLength(24);
        expect(new Set(POPULAR_FORMULAS.map((f) => f.group))).toEqual(
            new Set(["numbers", "dates", "text"]),
        );
        expect(POPULAR_FORMULAS.filter((f) => f.group === "text").map((f) => f.name)).toEqual([
            "JOIN",
        ]);
    });

    it("reads a select field in a join by its option name", () => {
        const row = { a: { id: "o1", name: "Urgent" }, b: "x" };
        const args = [{ type: "const", value: "-" }, fieldArg("a"), fieldArg("b")];

        expect(evaluateFormulaForRow(header("JOIN", args), row)).toBe("Urgent-x");
    });

    it("saves a join with its separator first, then the fields", () => {
        const join = named("JOIN");
        const spec = { name: "JOIN", args: [constArg(" | "), fieldArg("a"), fieldArg("b")] };
        const headers = [{ name: "a" }, { name: "b" }];

        expect(formulaArgsFor(join, spec, headers)).toEqual(headers);
    });

    it("does not total a join, even of numbers", () => {
        const total = calc({ name: "JOIN", args: [constArg(""), fieldArg("a"), fieldArg("b")] });

        expect(
            columnTotal(total, [
                { a: 1, b: 2 },
                { a: 3, b: 4 },
            ]),
        ).toBe("");
    });

    it("does not total a date moved, and counts the working days", () => {
        const moved = calc({ name: "WORKDAY", args: [fieldArg("a"), constArg(1)] });
        const counted = calc({ name: "NETWORKDAYS", args: [fieldArg("a"), fieldArg("b")] });
        const rows = [
            { a: "2026-03-09", b: "2026-03-13" },
            { a: "2026-03-09", b: "2026-03-10" },
        ];

        expect(columnTotal(moved, rows)).toBe("");
        expect(columnTotal(counted, rows)).toBe(7);
    });
});

describe("a calculation over a field the role hides", () => {
    const amount = calc({ type: "expression", source: "[qty] * [price]" }, { name: "amount" });
    const simple = calc({ name: "PRODUCT", args: fields("qty", "price") }, { name: "amount" });
    const doubled = calc({ type: "expression", source: "[amount] * 2" }, { name: "doubled" });
    const seen = [{ name: "qty" }, amount, doubled];
    const rows = [
        { qty: 2, amount: "20" },
        { qty: 3, amount: 33 },
    ];

    it("shows the value the server worked out with the hidden price", () => {
        expect(calculateRowValueForRow(amount, rows[0], seen)).toBe(20);
        expect(calculateRowValueForRow(simple, rows[1], seen)).toBe(33);
        expect(formatCellValue(calculateRowValueForRow(amount, rows[0], seen), amount)).toBe(
            "20.00",
        );
    });

    it("works out what reads that value in the browser", () => {
        expect(calculateRowValueForRow(doubled, rows[0], seen)).toBe(40);
    });

    it("totals the values the server worked out", () => {
        expect(columnTotal(amount, rows, seen)).toBe(53);
        expect(columnTotal(simple, rows, seen)).toBe(53);
    });

    it("still works it out when every field it reads is shown", () => {
        const all = [...seen, { name: "price" }];

        expect(calculateRowValueForRow(amount, { qty: 2, price: 5, amount: "20" }, all)).toBe(10);
    });
});

describe("stripQuotes", () => {
    it("drops one pair of matching outer quotes and leaves anything else as it is", () => {
        expect(stripQuotes('"a b"')).toBe("a b");
        expect(stripQuotes("'x'")).toBe("x");
        expect(stripQuotes('""')).toBe("");
        expect(stripQuotes("\"a'")).toBe("\"a'");
        expect(stripQuotes('"')).toBe('"');
        expect(stripQuotes("plain")).toBe("plain");
        expect(stripQuotes(5)).toBe(5);
        expect(stripQuotes(null)).toBe(null);
    });
});
