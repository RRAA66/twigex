// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { linkedTableId } from "../forms";
import {
    appFieldLabel,
    appFieldType,
    appFormField,
    applyLinkedFieldChange,
    computeAggregatedTotals,
    summedColumns,
    columnTotal,
    computeSectionTotals,
    formatAutoNumberPreview,
    isFieldVisible,
    recomputeSectionCalcFields,
    reduceAggregateValues,
    sectionLacksName,
    rowFields,
    storedNumber,
    syncCrossSectionAggregation,
    syncLineRollups,
    syncNameFill,
    tableColumnWidth,
    withCalcDecimals,
    withNameRequired,
    withNewRowStatuses,
    withoutServerFilledLinks,
} from "../appSectionSync";

describe("formatAutoNumberPreview", () => {
    it("pads the preview number to the configured width", () => {
        expect(formatAutoNumberPreview("INV-", 4)).toBe("INV-0001");
    });

    it("defaults padding to 4 and prefix to empty", () => {
        expect(formatAutoNumberPreview("", 0)).toBe("0001");
        expect(formatAutoNumberPreview(undefined, undefined)).toBe("0001");
    });
});

describe("storedNumber", () => {
    it("rounds as the database stores a decimal and a number", () => {
        expect(storedNumber("2.675", "decimal")).toBe("2.68");
        expect(storedNumber("-2.675", "decimal")).toBe("-2.68");
        expect(storedNumber("2.674", "decimal")).toBe("2.67");
        expect(storedNumber("2.5", "number")).toBe("3");
        expect(storedNumber("12", "decimal")).toBe("12.00");
        expect(storedNumber(".5", "number")).toBe("1");
    });

    it("leaves what is not a plain number as it is", () => {
        expect(storedNumber("abc", "decimal")).toBe("abc");
        expect(storedNumber("", "number")).toBe("");
        expect(storedNumber(null, "number")).toBe(null);
    });
});

describe("reduceAggregateValues", () => {
    it("SUM adds all values", () => {
        expect(reduceAggregateValues("SUM", [10, 5])).toBe(15);
    });
    it("AVERAGE divides the sum by the count", () => {
        expect(reduceAggregateValues("AVERAGE", [10, 5])).toBe(7.5);
    });
    it("MIN returns the smallest value", () => {
        expect(reduceAggregateValues("MIN", [10, 5, 20])).toBe(5);
    });
    it("MAX returns the largest value", () => {
        expect(reduceAggregateValues("MAX", [10, 5, 20])).toBe(20);
    });
    it("falls back to SUM for an unknown or empty op", () => {
        expect(reduceAggregateValues("", [10, 5])).toBe(15);
    });
    it("returns 0 for an empty list regardless of op", () => {
        expect(reduceAggregateValues("MAX", [])).toBe(0);
    });
});

// Each test runs against the builder's camelCase shape and the public API's
// snake_case shape.
const shapes = {
    camelCase: {
        sectionType: (t) => ({ sectionType: t }),
        aggRules: (r) => ({ aggregationRules: r }),
        nameFill: (id, field) => ({ nameFillSectionId: id, nameFillField: field }),
        field: (name, extra = {}) => ({ name, ...extra }),
        fieldType: (t) => ({ fieldType: t }),
        linkedId: (id) => ({ linkedId: id }),
        parentTableId: (id) => ({ parentTableId: id }),
        singleSelect: (v) => ({ singleSelect: v }),
        columnWidth: (w) => ({ columnWidthPx: w }),
        fetchFrom: (field, col) => ({ fetchFromField: field, fetchFromCol: col }),
        visRule: (triggerField, operator, value) => ({
            visibilityRule: { triggerField, operator, value },
        }),
        visRuleMulti: (combinator, conditions) => ({
            visibilityRule: {
                combinator,
                conditions: conditions.map(([triggerField, operator, value]) => ({
                    triggerField,
                    operator,
                    value,
                })),
            },
        }),
    },
    snake_case: {
        sectionType: (t) => ({ section_type: t }),
        aggRules: (r) => ({ aggregation_rules: r }),
        nameFill: (id, field) => ({ name_fill_section_id: id, name_fill_field: field }),
        field: (name, extra = {}) => ({ header_name: name, ...extra }),
        fieldType: (t) => ({ field_type: t }),
        linkedId: (id) => ({ linked_id: id }),
        parentTableId: (id) => ({ parent_table_id: id }),
        singleSelect: (v) => ({ single_select: v }),
        columnWidth: (w) => ({ column_width: w }),
        fetchFrom: (field, col) => ({ fetch_from_field: field, fetch_from_col: col }),
        visRule: (triggerField, operator, value) => ({
            visibility_rule: { trigger_field: triggerField, operator, value },
        }),
        visRuleMulti: (combinator, conditions) => ({
            visibility_rule: {
                combinator,
                conditions: conditions.map(([triggerField, operator, value]) => ({
                    trigger_field: triggerField,
                    operator,
                    value,
                })),
            },
        }),
    },
};

