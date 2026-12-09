// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { evaluateExpression, isFormulaError, validateExpression } from "../expressionParser";

function evalOk(source, fields = {}) {
    const result = evaluateExpression(source, (name) => fields[name]);

    if (!result.ok) throw new Error(`expected ok, got error: ${result.error}`);

    return result.value;
}

describe("evaluateExpression — arithmetic", () => {
    it("adds, subtracts, multiplies, divides", () => {
        expect(evalOk("2 + 3")).toBe(5);
        expect(evalOk("5 - 2")).toBe(3);
        expect(evalOk("4 * 3")).toBe(12);
        expect(evalOk("10 / 4")).toBe(2.5);
        expect(evalOk("10 % 3")).toBe(1);
    });

    it("respects standard operator precedence", () => {
        expect(evalOk("2 + 3 * 4")).toBe(14);
        expect(evalOk("(2 + 3) * 4")).toBe(20);
        expect(evalOk("2 * 3 + 4 * 5")).toBe(26);
    });

    it("is left-associative for same-precedence operators", () => {
        expect(evalOk("10 - 3 - 2")).toBe(5);
        expect(evalOk("20 / 2 / 5")).toBe(2);
    });

    it("handles unary minus", () => {
        expect(evalOk("-5 + 10")).toBe(5);
        expect(evalOk("3 * -2")).toBe(-6);
    });

    it("handles nested parentheses", () => {
        expect(evalOk("((2 + 3) * (4 - 1))")).toBe(15);
    });
});

describe("evaluateExpression — field references", () => {
    it("resolves [Field Name] against the row", () => {
        expect(evalOk("[Qty] * [Price]", { Qty: 3, Price: 2.5 })).toBe(7.5);
    });

    it("the full invoice-style example from the plan", () => {
        const fields = { Price: 100, Discount: 10, Qty: 2, TaxRate: 20 };

        expect(evalOk("([Price] - [Discount]) * [Qty] * (1 + [TaxRate] / 100)", fields)).toBe(216);
    });

    it("coerces string field values to numbers for arithmetic", () => {
        expect(evalOk("[Qty] * 2", { Qty: "5" })).toBe(10);
    });
});

describe("evaluateExpression — comparisons and logic", () => {
    it("evaluates comparisons", () => {
        expect(evalOk("5 > 3")).toBe(true);
        expect(evalOk("5 < 3")).toBe(false);
        expect(evalOk("5 >= 5")).toBe(true);
        expect(evalOk("5 <= 4")).toBe(false);
        expect(evalOk("5 == 5")).toBe(true);
        expect(evalOk("5 != 5")).toBe(false);
    });

    it("evaluates && and ||", () => {
        expect(evalOk("1 == 1 && 2 == 2")).toBe(true);
        expect(evalOk("1 == 1 && 2 == 3")).toBe(false);
        expect(evalOk("1 == 2 || 2 == 2")).toBe(true);
    });

    it("negates with !", () => {
        expect(evalOk("!(5 > 3)")).toBe(false);
    });
});

describe("evaluateExpression — strings", () => {
    it("reads single- and double-quoted string literals", () => {
        expect(evalOk('"hello"')).toBe("hello");
        expect(evalOk("'hello'")).toBe("hello");
    });

    it("joins text with &, not +", () => {
        expect(evalOk('"foo" & "bar"')).toBe("foobar");
        expect(evalOk('"foo" + "bar"').code).toBe("#VALUE!");
    });
});

