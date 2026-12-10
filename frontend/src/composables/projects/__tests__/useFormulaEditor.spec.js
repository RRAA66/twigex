// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { ref } from "vue";
import { POPULAR_FORMULAS } from "@/constants/formulasCatalog.js";
import { useFormulaEditor } from "../useFormulaEditor";

function setup(headers = []) {
    return useFormulaEditor(ref(headers));
}

describe("useFormulaEditor — Advanced mode", () => {
    it("defaults to simple mode", () => {
        const editor = setup();

        expect(editor.mode.value).toBe("simple");
    });

    it("payload returns an expression spec in advanced mode", () => {
        const editor = setup();

        editor.mode.value = "advanced";
        editor.expressionSource.value = "[Qty] * [Price]";

        expect(editor.payload()).toEqual({ type: "expression", source: "[Qty] * [Price]" });
    });

    it("payload returns null for a blank expression in advanced mode", () => {
        const editor = setup();

        editor.mode.value = "advanced";
        editor.expressionSource.value = "   ";

        expect(editor.payload()).toBe(null);
    });

    it("trims the expression source in the saved payload", () => {
        const editor = setup();

        editor.mode.value = "advanced";
        editor.expressionSource.value = "  [Qty] * 2  ";

        expect(editor.payload()).toEqual({ type: "expression", source: "[Qty] * 2" });
    });

    it("ignores chosenFormula while in advanced mode", () => {
        const editor = setup();

        editor.chosenFormula.value = { name: "SUM", args: [] };
        editor.mode.value = "advanced";
        editor.expressionSource.value = "1 + 1";

        expect(editor.payload()).toEqual({ type: "expression", source: "1 + 1" });
    });

    it("expressionValidation is ok for an empty expression", () => {
        const editor = setup();

        editor.mode.value = "advanced";
        expect(editor.expressionValidation.value.ok).toBe(true);
    });

    it("expressionValidation reports a syntax error", () => {
        const editor = setup();

        editor.mode.value = "advanced";
        editor.expressionSource.value = "[Qty] *";

        expect(editor.expressionValidation.value.ok).toBe(false);
    });

    it("expressionValidation reports a field the table does not have", () => {
        const editor = setup([{ name: "qty", display_name: "Qty", header_usage: "number" }]);

        editor.mode.value = "advanced";
        editor.expressionSource.value = "[Qty] * [qty] * [Price]";

        expect(editor.expressionValidation.value.error).toEqual({
            key: "projects.grid_view.formula_error.unknown_field",
            params: { name: "Price" },
        });
    });

    it("reset clears advanced-mode state back to simple", () => {
        const editor = setup();

        editor.mode.value = "advanced";
        editor.expressionSource.value = "1 + 1";
        editor.reset();

        expect(editor.mode.value).toBe("simple");
        expect(editor.expressionSource.value).toBe("");
    });

    it("payload still returns the simple-mode shape when mode is simple", () => {
        const editor = setup();

        editor.chosenFormula.value = { name: "ROUND", args: [{ kind: "const", type: "number" }] };
        editor.formulaArgs.value = [2];

        expect(editor.payload()).toEqual({
            name: "ROUND",
            args: [{ type: "const", value: "2" }],
        });
    });
});

describe("useFormulaEditor — field ids in advanced formulas", () => {
    const headers = () => [
        { name: "qty", display_name: "Qty", header_usage: "number" },
        { name: "price", display_name: "Price", header_usage: "number" },
        { name: "price_usd", display_name: "Price", header_usage: "number" },
    ];

    it("saves the labels typed as field ids", () => {
        const editor = setup(headers());

        editor.mode.value = "advanced";
        editor.expressionSource.value = "[Qty] * [Price (price_usd)]";

        expect(editor.payload()).toEqual({ type: "expression", source: "[qty] * [price_usd]" });
    });

    it("shows a saved formula with labels, told apart where two are the same", () => {
        const editor = setup(headers());

        editor.loadExpression("[qty] * [price_usd]");

        expect(editor.expressionSource.value).toBe("[Qty] * [Price (price_usd)]");
        expect(editor.expressionValidation.value.ok).toBe(true);
    });

    it("shows a renamed field's new label and saves the same id", () => {
        const editor = setup([{ name: "qty", display_name: "Amount", header_usage: "number" }]);

        editor.mode.value = "advanced";
        editor.loadExpression("[qty] * 2");

        expect(editor.expressionSource.value).toBe("[Amount] * 2");
        expect(editor.payload()).toEqual({ type: "expression", source: "[qty] * 2" });
    });
});