for (const [shapeName, s] of Object.entries(shapes)) {
    describe(`appSectionSync — ${shapeName} shape`, () => {
        it("appFieldType reads a field as the form's inputs do", () => {
            expect(appFieldType({ ...s.fieldType("calculations") })).toBe("calculated");
            expect(appFieldType({ ...s.fieldType("default_date") })).toBe("date");
            expect(appFieldType({ ...s.fieldType("checkbox") })).toBe("checkbox");
            expect(appFieldType({ ...s.fieldType("master link") })).toBe("master-link");
            expect(
                appFieldType({
                    ...s.fieldType("single select"),
                    ...s.linkedId("t1"),
                    ...s.singleSelect(true),
                }),
            ).toBe("single-select");
            expect(appFieldType({ ...s.fieldType("single select") })).toBe("text");
            expect(appFieldType({ ...s.linkedId("t1") })).toBe("link");
            expect(
                appFieldType({
                    ...s.fieldType("link"),
                    ...s.linkedId("t1"),
                    ...s.singleSelect(true),
                }),
            ).toBe("single-select");
            expect(appFieldType({})).toBe("text");
        });

        it("lists a link kept to one row from its table, an option field from its options", () => {
            const tableOf = (field) => linkedTableId(appFormField(field));

            expect(
                tableOf({
                    ...s.fieldType("link"),
                    ...s.linkedId("rel1"),
                    ...s.parentTableId("table1"),
                    ...s.singleSelect(true),
                }),
            ).toBe("table1");
            expect(
                tableOf({
                    ...s.fieldType("link"),
                    ...s.linkedId("rel1"),
                    ...s.parentTableId("table1"),
                }),
            ).toBe("table1");
            expect(tableOf({ ...s.fieldType("link"), ...s.linkedId("rel1") })).toBe("rel1");
            expect(
                tableOf({
                    ...s.fieldType("status"),
                    ...s.linkedId("opts1"),
                    ...s.parentTableId("unrelated"),
                    ...s.singleSelect(true),
                }),
            ).toBe("opts1");
            expect(
                tableOf({
                    ...s.fieldType(""),
                    ...s.linkedId("rel1"),
                    ...s.parentTableId("table1"),
                }),
            ).toBe("table1");
        });

        it("tableColumnWidth uses the field's own saved width when set", () => {
            expect(tableColumnWidth({ ...s.fieldType("text"), ...s.columnWidth(220) })).toBe(220);
        });

        it("tableColumnWidth falls back to a type-based default when unset", () => {
            expect(tableColumnWidth({ ...s.fieldType("checkbox") })).toBe(70);
            expect(
                tableColumnWidth({
                    ...s.fieldType("single select"),
                    ...s.linkedId("t1"),
                    ...s.singleSelect(true),
                }),
            ).toBe(160);
            expect(tableColumnWidth({ ...s.fieldType("text") })).toBe(180);
        });

        it("recomputeSectionCalcFields writes computed values back onto each row", () => {
            const section = {
                fields: [
                    s.field("a", { visible: true }),
                    s.field("total", {
                        ...s.fieldType("calculations"),
                        formula: { name: "SUM", args: [{ type: "field", value: "a" }] },
                    }),
                ],
            };
            const store = { sec1: [{ a: 2 }, { a: 5 }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].total).toBe("2");
            expect(store.sec1[1].total).toBe("5");
        });

        it("recomputeSectionCalcFields shows the day a table rule will set", () => {
            const section = {
                fields: [
                    s.field("invoice_date", { ...s.fieldType("date"), visible: true }),
                    s.field("days", { ...s.fieldType("number"), visible: true }),
                    s.field("due_date", {
                        ...s.fieldType("default_date"),
                        visible: true,
                        set_formula: {
                            type: "expression",
                            source: 'IF([invoice_date] = "", "", [invoice_date] + [days])',
                        },
                    }),
                ],
            };
            const store = { sec1: [{ invoice_date: "2026-10-01", days: "14" }, { days: "14" }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].due_date).toBe("2026-10-15");
            expect(store.sec1[1].due_date).toBe("");
        });

        it("recomputeSectionCalcFields reads a hidden field fetched from a picked record", () => {
            const section = {
                fields: [
                    s.field("net", { ...s.fieldType("decimal"), visible: true }),
                    s.field("rate", {
                        ...s.fieldType("decimal"),
                        visible: false,
                        fetch_from_field: "product",
                        fetchFromField: "product",
                    }),
                    s.field("vat", {
                        ...s.fieldType("calculations"),
                        formula: { type: "expression", source: "[net] * [rate] / 100" },
                    }),
                ],
            };
            const store = { sec1: [{ net: "10", rate: "21" }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].vat).toBe("2.1");
        });

        it("recomputeSectionCalcFields shows a date result as a date", () => {
            const section = {
                fields: [
                    s.field("day", { ...s.fieldType("date"), visible: true }),
                    s.field("days", { ...s.fieldType("number"), visible: true }),
                    s.field("due", {
                        ...s.fieldType("calculations"),
                        formula: { type: "expression", source: "[day] + [days]" },
                    }),
                ],
            };
            const store = { sec1: [{ day: "2026-11-30", days: "14" }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].due).toBe("14.12.2026");
        });

        it("recomputeSectionCalcFields works from numbers as they are stored", () => {
            const section = {
                fields: [
                    s.field("price", { ...s.fieldType("decimal"), visible: true }),
                    s.field("qty", { ...s.fieldType("number"), visible: true }),
                    s.field("total", {
                        ...s.fieldType("calculations"),
                        formula: { type: "expression", source: "[price] * [qty]" },
                    }),
                ],
            };
            const store = { sec1: [{ price: "2.675", qty: "2.5" }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(Number(store.sec1[0].total).toFixed(2)).toBe("8.04");
            expect(store.sec1[0].price).toBe("2.675");
        });

        it("recomputeSectionCalcFields reads a picked option by its name", () => {
            const section = {
                fields: [
                    s.field("category", { ...s.fieldType("single select"), visible: true }),
                    s.field("label", {
                        ...s.fieldType("calculations"),
                        formula: { type: "expression", source: '"x " & [category]' },
                    }),
                ],
            };
            const store = { sec1: [{ category: { id: "o1", name: "Urgent" } }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].label).toBe("x Urgent");
        });

        it("recomputeSectionCalcFields reads advanced formulas' fields by id", () => {
            const section = {
                fields: [
                    s.field("qty", { label: "Renamed", visible: true }),
                    s.field("price", { label: "Price", visible: true }),
                    s.field("price_usd", { label: "Price", visible: true }),
                    s.field("total", {
                        ...s.fieldType("calculations"),
                        formula: { type: "expression", source: "[qty] * [price_usd]" },
                    }),
                ],
            };
            const store = { sec1: [{ qty: "3", price: "100", price_usd: "2" }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].total).toBe("6");
        });

        it("recomputeSectionCalcFields leaves hidden answers out of the sum", () => {
            const section = {
                fields: [
                    s.field("a", { visible: true }),
                    s.field("b", { visible: false }),
                    s.field("c", { visible: true, ...s.visRule("a", "equals", "x") }),
                    s.field("total", {
                        ...s.fieldType("calculations"),
                        formula: {
                            name: "SUM",
                            args: ["a", "b", "c"].map((value) => ({ type: "field", value })),
                        },
                    }),
                ],
            };
            const store = { sec1: [{ a: "2", b: "5", c: "7" }] };

            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0].total).toBe("2");
        });

        it("syncCrossSectionAggregation sums a repeating section into the form section's field", () => {
            const formSection = {
                id: "form1",
                ...s.sectionType("form"),
                ...s.aggRules([
                    {
                        target_field: "grand_total",
                        source_section_id: "rep1",
                        source_field: "line_total",
                    },
                ]),
            };
            const store = {
                form1: [{ grand_total: "" }],
                rep1: [{ line_total: "10" }, { line_total: "5.5" }],
            };

            syncCrossSectionAggregation(store, [formSection]);
            expect(store.form1[0].grand_total).toBe("15.5");
        });

        it("syncCrossSectionAggregation honors a non-SUM op", () => {
            const formSection = {
                id: "form1",
                ...s.sectionType("form"),
                ...s.aggRules([
                    {
                        target_field: "max_line",
                        source_section_id: "rep1",
                        source_field: "line_total",
                        op: "MAX",
                    },
                ]),
            };
            const store = {
                form1: [{ max_line: "" }],
                rep1: [{ line_total: "10" }, { line_total: "5.5" }],
            };

            syncCrossSectionAggregation(store, [formSection]);
            expect(store.form1[0].max_line).toBe("10");
        });

        it("syncCrossSectionAggregation skips a repeating section with no aggregation rules", () => {
            const repSection = { id: "rep1", ...s.sectionType("repeating") };
            const store = { rep1: [{ x: "1" }] };

            syncCrossSectionAggregation(store, [repSection]);
            expect(store.rep1[0].x).toBe("1"); // untouched
        });

        it("syncNameFill copies a cross-section source value into a hidden name field", () => {
            const section = {
                id: "rep1",
                ...s.nameFill("form1", "title"),
                fields: [{ ...s.field("name"), visible: false }],
            };
            const store = { form1: [{ title: "Acme Order" }], rep1: [{ name: "" }, { name: "" }] };

            syncNameFill(store, [section]);
            expect(store.rep1[0].name).toBe("Acme Order");
            expect(store.rep1[1].name).toBe("Acme Order");
        });

        it("syncNameFill reads a linked field's display name instead of stringifying the object", () => {
            const section = {
                id: "rep1",
                ...s.nameFill("form1", "company"),
                fields: [{ ...s.field("name"), visible: false }],
            };
            const store = {
                form1: [{ company: { id: "c1", name: "Acme" } }],
                rep1: [{ name: "" }],
            };

            syncNameFill(store, [section]);
            expect(store.rep1[0].name).toBe("Acme");
        });

        it("syncNameFill does nothing when the name field is visible", () => {
            const section = {
                id: "rep1",
                ...s.nameFill("form1", "title"),
                fields: [{ ...s.field("name"), visible: true }],
            };
            const store = { form1: [{ title: "Acme Order" }], rep1: [{ name: "" }] };

            syncNameFill(store, [section]);
            expect(store.rep1[0].name).toBe("");
        });

        it("computeAggregatedTotals lists the totals of the rows they add up, a hidden 0 left out", () => {
            const formSection = {
                id: "form1",
                ...s.sectionType("form"),
                ...s.aggRules([
                    { target_field: "net", source_section_id: "rep1", source_field: "amount" },
                    { target_field: "zero", source_section_id: "rep1", source_field: "x" },
                    { target_field: "kept", source_section_id: "rep1", source_field: "y" },
                    { target_field: "other", source_section_id: "rep2", source_field: "z" },
                ]),
                fields: [
                    s.field("net", { label: "Net", visible: true }),
                    s.field("zero", { label: "Zero", visible: false }),
                    s.field("kept", { label: "Kept", visible: false }),
                    s.field("other", { label: "Other", visible: true }),
                ],
            };
            const store = { form1: [{ net: "597.14", zero: "0", kept: "3", other: "1" }] };

            expect(computeAggregatedTotals(store, [formSection], "rep1")).toEqual([
                { label: "Net", value: 597.14 },
                { label: "Kept", value: 3 },
            ]);
            expect(computeAggregatedTotals(store, [formSection], "rep3")).toEqual([]);
        });

        it("summedColumns names the columns a form adds up from a section", () => {
            const formSection = {
                id: "form1",
                ...s.sectionType("form"),
                ...s.aggRules([
                    { target_field: "net", source_section_id: "rep1", source_field: "amount" },
                    {
                        target_field: "top",
                        source_section_id: "rep1",
                        source_field: "rate",
                        op: "MAX",
                    },
                    { target_field: "vat", source_section_id: "rep2", source_field: "vat" },
                ]),
                fields: [],
            };

            expect([...summedColumns([formSection], "rep1")]).toEqual(["amount"]);
        });

        it("computeSectionTotals sums only visible calculations-type fields", () => {
            const section = {
                id: "rep1",
                fields: [
                    { ...s.field("line_total", s.fieldType("calculations")), visible: true },
                    { ...s.field("qty", s.fieldType("number")), visible: true },
                    { ...s.field("hidden_total", s.fieldType("calculations")), visible: false },
                ],
            };
            const store = { rep1: [{ line_total: "10", qty: "2" }, { line_total: "5" }] };
            const result = computeSectionTotals(store, section);

            expect(result.totals.line_total).toBe(15);
            expect(result.totals.qty).toBeUndefined();
            expect(result.totals.hidden_total).toBeUndefined();
        });

        it("computeSectionTotals totals only calculations that give numbers, an error value as the error", () => {
            const section = {
                id: "rep1",
                fields: [
                    { ...s.field("label", s.fieldType("calculations")), visible: true },
                    { ...s.field("big", s.fieldType("calculations")), visible: true },
                    { ...s.field("ratio", s.fieldType("calculations")), visible: true },
                ],
            };
            const store = {
                rep1: [
                    { label: "n1 / x", big: "TRUE", ratio: "0.5" },
                    { label: "n2 / y", big: "FALSE", ratio: "#DIV/0!" },
                    { label: "", big: "", ratio: "0.25" },
                ],
            };
            const result = computeSectionTotals(store, section);

            expect(result.totals).toEqual({ ratio: "#DIV/0!" });
            expect(result.fields.map((f) => f.header_name ?? f.name)).toEqual(["ratio"]);
        });

        it("columnTotal adds numbers, gives the column's error value, and none without a number", () => {
            expect(columnTotal(["0.5", "", "0.25", "x"])).toBe(0.75);
            expect(columnTotal(["0.5", "#DIV/0!", "0.25"])).toBe("#DIV/0!");
            expect(columnTotal(["n1 / x", "TRUE", "", null])).toBeNull();
        });

        it("computeSectionTotals returns null when there are no rows or no calc fields", () => {
            const section = { id: "rep1", fields: [{ ...s.field("qty", s.fieldType("number")) }] };

            expect(computeSectionTotals({ rep1: [] }, section)).toBeNull();
            expect(computeSectionTotals({ rep1: [{ qty: "1" }] }, section)).toBeNull();
        });

        it("applyLinkedFieldChange keeps the full array for a multi-select field, matching Grid view", () => {
            const section = { id: "sec1", fields: [s.field("company")] };
            const store = { sec1: [{ company: "" }] };
            const picked = [
                { id: "c1", name: "Acme" },
                { id: "c2", name: "Globex" },
                { id: "c3", name: "Initech" },
            ];

            applyLinkedFieldChange(store, section, 0, s.field("company"), picked);
            expect(store.sec1[0].company).toEqual(picked);
        });

        it("applyLinkedFieldChange stores a single-select field's object directly", () => {
            const section = { id: "sec1", fields: [s.field("company")] };
            const store = { sec1: [{ company: "" }] };
            const picked = { id: "c1", name: "Acme" };

            applyLinkedFieldChange(store, section, 0, s.field("company"), picked);
            expect(store.sec1[0].company).toEqual(picked);
        });

        it("applyLinkedFieldChange fills a fetch-from sibling field from the picked item (last one, for multi-select)", () => {
            const companyField = s.field("company");
            const cityField = s.field("city", s.fetchFrom("company", "city"));
            const section = { id: "sec1", fields: [companyField, cityField] };
            const store = { sec1: [{ company: "", city: "" }] };
            const picked = [
                { id: "c1", name: "Acme", city: "Riga" },
                { id: "c2", name: "Globex", city: "Berlin" },
            ];

            applyLinkedFieldChange(store, section, 0, companyField, picked);
            expect(store.sec1[0].city).toBe("Berlin");
        });

        it("applyLinkedFieldChange shows a lookup of the picked record and what reads it, as the grid does", () => {
            const lookup = (link, source) => ({
                ...s.fieldType("calculations"),
                visible: true,
                formula: {
                    type: "rollup",
                    name: "ROLLUP",
                    args: [
                        { type: "table", value: "products" },
                        { type: "link", value: link },
                        { type: "source", value: source },
                        { type: "op", value: "LOOKUP" },
                    ],
                },
            });
            const productField = s.field("product", { visible: true });
            const section = {
                id: "sec1",
                fields: [
                    productField,
                    s.field("qty", { ...s.fieldType("number"), visible: true }),
                    s.field("unit", lookup("product", "price")),
                    s.field("other", lookup("supplier", "price")),
                    s.field("amount", {
                        ...s.fieldType("calculations"),
                        visible: true,
                        formula: { type: "expression", source: "[qty] * [unit]" },
                    }),
                ],
            };
            const store = { sec1: [{ product: "", qty: "3", unit: "", other: "", amount: "" }] };

            applyLinkedFieldChange(store, section, 0, productField, {
                id: "p1",
                name: "Widget",
                price: "4.25",
            });
            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0]).toMatchObject({ unit: "4.25", other: "", amount: "12.75" });

            applyLinkedFieldChange(store, section, 0, productField, null);
            recomputeSectionCalcFields(store, "sec1", section);
            expect(store.sec1[0]).toMatchObject({ unit: "", amount: "0" });
        });

        it("applyLinkedFieldChange also clears a fetch-from sibling field when the picker is cleared", () => {
            const companyField = s.field("company");
            const cityField = s.field("city", s.fetchFrom("company", "city"));
            const section = { id: "sec1", fields: [companyField, cityField] };
            const store = { sec1: [{ company: "old", city: "old-city" }] };

            applyLinkedFieldChange(store, section, 0, companyField, []);
            expect(store.sec1[0].company).toEqual([]);
            expect(store.sec1[0].city).toBe("");
        });

        it("isFieldVisible is always true for a field with no rule", () => {
            expect(isFieldVisible(s.field("notes"), {})).toBe(true);
        });

        it("isFieldVisible evaluates equals/not_equals/contains/is_empty/is_not_empty", () => {
            const equalsField = s.field("reason", s.visRule("status", "equals", "rejected"));

            expect(isFieldVisible(equalsField, { status: "rejected" })).toBe(true);
            expect(isFieldVisible(equalsField, { status: "approved" })).toBe(false);

            const notEqualsField = s.field("reason", s.visRule("status", "not_equals", "rejected"));

            expect(isFieldVisible(notEqualsField, { status: "approved" })).toBe(true);

            const containsField = s.field("flag", s.visRule("notes", "contains", "urgent"));

            expect(isFieldVisible(containsField, { notes: "this is urgent" })).toBe(true);
            expect(isFieldVisible(containsField, { notes: "routine" })).toBe(false);

            const isEmptyField = s.field("flag", s.visRule("notes", "is_empty"));

            expect(isFieldVisible(isEmptyField, {})).toBe(true);
            expect(isFieldVisible(isEmptyField, { notes: "x" })).toBe(false);

            const isNotEmptyField = s.field("flag", s.visRule("notes", "is_not_empty"));

            expect(isFieldVisible(isNotEmptyField, { notes: "x" })).toBe(true);
            expect(isFieldVisible(isNotEmptyField, {})).toBe(false);
        });

        it("isFieldVisible unwraps a linked field's {id, name} row value before comparing", () => {
            const field = s.field("notes", s.visRule("client", "equals", "client-1"));

            expect(
                isFieldVisible(field, { client: { id: "client-1", name: "Nordic Retail" } }),
            ).toBe(true);
            expect(isFieldVisible(field, { client: { id: "client-2", name: "Acme Corp" } })).toBe(
                false,
            );
            expect(
                isFieldVisible(field, {
                    client: [
                        { id: "client-9", name: "Other" },
                        { id: "client-1", name: "Nordic Retail" },
                    ],
                }),
            ).toBe(false); // equals on a multi-select joins ids with "," — not a single-id match

            const containsField = s.field("notes", s.visRule("client", "contains", "client-1"));

            expect(
                isFieldVisible(containsField, {
                    client: [
                        { id: "client-9", name: "Other" },
                        { id: "client-1", name: "Nordic Retail" },
                    ],
                }),
            ).toBe(true);
        });

        // As the server and the builder's picker keep it.
        it("isFieldVisible reads a select field by its option's name", () => {
            const terms = s.field("terms", {
                visible: true,
                ...s.fieldType("single select"),
                ...s.linkedId("terms-options"),
                ...s.singleSelect(true),
            });
            const row = { terms: { id: "opt-1", name: "Custom terms" } };
            const equalsField = s.field("po", {
                visible: true,
                ...s.visRule("terms", "equals", "Custom terms"),
            });
            const containsField = s.field("po", s.visRule("terms", "contains", "Custom"));
            const otherField = s.field("po", s.visRule("terms", "equals", "30 days"));

            expect(isFieldVisible(equalsField, row, [terms])).toBe(true);
            expect(isFieldVisible(containsField, row, [terms])).toBe(true);
            expect(isFieldVisible(otherField, row, [terms])).toBe(false);
            expect(rowFields({ fields: [terms, equalsField] }, row)).toEqual([terms, equalsField]);
        });

        it("isFieldVisible combines multiple conditions with AND", () => {
            const field = s.field(
                "reason",
                s.visRuleMulti("and", [
                    ["status", "equals", "approved"],
                    ["amount", "is_not_empty"],
                ]),
            );

            expect(isFieldVisible(field, { status: "approved", amount: "100" })).toBe(true);
            expect(isFieldVisible(field, { status: "approved", amount: "" })).toBe(false);
        });

        it("isFieldVisible combines multiple conditions with OR", () => {
            const field = s.field(
                "reason",
                s.visRuleMulti("or", [
                    ["status", "equals", "approved"],
                    ["status", "equals", "rejected"],
                ]),
            );

            expect(isFieldVisible(field, { status: "rejected" })).toBe(true);
            expect(isFieldVisible(field, { status: "pending" })).toBe(false);
        });

        it("isFieldVisible defaults a multi-condition rule with no combinator to AND", () => {
            const field = s.field(
                "reason",
                s.visRuleMulti("", [
                    ["status", "equals", "approved"],
                    ["amount", "is_not_empty"],
                ]),
            );

            expect(isFieldVisible(field, { status: "approved", amount: "" })).toBe(false);
        });
    });
}

