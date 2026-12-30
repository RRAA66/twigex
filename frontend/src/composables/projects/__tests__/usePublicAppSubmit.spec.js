// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { usePublicAppSubmit } from "@/composables/projects/usePublicAppSubmit";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({ default: { submitPublicApp: vi.fn() } }));

const section = {
    id: "s1",
    table_id: "t1",
    section_type: "form",
    fields: [{ header_name: "site", label: "Website", field_type: "url", visible: true }],
};

describe("usePublicAppSubmit", () => {
    beforeEach(() => vi.clearAllMocks());

    it("refuses a link that would run code, at the field, before sending", async () => {
        const app = usePublicAppSubmit([section]);

        app.initFormData([section]);
        app.formData.s1[0].site = "javascript:alert(1)";

        expect(await app.submitApp("tok", [section])).toBe(false);
        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(app.fieldErrors["s1.0.site"]).toBe(
            "Enter a web address starting with http:// or https://.",
        );

        app.formData.s1[0].site = "data:text/html,x";
        await nextTick();
        expect(app.fieldErrors["s1.0.site"]).toBeTruthy();

        app.formData.s1[0].site = "example.com";
        await nextTick();
        expect(app.fieldErrors["s1.0.site"]).toBeUndefined();
    });

    it("asks for the Name at the field when no rule names the row, and sends nothing", async () => {
        const orders = {
            id: "s3",
            table_id: "t1",
            section_type: "form",
            fields: [{ header_name: "name", label: "Name", field_type: "text", visible: true }],
        };
        const app = usePublicAppSubmit([orders]);

        app.initFormData([orders]);

        expect(await app.submitApp("tok", [orders])).toBe(false);
        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(app.fieldErrors["s3.0.name"]).toBe("The Name field is required in our tables");

        app.formData.s3[0].name = "Order 1";
        await nextTick();
        expect(app.fieldErrors["s3.0.name"]).toBeUndefined();
    });

    it("does not ask for the Name when the table's rule names the row", async () => {
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const orders = {
            id: "s4",
            table_id: "t1",
            section_type: "form",
            name_fill_field: "code",
            fields: [
                { header_name: "name", label: "Name", field_type: "text", visible: true },
                { header_name: "code", label: "Code", field_type: "text", visible: true },
            ],
        };
        const app = usePublicAppSubmit([orders]);

        app.initFormData([orders]);
        app.formData.s4[0].code = "A1";

        expect(await app.submitApp("tok", [orders])).toBe(true);
    });

    it("refuses a page nothing was typed in, says so, and sends once something is", async () => {
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const invoices = {
            id: "s5",
            table_id: "t1",
            section_type: "form",
            name_fill_field: "code",
            aggregation_rules: [{ target_field: "lines_total" }],
            fields: [
                { header_name: "code", label: "Code", field_type: "text", visible: true },
                { header_name: "paid", label: "Paid", field_type: "bool", visible: true },
                {
                    header_name: "day",
                    label: "Day",
                    field_type: "date",
                    visible: true,
                    default_value: "today",
                },
                {
                    header_name: "lines_total",
                    label: "Lines",
                    field_type: "decimal",
                    visible: true,
                },
                {
                    header_name: "total",
                    label: "Total",
                    field_type: "calculations",
                    visible: true,
                    formula: { type: "expression", source: "1+1" },
                },
            ],
        };
        const customers = { id: "c1", table_id: "t2", section_type: "list", fields: [] };
        const app = usePublicAppSubmit([invoices, customers]);

        app.initFormData([invoices, customers]);
        app.formData.s5[0].paid = false;
        app.formData.s5[0].lines_total = "0.00";
        app.formData.s5[0].total = "2";

        expect(await app.submitApp("tok", [invoices, customers])).toBe(false);
        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(app.submitError.value).toBe(
            "Nothing was filled in. Fill in at least one field before you submit.",
        );

        app.toggleLink("c1", "r1");
        expect(await app.submitApp("tok", [invoices, customers])).toBe(true);

        app.toggleLink("c1", "r1");
        app.formData.s5[0].paid = true;
        expect(await app.submitApp("tok", [invoices, customers])).toBe(true);
    });

    it("says on submit to fill in the marked fields when one is missing", async () => {
        const orders = {
            id: "s6",
            table_id: "t1",
            section_type: "form",
            name_fill_field: "code",
            fields: [
                { header_name: "code", label: "Code", field_type: "text", visible: true },
                {
                    header_name: "notes",
                    label: "Notes",
                    field_type: "text",
                    visible: true,
                    required: true,
                },
            ],
        };
        const app = usePublicAppSubmit([orders]);

        app.initFormData([orders]);
        app.formData.s6[0].code = "A1";

        expect(await app.submitApp("tok", [orders])).toBe(false);
        expect(app.fieldErrors["s6.0.notes"]).toBe("This field is required");
        expect(app.submitError.value).toBe("Fill in the fields marked in red, then submit again.");
    });

    it("neither asks for nor sends a field the role may only read", async () => {
        const priced = {
            id: "s2",
            table_id: "t1",
            section_type: "form",
            fields: [
                { header_name: "name", label: "Name", field_type: "text", visible: true },
                {
                    header_name: "price",
                    label: "Price",
                    field_type: "decimal",
                    visible: true,
                    required: true,
                    read_only: true,
                },
            ],
        };
        const app = usePublicAppSubmit([priced]);

        appService.submitPublicApp.mockResolvedValue({ data: {} });
        app.initFormData([priced]);
        app.formData.s2[0].name = "Order";
        app.formData.s2[0].price = "9";

        expect(await app.submitApp("tok", [priced])).not.toBe(false);
        const sent = appService.submitPublicApp.mock.calls[0][1].sections[0].fields;

        expect(sent).toEqual({ name: "Order" });
    });

    it("clears a field its rule hides, so it does not come back when shown again", async () => {
        const invoice = {
            id: "s4",
            table_id: "t1",
            section_type: "form",
            fields: [
                { header_name: "name", label: "Name", field_type: "text", visible: true },
                { header_name: "customer", label: "Customer", field_type: "text", visible: true },
                {
                    header_name: "contact",
                    label: "Contact",
                    field_type: "text",
                    visible: true,
                    visibility_rule: { trigger_field: "customer", operator: "is_not_empty" },
                },
            ],
        };
        const app = usePublicAppSubmit([invoice]);

        appService.submitPublicApp.mockResolvedValue({ data: {} });
        app.initFormData([invoice]);
        app.formData.s4[0].name = "Invoice";
        app.formData.s4[0].customer = "Acme Corp";
        await nextTick();
        app.formData.s4[0].contact = "A. Acme 1";
        await nextTick();

        app.formData.s4[0].customer = "";
        await nextTick();
        app.formData.s4[0].customer = "Baltic Foods";
        await nextTick();

        expect(app.formData.s4[0].contact).toBe("");

        expect(await app.submitApp("tok", [invoice])).not.toBe(false);
        const sent = appService.submitPublicApp.mock.calls[0][1].sections[0].fields;

        expect(sent.contact).toBe("");
    });

    it("shows an order's rollups of its lines, and what reads them, while the lines are filled", async () => {
        const rollup = (op, source) => ({
            type: "rollup",
            name: "ROLLUP",
            args: [
                { type: "table", value: "t-lines" },
                { type: "link", value: "order" },
                ...(source ? [{ type: "source", value: source }] : []),
                { type: "op", value: op },
            ],
        });
        const calc = (name, formula) => ({
            header_name: name,
            label: name,
            field_type: "calculations",
            visible: true,
            formula,
        });
        const orders = {
            id: "s-orders",
            table_id: "t-orders",
            section_type: "form",
            fields: [
                calc("total", rollup("SUM", "amount")),
                { ...calc("count", rollup("COUNT")), visible: false },
                calc("dearest", rollup("MAX", "amount")),
                calc("cheapest", rollup("MIN", "amount")),
                calc("tax", { type: "expression", source: "ROUND([total] * 1.21, 2)" }),
            ],
        };
        const lines = {
            id: "s-lines",
            table_id: "t-lines",
            section_type: "repeating",
            fields: [
                { header_name: "qty", label: "Qty", field_type: "number", visible: true },
                { header_name: "unit", label: "Unit", field_type: "decimal", visible: true },
                calc("amount", { type: "expression", source: "[qty] * [unit]" }),
            ],
        };
        const app = usePublicAppSubmit([orders, lines]);

        app.initFormData([orders, lines]);
        app.addRow("s-lines", lines);
        Object.assign(app.formData["s-lines"][0], { qty: "3", unit: "4.25" });
        Object.assign(app.formData["s-lines"][1], { qty: "2", unit: "10.5" });
        await nextTick();

        expect(app.formData["s-orders"][0]).toMatchObject({
            total: "33.75",
            count: "2",
            dearest: "21",
            cheapest: "12.75",
            tax: "40.84",
        });

        app.addRow("s-lines", lines);
        await nextTick();

        expect(app.formData["s-orders"][0]).toMatchObject({
            total: "33.75",
            count: "2",
            cheapest: "12.75",
        });

        app.removeRow("s-lines", 2);
        app.removeRow("s-lines", 1);
        await nextTick();

        expect(app.formData["s-orders"][0]).toMatchObject({
            total: "12.75",
            count: "1",
            tax: "15.43",
        });
    });

    it("totals lines whose amount reads a looked-up price, shown or hidden, while they are filled", async () => {
        const rollup = (table, link, source, op) => ({
            type: "rollup",
            name: "ROLLUP",
            args: [
                { type: "table", value: table },
                { type: "link", value: link },
                { type: "source", value: source },
                { type: "op", value: op },
            ],
        });
        const calc = (name, formula, visible = true) => ({
            header_name: name,
            label: name,
            field_type: "calculations",
            visible,
            formula,
        });
        const product = {
            header_name: "product",
            label: "Product",
            field_type: "link",
            linked_id: "t-products",
            visible: true,
        };
        const widget = { id: "p1", name: "Widget", price: "10" };
        const gadget = { id: "p2", name: "Gadget", price: "25" };

        for (const priceShown of [true, false]) {
            const orders = {
                id: "s-orders",
                table_id: "t-orders",
                section_type: "form",
                fields: [
                    calc("total", rollup("t-lines", "order", "amount", "SUM")),
                    calc("tax", { type: "expression", source: "[total] * 1.21" }),
                ],
            };
            const lines = {
                id: "s-lines",
                table_id: "t-lines",
                section_type: "repeating",
                fields: [
                    { header_name: "qty", label: "Qty", field_type: "number", visible: true },
                    product,
                    calc("unit", rollup("t-products", "product", "price", "LOOKUP"), priceShown),
                    calc("amount", { type: "expression", source: "[qty] * [unit]" }, false),
                ],
            };
            const app = usePublicAppSubmit([orders, lines]);

            app.initFormData([orders, lines]);
            app.addRow("s-lines", lines);
            app.setField(lines, 0, product, [widget]);
            app.formData["s-lines"][0].qty = "2";
            app.setField(lines, 1, product, [gadget]);
            app.formData["s-lines"][1].qty = "3";
            await nextTick();

            expect(app.formData["s-orders"][0], `price shown: ${priceShown}`).toMatchObject({
                total: "95",
                tax: "114.95",
            });
        }
    });
});