describe("evaluateExpression — built-in functions", () => {
    it("ROUND rounds to the given number of digits", () => {
        expect(evalOk("ROUND(3.14159, 2)")).toBe(3.14);
        expect(evalOk("ROUND(3.5)")).toBe(4);
    });

    it("ABS, MIN, MAX, POWER, SQRT", () => {
        expect(evalOk("ABS(-5)")).toBe(5);
        expect(evalOk("MIN(3, 1, 2)")).toBe(1);
        expect(evalOk("MAX(3, 1, 2)")).toBe(3);
        expect(evalOk("POWER(2, 3)")).toBe(8);
        expect(evalOk("SQRT(16)")).toBe(4);
    });

    it("IF branches on a truthy condition", () => {
        expect(evalOk("IF(5 > 3, 1, 0)")).toBe(1);
        expect(evalOk("IF(5 < 3, 1, 0)")).toBe(0);
    });

    it("functions compose with field references and arithmetic", () => {
        expect(evalOk("ROUND([Price] * 1.2, 2)", { Price: 10 })).toBe(12);
    });

    it("CONCAT, LEN, UPPER, LOWER", () => {
        expect(evalOk('CONCAT("a", "b", "c")')).toBe("abc");
        expect(evalOk('LEN("hello")')).toBe(5);
        expect(evalOk('UPPER("hi")')).toBe("HI");
        expect(evalOk('LOWER("HI")')).toBe("hi");
    });

    it("ROUNDUP rounds away from zero, ROUNDDOWN truncates", () => {
        expect(evalOk("ROUNDUP(3.141, 2)")).toBe(3.15);
        expect(evalOk("ROUNDDOWN(3.149, 2)")).toBe(3.14);
    });

    it("SUM, AVERAGE, PRODUCT are variadic", () => {
        expect(evalOk("SUM(1, 2, 3)")).toBe(6);
        expect(evalOk("AVERAGE(10, 20)")).toBe(15);
        expect(evalOk("PRODUCT(2, 3, 4)")).toBe(24);
        expect(evalOk("AVERAGE()").code).toBe("#DIV/0!");
    });

    it("AND, OR, NOT (function form, same as && || !)", () => {
        expect(evalOk("AND(1 == 1, 2 == 2)")).toBe(true);
        expect(evalOk("AND(1 == 1, 2 == 3)")).toBe(false);
        expect(evalOk("OR(1 == 2, 2 == 2)")).toBe(true);
        expect(evalOk("NOT(5 > 3)")).toBe(false);
    });

    it("CONCATENATE is an alias for CONCAT", () => {
        expect(evalOk('CONCATENATE("a", "b")')).toBe("ab");
    });

    it("TRIM collapses internal whitespace and trims the ends", () => {
        expect(evalOk('TRIM("  a   b  ")')).toBe("a b");
    });

    it("LEFT, RIGHT, MID are 1-indexed like formulas.js's Simple mode", () => {
        expect(evalOk('LEFT("hello", 3)')).toBe("hel");
        expect(evalOk('RIGHT("hello", 3)')).toBe("llo");
        expect(evalOk('MID("hello", 2, 3)')).toBe("ell");
    });

    it("TAX_TOTAL and TAX_AMOUNT match formulas.js's Simple-mode formulas", () => {
        expect(evalOk("TAX_TOTAL(2, 100, 20)")).toBe(240);
        expect(evalOk("TAX_AMOUNT(2, 100, 20)")).toBe(40);
    });
});

describe("evaluateExpression — date functions", () => {
    it("DATE/YEAR/MONTH/DAY", () => {
        const d = evalOk("DATE(2026, 3, 15)");

        expect(d).toBeInstanceOf(Date);
        expect(d.getFullYear()).toBe(2026);
        expect(d.getMonth()).toBe(2);
        expect(d.getDate()).toBe(15);

        expect(evalOk('YEAR("2026-03-15")')).toBe(2026);
        expect(evalOk('MONTH("2026-03-15")')).toBe(3);
        expect(evalOk('DAY("2026-03-15")')).toBe(15);
    });

    it("DATEDIF computes whole days/months/years between two dates", () => {
        const fields = { start: "2026-01-01", end: "2026-03-15" };

        expect(evalOk('DATEDIF([start], [end], "D")', fields)).toBe(73);
        expect(evalOk('DATEDIF([start], [end], "M")', fields)).toBe(2);
        expect(evalOk('DATEDIF([start], [end], "Y")', fields)).toBe(0);
    });

    it("DATEDIF handles a month/year boundary crossing", () => {
        const fields = { start: "2025-12-20", end: "2026-01-05" };

        expect(evalOk('DATEDIF([start], [end], "D")', fields)).toBe(16);
        expect(evalOk('DATEDIF([start], [end], "M")', fields)).toBe(0);
        expect(evalOk('DATEDIF([start], [end], "Y")', fields)).toBe(0);
    });

    describe("DATEDIF in days in Riga, which moves its clocks on 29 March and 25 October", () => {
        const days = (start, end) => evalOk('DATEDIF([start], [end], "D")', { start, end });

        beforeAll(() => {
            vi.stubEnv("TZ", "Europe/Riga");
        });

        afterAll(() => {
            vi.unstubAllEnvs();
        });

        it("counts the days summer time starts and ends as whole days", () => {
            expect(days("2026-03-01", "2026-04-01")).toBe(31);
            expect(days("2026-03-28", "2026-03-30")).toBe(2);
            expect(days("2026-10-01", "2026-11-01")).toBe(31);
            expect(days("2026-10-24", "2026-10-26")).toBe(2);
        });
    });

    it("WEEKDAY supports both numbering types", () => {
        const jsDay = new Date(2026, 2, 15).getDay(); // 0=Sun..6=Sat

        expect(evalOk('WEEKDAY("2026-03-15", 1)')).toBe(jsDay + 1); // type 1: Sun=1..Sat=7
        expect(evalOk('WEEKDAY("2026-03-15", 2)')).toBe(jsDay === 0 ? 7 : jsDay); // type 2: Mon=1..Sun=7
    });

    it("TODAY returns midnight today; NOW returns the current moment", () => {
        const today = evalOk("TODAY()");

        expect(today).toBeInstanceOf(Date);
        expect(today.getHours()).toBe(0);
        expect(today.getMinutes()).toBe(0);

        expect(evalOk("NOW()")).toBeInstanceOf(Date);
    });

    it("gives #VALUE! instead of throwing on an unparseable date", () => {
        expect(isFormulaError(evalOk('YEAR("not-a-date")'))).toBe(true);
        expect(evalOk('DATEDIF("not-a-date", "2026-01-01", "D")').code).toBe("#VALUE!");
    });
});