describe("withoutServerFilledLinks", () => {
    const order = {
        id: "f",
        section_type: "form",
        table_id: "orders",
        fields: [{ header_name: "name", visible: true }],
    };
    const lines = {
        id: "r",
        section_type: "repeating",
        table_id: "lines",
        fields: [
            {
                header_name: "order",
                field_type: "link",
                linked_id: "j1",
                parent_table_id: "orders",
                visible: true,
            },
            {
                header_name: "product",
                field_type: "link",
                linked_id: "j2",
                parent_table_id: "products",
                visible: true,
            },
        ],
    };

    const shown = (sections) =>
        sections
            .find((s) => s.id === "r")
            .fields.filter((f) => f.visible)
            .map((f) => f.header_name);

    it("hides a repeating row's link to the form's row, which the server fills in", () => {
        expect(shown(withoutServerFilledLinks([order, lines]))).toEqual(["product"]);
    });

    it("leaves the link when there is more than one form, as the server does", () => {
        const other = { ...order, id: "f2" };

        expect(shown(withoutServerFilledLinks([order, other, lines]))).toEqual([
            "order",
            "product",
        ]);
    });

    it("hides the link even when required, as the server does not ask for it", () => {
        const required = {
            ...lines,
            fields: lines.fields.map((f) => ({ ...f, required: true })),
        };

        expect(shown(withoutServerFilledLinks([order, required]))).toEqual(["product"]);
    });
});