describe("usePublicAppSubmit lines", () => {
    const orders = {
        id: "o1",
        table_id: "t1",
        section_type: "form",
        fields: [{ header_name: "name", label: "Name", field_type: "text", visible: true }],
    };
    const lines = {
        id: "l1",
        table_id: "t2",
        section_type: "repeating",
        fields: [
            { header_name: "name", label: "Name", field_type: "text", visible: true },
            { header_name: "due", label: "Due", field_type: "date", visible: true },
            { header_name: "total", label: "Total", field_type: "calculations", visible: true },
        ],
    };

    beforeEach(() => vi.clearAllMocks());

    it("sends an order without lines, whether the first row was removed or left blank", async () => {
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const app = usePublicAppSubmit([orders, lines]);

        app.initFormData([orders, lines]);
        app.formData.o1[0].name = "Order 1";
        app.formData.l1[0].total = "0.00";

        expect(await app.submitApp("tok", [orders, lines])).toBe(true);
        expect(
            appService.submitPublicApp.mock.calls[0][1].sections.map((s) => s.section_id),
        ).toEqual(["o1"]);

        app.removeRow("l1", 0);

        expect(await app.submitApp("tok", [orders, lines])).toBe(true);
        expect(
            appService.submitPublicApp.mock.calls[1][1].sections.map((s) => s.section_id),
        ).toEqual(["o1"]);
    });

    it("still asks for the Name of a line something was typed in", async () => {
        const app = usePublicAppSubmit([orders, lines]);

        app.initFormData([orders, lines]);
        app.formData.o1[0].name = "Order 1";
        app.formData.l1[0].due = "2026-12-20";

        expect(await app.submitApp("tok", [orders, lines])).toBe(false);
        expect(app.fieldErrors["l1.0.name"]).toBeTruthy();
    });
});

describe("usePublicAppSubmit defaults", () => {
    it("starts a date that defaults to today on the user's today", () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date(2026, 10, 30, 9, 0));
        const dated = {
            id: "s2",
            section_type: "form",
            fields: [
                {
                    header_name: "invoice_date",
                    field_type: "date",
                    visible: true,
                    default_value: "today",
                },
                { header_name: "due", field_type: "date", visible: true },
            ],
        };
        const app = usePublicAppSubmit([dated]);

        app.initFormData([dated]);

        expect(app.formData.s2[0].invoice_date).toBe("2026-11-30");
        expect(app.formData.s2[0].due).toBe("");
        vi.useRealTimers();
    });
});