describe("evaluateExpression — errors", () => {
    it("reports an unknown function instead of throwing", () => {
        const result = evaluateExpression("NOPE(1)", () => undefined);

        expect(result.ok).toBe(false);
        expect(result.error).toEqual({
            key: "projects.grid_view.formula_error.unknown_function",
            params: { name: "NOPE" },
        });
    });

    it("reports a syntax error instead of throwing", () => {
        const result = evaluateExpression("2 +", () => undefined);

        expect(result.ok).toBe(false);
    });

    it("reports unmatched parentheses", () => {
        const result = evaluateExpression("(2 + 3", () => undefined);

        expect(result.ok).toBe(false);
    });

    it("reports a trailing garbage token", () => {
        const result = evaluateExpression("2 + 3 4", () => undefined);

        expect(result.ok).toBe(false);
    });
});

describe("validateExpression", () => {
    it("accepts a well-formed expression without needing row data", () => {
        expect(validateExpression("[Qty] * [Price]").ok).toBe(true);
    });

    it("rejects a malformed expression", () => {
        expect(validateExpression("[Qty] *").ok).toBe(false);
    });

    it("says a formula that stops mid-way ends too early", () => {
        for (const source of ["ROUND(1,", "[Qty] *"]) {
            expect(validateExpression(source).error).toEqual({
                key: "projects.grid_view.formula_error.unexpected_end",
                params: {},
            });
        }
    });

    it("names the problem as a translation key", () => {
        expect(validateExpression("2 # 3").error).toEqual({
            key: "projects.grid_view.formula_error.unexpected_character",
            params: { char: "#", position: 2 },
        });
        expect(validateExpression("(2 + 3").error).toEqual({
            key: "projects.grid_view.formula_error.expected",
            params: { expected: ")" },
        });
    });

    it("rejects a function it cannot evaluate", () => {
        expect(validateExpression("SUMM([Qty])").error).toEqual({
            key: "projects.grid_view.formula_error.unknown_function",
            params: { name: "SUMM" },
        });
    });

    it("rejects a field the table does not have", () => {
        const isField = (name) => name === "Qty";

        expect(validateExpression("[Qty] * 2", isField).ok).toBe(true);
        expect(validateExpression("[Qty] * [Price]", isField).error).toEqual({
            key: "projects.grid_view.formula_error.unknown_field",
            params: { name: "Price" },
        });
    });
});

describe("evaluateExpression — numbers and dates as Simple mode reads them", () => {
    it("reads a number out of text as formulas.js does", () => {
        expect(evalOk("[amount] * 2", { amount: "€12.50" })).toBe(25);
    });

    it("counts the days between two dates", () => {
        const fields = { start: "2026-01-01", end: "2026-03-15" };

        expect(evalOk("[end] - [start]", fields)).toBe(73);
        expect(evalOk("[end] > [start]", fields)).toBe(true);
    });

    it("moves a date by a number of days", () => {
        const due = evalOk("[start] + 7", { start: "2026-01-30" });

        expect(due).toBeInstanceOf(Date);
        expect([due.getFullYear(), due.getMonth(), due.getDate()]).toEqual([2026, 1, 6]);
        expect(evalOk("[start] - 1", { start: "2026-03-01" }).getDate()).toBe(28);
    });
});