describe("withCalcDecimals", () => {
    const field = (header_name, field_type, formula) => ({ header_name, field_type, formula });
    const product = (...names) => ({
        name: "PRODUCT",
        args: names.map((value) => ({ type: "field", value })),
    });

    it("gives a Simple amount worked out from a decimal field two decimals", () => {
        const fields = withCalcDecimals([
            field("qty", "number"),
            field("price", "decimal"),
            field("net", "calculations", product("qty", "price")),
        ]);

        expect(fields[2].decimals).toBe(2);
        expect(fields[0].decimals).toBeUndefined();
    });

    it("gives a subtraction or a division of a decimal field two decimals", () => {
        const args = ["price", "price"].map((value) => ({ type: "field", value }));
        const fields = withCalcDecimals([
            field("price", "decimal"),
            field("left", "calculations", { name: "SUBTRACT", args }),
            field("share", "calculations", { name: "DIVIDE", args }),
        ]);

        expect(fields.map((f) => f.decimals)).toEqual([undefined, 2, 2]);
    });

    it("leaves whole numbers, days, Advanced calculations and rounding as they are", () => {
        const fields = withCalcDecimals([
            field("qty", "number"),
            field("price", "decimal"),
            field("count", "calculations", product("qty", "qty")),
            field("days", "calculations", {
                name: "DATEDIF",
                args: [{ type: "field", value: "price" }],
            }),
            field("net", "calculations", { type: "expression", source: "[qty] * [price]" }),
            field("whole", "calculations", {
                name: "ROUND",
                args: [
                    { type: "field", value: "price" },
                    { type: "const", value: "0" },
                ],
            }),
        ]);

        expect(fields.map((f) => f.decimals)).toEqual([
            undefined,
            undefined,
            undefined,
            undefined,
            undefined,
            undefined,
        ]);
    });
});

