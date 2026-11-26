// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import {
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
} from "../formulas";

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

    it("leaves a Simple calculation as the grid always showed it", () => {
        const simple = { formula: { name: "PRODUCT", args: [] } };

        expect(formatCellValue(2498, simple)).toBe("2498");
        expect(formatCellValue(617.5, simple)).toBe("617.5");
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

    it("is empty for a column that is not a calculation, or without rows", () => {
        expect(columnTotal({ name: "a", header_usage: "number" }, rows)).toBe("");
        expect(columnTotal(calc({ name: "SUM", args: [] }), null)).toBe("");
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

    it("DATEDIF in days keeps its old result across the start of summer time", () => {
        const args = [fieldArg("start"), fieldArg("end"), constArg("D")];
        const row = { start: "2026-03-01", end: "2026-04-01" };
        const old = Math.floor((new Date(2026, 3, 1) - new Date(2026, 2, 1)) / 86400000);

        expect(evaluateFormulaForRow(header("DATEDIF", args), row)).toBe(old);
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