describe("useFormulaEditor — exampleExpression", () => {
    it("falls back to a generic example when the table has no numeric fields", () => {
        const editor = setup([{ name: "notes", header_usage: "text" }]);

        expect(editor.exampleExpression.value).toBe("([Price] - [Discount]) * [Qty]");
    });

    it("builds a single-field example when the table has one numeric field", () => {
        const editor = setup([{ name: "price", display_name: "Price", header_usage: "number" }]);

        expect(editor.exampleExpression.value).toBe("[Price] * 1.2");
    });

    it("combines two of the table's numeric fields into the example", () => {
        const editor = setup([
            { name: "qty", display_name: "Qty", header_usage: "number" },
            { name: "price", display_name: "Price", header_usage: "decimal" },
        ]);

        // numberFields sorts by (remembered) usage then display-name, so with
        // no usage history yet it's alphabetical: Price before Qty.
        expect(editor.exampleExpression.value).toBe("[Price] * [Qty]");
    });

    it("disambiguates the example when two numeric fields share a display label", () => {
        const editor = setup([
            { name: "price", display_name: "Price", header_usage: "number" },
            { name: "price_usd", display_name: "Price", header_usage: "number" },
        ]);

        expect(editor.exampleExpression.value).toBe("[Price (price)] * [Price (price_usd)]");
    });
});

describe("useFormulaEditor — Linked rows mode", () => {
    it("saves a rollup that names its table, link, field and calculation", () => {
        const editor = setup();

        editor.mode.value = "rollup";
        editor.rollup.value = {
            table_id: "t-i",
            link_field: "customer",
            field: "total",
            op: "SUM",
        };

        expect(editor.payload()).toEqual({
            type: "rollup",
            name: "ROLLUP",
            args: [
                { type: "table", value: "t-i" },
                { type: "link", value: "customer" },
                { type: "source", value: "total" },
                { type: "op", value: "SUM" },
            ],
        });
    });

    it("needs no field to count, but needs one to sum, and loads what it saved", () => {
        const editor = setup();

        editor.mode.value = "rollup";
        editor.rollup.value = { table_id: "t-i", link_field: "customer", field: "", op: "SUM" };
        expect(editor.payload()).toBeNull();

        editor.rollup.value.op = "COUNT";
        expect(editor.payload().args.map((a) => a.type)).toEqual(["table", "link", "op"]);

        editor.loadRollup(editor.payload());
        expect(editor.rollup.value).toEqual({
            table_id: "t-i",
            link_field: "customer",
            field: "",
            op: "COUNT",
        });
    });
});

describe("useFormulaEditor — the added Simple functions", () => {
    const fields = [
        { name: "a", header_usage: "text" },
        { name: "b", header_usage: "text" },
        { name: "start", header_usage: "date" },
    ];
    const named = (name) => POPULAR_FORMULAS.find((f) => f.name === name);

    it("saves a join with its separator first and its fields in the order picked", () => {
        const editor = setup(fields);

        editor.chosenFormula.value = named("JOIN");
        editor.formulaArgs.value = [fields[1], fields[0]];
        editor.joinSeparator.value = " | ";

        expect(editor.payload()).toEqual({
            name: "JOIN",
            args: [
                { type: "const", value: " | " },
                { type: "field", value: "b" },
                { type: "field", value: "a" },
            ],
        });
    });

    it("joins with a comma until another separator is typed", () => {
        const editor = setup(fields);

        editor.chosenFormula.value = named("JOIN");
        editor.formulaArgs.value = [fields[0], fields[1]];

        expect(editor.payload().args[0]).toEqual({ type: "const", value: ", " });
    });

    it("saves DATEADD with days when no unit is chosen", () => {
        const editor = setup(fields);

        editor.chosenFormula.value = named("DATEADD");
        editor.formulaArgs.value = [fields[2], -3];

        expect(editor.payload().args).toEqual([
            { type: "field", value: "start" },
            { type: "const", value: "-3" },
            { type: "const", value: "days" },
        ]);
    });

    it("puts the separator back after a reset", () => {
        const editor = setup(fields);

        editor.joinSeparator.value = "-";
        editor.reset();

        expect(editor.joinSeparator.value).toBe(", ");
    });
});