describe("withNewRowStatuses", () => {
    const section = (extra) => ({
        id: "s",
        fields: [
            { header_name: "status", field_type: "status", linked_id: "t-status" },
            { header_name: "name" },
        ],
        ...extra,
    });

    it("gives the status field the statuses the server allows a new row", () => {
        const [s] = withNewRowStatuses([section({ new_row_statuses: ["draft"] })]);

        expect(s.fields[0].allowed_options).toEqual(["draft"]);
        expect(s.fields[1].allowed_options).toBeUndefined();
    });

    it("leaves every status when the server sends no list", () => {
        const sections = [section()];

        expect(withNewRowStatuses(sections)).toBe(sections);
        expect(sections[0].fields[0].allowed_options).toBeUndefined();
    });
});

describe("appFieldLabel", () => {
    const translate = (key) => `t:${key}`;

    it("shows a built-in column's default label in the user's language", () => {
        expect(appFieldLabel({ header_name: "start_date", label: "Start Date" }, translate)).toBe(
            "t:projects.grid_view.start_date",
        );
        expect(appFieldLabel({ header_name: "due_date", label: "Due date" }, translate)).toBe(
            "t:projects.grid_view.due_date",
        );
        expect(appFieldLabel({ name: "assignee", label: "assignee" }, translate)).toBe(
            "t:projects.grid_view.assignee",
        );
        expect(appFieldLabel({ header_name: "name", label: "" }, translate)).toBe(
            "t:projects.grid_view.name",
        );
    });

    it("keeps a label someone typed, and any other field's label", () => {
        expect(appFieldLabel({ header_name: "name", label: "Client" }, translate)).toBe("Client");
        expect(appFieldLabel({ header_name: "qty", label: "Name" }, translate)).toBe("Name");
        expect(appFieldLabel({ header_name: "qty", label: "" }, translate)).toBe("qty");
    });

    it("names a field with an empty label after its table field, never its column id", () => {
        expect(
            appFieldLabel({ header_name: "ca9c7", label: "", display_name: "Notes" }, translate),
        ).toBe("Notes");
        expect(appFieldLabel({ name: "ca9c7", label: "", displayName: "Notes" }, translate)).toBe(
            "Notes",
        );
        expect(
            appFieldLabel(
                { header_name: "ca9c7", label: "Memo", display_name: "Notes" },
                translate,
            ),
        ).toBe("Memo");
    });
});

describe("sectionLacksName", () => {
    const named = { section_type: "form", fields: [{ header_name: "name", visible: true }] };

    it("accepts a shown Name, a name rule and a list", () => {
        expect(sectionLacksName(named)).toBe(false);
        expect(
            sectionLacksName({ section_type: "form", name_fill_field: "code", fields: [] }),
        ).toBe(false);
        expect(sectionLacksName({ sectionType: "list", fields: [] })).toBe(false);
    });

    it("flags a section with no Name or a hidden one and no rule", () => {
        expect(sectionLacksName({ section_type: "form", fields: [] })).toBe(true);
        expect(
            sectionLacksName({
                section_type: "repeating",
                fields: [{ header_name: "name", visible: false }],
            }),
        ).toBe(true);
    });
});

describe("line totals of whole numbers", () => {
    const lines = {
        id: "rep1",
        section_type: "repeating",
        table_id: "t-lines",
        fields: [{ header_name: "qty", field_type: "number", visible: true }],
    };

    it("adds up a whole-number column as its cells will be saved", () => {
        const form = {
            id: "form1",
            section_type: "form",
            fields: [
                {
                    header_name: "qty_total",
                    field_type: "calculations",
                    formula: {
                        type: "rollup",
                        args: [
                            { type: "table", value: "t-lines" },
                            { type: "link", value: "invoice" },
                            { type: "source", value: "qty" },
                            { type: "op", value: "SUM" },
                        ],
                    },
                },
            ],
        };
        const store = { form1: [{ qty_total: "" }], rep1: [{ qty: "2.5" }, { qty: "4" }] };

        syncLineRollups(store, [form, lines]);

        expect(store.form1[0].qty_total).toBe("7");
    });

    it("totals a whole-number column as its cells will be saved", () => {
        const form = {
            id: "form1",
            section_type: "form",
            aggregation_rules: [
                { target_field: "qty_total", source_section_id: "rep1", source_field: "qty" },
            ],
        };
        const store = { form1: [{ qty_total: "" }], rep1: [{ qty: "2.5" }, { qty: "4" }] };

        syncCrossSectionAggregation(store, [form, lines]);

        expect(store.form1[0].qty_total).toBe("7");
    });
});

describe("withNameRequired", () => {
    const section = (extra, name = {}) => ({
        id: "s",
        section_type: "form",
        fields: [{ header_name: "name", visible: true, ...name }, { header_name: "notes" }],
        ...extra,
    });

    it("marks the Name required where no rule of the table names the row", () => {
        for (const type of ["form", "repeating"]) {
            const [s] = withNameRequired([section({ section_type: type })]);

            expect(s.fields[0].required).toBe(true);
            expect(s.fields[1].required).toBeUndefined();
        }
    });

    it("leaves the Name as it is where a rule names the row or the submitter cannot fill it", () => {
        const left = [
            section({ name_fill_field: "code" }),
            section({ section_type: "list" }),
            section({}, { read_only: true }),
            section({ name_fill_field: "code" }, { visible: false }),
        ];

        for (const s of withNameRequired(left)) {
            expect(s.fields[0].required).toBeUndefined();
        }
    });

    it("shows a hidden Name as required where no rule of the table names the row", () => {
        for (const type of ["form", "repeating"]) {
            const [s] = withNameRequired([
                section({ section_type: type }, { visible: false, table_column: false }),
            ]);

            expect(s.fields[0]).toMatchObject({
                visible: true,
                required: true,
                table_column: true,
            });
            expect(s.fields[1]).toEqual({ header_name: "notes" });
        }
    });
});
