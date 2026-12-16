// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import TableRulesDialog from "@/components/Projects/Dialogs/TableRulesDialog.vue";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({
    default: {
        getTableRules: vi.fn(),
        getAllTablesForUser: vi.fn(),
        getTableFieldsForApp: vi.fn(() => Promise.resolve({ data: [] })),
        saveTableRules: vi.fn(),
        previewSetField: vi.fn(),
        unmarkLines: vi.fn(),
    },
}));

const convertedView = {
    rules: {
        table_id: "items",
        lines_of_table_id: "inv",
        lines_link_field: "invoice",
        converted_at: 1764720000,
        rules: { totals: [] },
        conversion: {
            lines: 3,
            placed: 2,
            no_parent: [{ id: "l3", name: "Lost line" }],
            no_parent_count: 1,
            two_parents_count: 0,
            changed_totals: [{ id: "i1", name: "INV-1", field: "total", old: "5", new: "7" }],
            changed_totals_count: 1,
        },
    },
    lines_now: { lines: 5, no_parent: 2 },
    lines_tables: [],
    link_fields: [
        { name: "invoice", display_name: "Invoice", target_table_id: "inv", single: true },
    ],
};

async function mountDialog(view, tableId = "items", dialog = null) {
    setActivePinia(createPinia());
    appService.getTableRules.mockResolvedValue({ data: view });
    appService.getAllTablesForUser.mockResolvedValue({
        data: [
            { id: "inv", name: "Invoices" },
            { id: "items", name: "Items" },
            { id: "items2", name: "Credits" },
            { id: "tb1", name: "tb1" },
            { id: "tb2", name: "tb2" },
        ],
    });

    const w = mount(TableRulesDialog, {
        props: { open: true, workspaceId: "ws", tableId, tableName: "Items" },
        global: {
            stubs: {
                FormDialog: dialog || {
                    template: `<div><slot /><button data-test="confirm" @click="$emit('confirm')" /></div>`,
                },
            },
        },
        attachTo: dialog ? document.body : undefined,
    });

    await flushPromises();

    return w;
}

describe("TableRulesDialog", () => {
    it("lists what the automatic conversion left for an admin to see", async () => {
        const text = (await mountDialog(convertedView)).text();

        expect(text).toContain("Lines of Invoices (through Invoice).");
        expect(text).toContain("Last conversion");
        expect(text).toMatch(/Converted on .+: 2 of 3 placed\./);
        expect(text).toContain("Now: 5 lines, 2 without a parent.");
        expect(text).toContain("Lost line");
        expect(text).toContain("INV-1: total 5 → 7");
    });

    it("lists the app rules the move to the table left out, and why", async () => {
        const conflict = (kind, app, summary, reason) => ({
            kind,
            app,
            section: "Invoice",
            summary,
            reason,
        });
        const w = await mountDialog({
            rules: {
                table_id: "inv",
                rules: {
                    from_apps: {
                        moved_at: 1764720000,
                        conflicts: [
                            conflict("totals", "Sales", "Total ← SUM(Price)", "differ"),
                            conflict("auto_number", "Quick sale", "Number: Q-0001", "table_kept"),
                        ],
                    },
                },
            },
            lines_tables: [],
            link_fields: [],
        });
        const list = w.find("[data-test='from-apps']").text();

        expect(list).toMatch(
            /Total: Total ← SUM\(Price\)\s*·\s*From app Sales, section Invoice\s*·\s*apps differ/,
        );
        expect(list).toMatch(/Numbering: Number: Q-0001 .*the table's own rule is kept/);
    });

    it("saves a name taken from a field of a table without lines", async () => {
        appService.getTableFieldsForApp.mockResolvedValue({
            data: [{ name: "number", display_name: "Number", field_type: "text" }],
        });
        appService.saveTableRules.mockResolvedValue({
            data: { rules: { table_id: "items", rules: {} }, lines_tables: [], link_fields: [] },
        });
        const w = await mountDialog({
            rules: { table_id: "items", rules: {} },
            lines_tables: [],
            link_fields: convertedView.link_fields,
        });
        const select = w
            .findAllComponents({ name: "BaseSelect" })
            .find((s) => s.props("label") === "Name from field");

        expect(select.props("options").map((o) => o.value)).toEqual(["", "number", "invoice"]);
        select.vm.$emit("update:modelValue", "number");
        await w.find("[data-test='confirm']").trigger("click");

        expect(appService.saveTableRules.mock.calls[0][2].name_from).toEqual({ field: "number" });
    });

    it("unmarks lines without also saving the rules the dialog read before", async () => {
        appService.saveTableRules.mockClear();
        appService.unmarkLines.mockResolvedValue({
            data: { ...convertedView, rules: { ...convertedView.rules, lines_of_table_id: "" } },
        });
        const w = await mountDialog(convertedView, "items", {
            template: `<form @submit.prevent="$emit('confirm')"><slot /></form>`,
        });

        const unmark = w.findAll("button").find((b) => b.text() === "Unmark");

        await unmark.trigger("click");
        await flushPromises();

        expect(appService.unmarkLines).toHaveBeenCalledWith("ws", "items");
        expect(appService.saveTableRules).not.toHaveBeenCalled();
        w.unmount();
    });

    it("shows no report for a table never converted", async () => {
        const text = (
            await mountDialog({
                rules: { table_id: "items", rules: {} },
                lines_tables: [],
                link_fields: convertedView.link_fields,
            })
        ).text();

        expect(text).not.toContain("Last conversion");
        expect(text).not.toContain("App rules that were not moved");
    });

    it("names a parent table's lines", async () => {
        const text = (
            await mountDialog({
                rules: { table_id: "inv", rules: {} },
                lines_tables: [{ table_id: "items", lines_of_table_id: "inv" }],
                link_fields: [],
            })
        ).text();

        expect(text).toContain("Its lines: Items.");
    });

    it("sets a date from a formula on a table without lines, previewed by the server", async () => {
        appService.getTableFieldsForApp.mockResolvedValue({
            data: [
                { name: "f_date", display_name: "Invoice date", field_type: "date" },
                { name: "f_days", display_name: "Payment days", field_type: "number" },
            ],
        });
        appService.saveTableRules.mockResolvedValue({
            data: { rules: { table_id: "items", rules: {} }, lines_tables: [], link_fields: [] },
        });
        appService.previewSetField.mockResolvedValue({
            data: [
                { id: "r1", name: "INV-1", day: "2026-10-02" },
                { id: "r2", name: "INV-2", day: "" },
            ],
        });
        const w = await mountDialog({
            rules: {
                table_id: "items",
                rules: {
                    set_fields: [
                        {
                            field: "due_date",
                            formula: { type: "expression", source: "[f_date] + [f_days]" },
                        },
                    ],
                },
            },
            lines_tables: [],
            link_fields: [],
        });

        expect(w.find("textarea").element.value).toBe("[Invoice date] + [Payment days]");
        await w.find("textarea").setValue('IF([Invoice date] = "", "", [Invoice date] + 1)');
        await w.find("[data-test=set-preview-button]").trigger("click");
        await flushPromises();
        expect(appService.previewSetField).toHaveBeenCalledWith("ws", "items", {
            field: "due_date",
            formula: { type: "expression", source: 'IF([f_date] = "", "", [f_date] + 1)' },
        });
        expect(w.find("[data-test=set-preview]").text()).toMatch(/INV-1: 2026-10-02\s*INV-2: —/);

        await w.find("[data-test=confirm]").trigger("click");
        expect(appService.saveTableRules).toHaveBeenCalledWith("ws", "items", {
            auto_number: null,
            fetch_from: [],
            totals: [],
            name_from: null,
            set_fields: [
                {
                    field: "due_date",
                    formula: { type: "expression", source: 'IF([f_date] = "", "", [f_date] + 1)' },
                },
            ],
        });
    });

    describe("offers only what the server accepts", () => {
        const tableFields = {
            tb1: [
                { name: "nr", display_name: "InvoiceNR", field_type: "text" },
                { name: "note", display_name: "Note", field_type: "text" },
                { name: "amount", display_name: "Amount", field_type: "number" },
                { name: "net", display_name: "Net", field_type: "decimal" },
                { name: "calc", display_name: "Calc", field_type: "calculations" },
                { name: "tb2", display_name: "tb2", field_type: "link" },
                { name: "many", display_name: "Many", field_type: "link" },
                { name: "kind", display_name: "Kind", field_type: "single select" },
            ],
            tb2: [
                { name: "tb1", display_name: "tb1", field_type: "link" },
                { name: "title", display_name: "Title", field_type: "text" },
                { name: "price", display_name: "Price", field_type: "decimal" },
                { name: "doc", display_name: "Doc", field_type: "file" },
            ],
            inv: [
                { name: "net", display_name: "Net", field_type: "decimal" },
                { name: "number", display_name: "Number", field_type: "text" },
                { name: "calc", display_name: "Calc", field_type: "calculations" },
                { name: "paid", display_name: "Paid", field_type: "number" },
            ],
        };
        const select = (w, label) =>
            w.findAllComponents({ name: "BaseSelect" }).find((s) => s.props("label") === label);
        const values = (w, label) =>
            select(w, label)
                .props("options")
                .map((o) => o.value);

        async function mountTb1() {
            appService.getTableFieldsForApp.mockImplementation((_, tableId) =>
                Promise.resolve({ data: tableFields[tableId] || [] }),
            );

            return mountDialog(
                {
                    rules: {
                        table_id: "tb1",
                        rules: {
                            auto_number: { field: "nr", prefix: "INV-", padding: 4 },
                            fetch_from: [{ field: "", link_field: "tb2", col: "" }],
                        },
                    },
                    lines_tables: [],
                    link_fields: [
                        { name: "many", display_name: "Many", target_table_id: "tb2" },
                        {
                            name: "self",
                            display_name: "Parent",
                            target_table_id: "tb1",
                            single: true,
                        },
                        { name: "tb2", display_name: "tb2", target_table_id: "tb2", single: true },
                    ],
                },
                "tb1",
            );
        }

        it("fetches a value through a link to one record into a field no other rule fills", async () => {
            const w = await mountTb1();
            const field = select(w, "Fill field");

            expect(field.props("options").map((o) => o.value)).toEqual(["note", "amount", "net"]);
            expect(field.props("options")[0].label).toBe("Note (Text)");
            expect(select(w, "Through link").props("options")).toEqual([
                { value: "self", label: "Parent (link to table tb1)" },
                { value: "tb2", label: "tb2 (link to table tb2)" },
            ]);
            expect(values(w, "Take value from")).toEqual(["name", "title", "price"]);

            for (const [into, want] of [
                ["note", ["name", "title", "price"]],
                ["net", ["price"]],
                ["amount", []],
            ]) {
                field.vm.$emit("update:modelValue", into);
                await flushPromises();
                expect(values(w, "Take value from")).toEqual(want);
            }

            expect(w.text()).toContain("Fill field");
            expect(w.text()).toContain("Fetched values are copied when the link is picked.");
            expect(w.text()).toContain("Rules apply to rows saved from now on.");
        });

        it("shows each rule its own field when rules saved before the checks fill one field twice", async () => {
            appService.getTableFieldsForApp.mockImplementation((_, tableId) =>
                Promise.resolve({ data: tableFields[tableId] || [] }),
            );

            const w = await mountDialog(
                {
                    rules: {
                        table_id: "tb1",
                        rules: {
                            auto_number: { field: "nr", prefix: "ttt", padding: 4 },
                            fetch_from: [{ field: "nr", link_field: "tb2", col: "title" }],
                        },
                    },
                    lines_tables: [],
                    link_fields: [
                        { name: "tb2", display_name: "tb2", target_table_id: "tb2", single: true },
                    ],
                },
                "tb1",
            );

            expect(values(w, "Number field")).toContain("nr");
            expect(select(w, "Number field").props("modelValue")).toBe("nr");
            expect(values(w, "Fill field")).toContain("nr");
            expect(w.text()).not.toContain("No field is left to fill");
        });

        it("says why Fill field is empty when the numbering holds the only field", async () => {
            appService.getTableFieldsForApp.mockImplementation((_, tableId) =>
                Promise.resolve({
                    data:
                        tableId === "tb1"
                            ? [
                                  { name: "nr", display_name: "Nr", field_type: "text" },
                                  { name: "tb2", display_name: "tb2", field_type: "link" },
                              ]
                            : tableFields[tableId] || [],
                }),
            );

            const w = await mountDialog(
                {
                    rules: {
                        table_id: "tb1",
                        rules: {
                            auto_number: { field: "nr", prefix: "ttt", padding: 4 },
                            fetch_from: [{ field: "", link_field: "tb2", col: "" }],
                        },
                    },
                    lines_tables: [],
                    link_fields: [
                        { name: "tb2", display_name: "tb2", target_table_id: "tb2", single: true },
                    ],
                },
                "tb1",
            );

            expect(values(w, "Fill field")).toEqual([]);
            expect(w.text()).toContain("No field is left to fill");
        });

        it("says why the Through link list is empty when no link takes one record", async () => {
            const w = await mountDialog(
                {
                    rules: {
                        table_id: "tb1",
                        rules: { fetch_from: [{ field: "", link_field: "", col: "" }] },
                    },
                    lines_tables: [],
                    link_fields: [{ name: "many", display_name: "Many", target_table_id: "tb2" }],
                },
                "tb1",
            );

            expect(select(w, "Through link").props("options")).toEqual([]);
            expect(w.text()).toContain("No link to one record of another table yet.");
        });

        it("names a row only from a plain field, a dropdown or a link to one record", async () => {
            const w = await mountTb1();

            expect(values(w, "Name from field")).toEqual([
                "",
                "nr",
                "note",
                "amount",
                "net",
                "kind",
                "self",
                "tb2",
            ]);
        });

        it("offers no link to the table itself as its parent", async () => {
            const w = await mountTb1();

            expect(values(w, "These rows are lines of")).toEqual(["many", "tb2"]);
            expect(select(w, "These rows are lines of").props("options")[1].label).toBe(
                "tb2 (through tb2)",
            );
        });

        it("offers no link to its own lines table, and says what to add when no link is left", async () => {
            appService.getTableFieldsForApp.mockImplementation((_, tableId) =>
                Promise.resolve({ data: tableFields[tableId] || [] }),
            );

            const w = await mountDialog(
                {
                    rules: { table_id: "tb1", rules: {} },
                    lines_tables: [{ table_id: "tb2", link_field: "tb1" }],
                    link_fields: [
                        { name: "tb2", display_name: "tb2", target_table_id: "tb2", single: false },
                    ],
                },
                "tb1",
            );

            expect(select(w, "These rows are lines of")).toBeUndefined();
            expect(w.text()).toContain("this table needs its own link field to that table");
            expect(w.text()).not.toContain("Preview");
            expect(w.text()).toContain("No link to one record of another table yet.");
            expect(w.findAll("button").filter((b) => b.text() === "Add")).toHaveLength(2);
        });

        it("totals into a number from the lines table chosen", async () => {
            appService.getTableFieldsForApp.mockImplementation((_, tableId) =>
                Promise.resolve({ data: tableFields[tableId] || [] }),
            );
            appService.saveTableRules.mockResolvedValue({
                data: { rules: { table_id: "inv", rules: {} }, lines_tables: [], link_fields: [] },
            });
            const w = await mountDialog(
                {
                    rules: {
                        table_id: "inv",
                        rules: {
                            totals: [
                                {
                                    target_field: "net",
                                    lines_table_id: "items",
                                    source_field: "a",
                                    op: "SUM",
                                },
                            ],
                        },
                    },
                    lines_tables: [
                        { table_id: "items", lines_of_table_id: "inv" },
                        { table_id: "items2", lines_of_table_id: "inv" },
                    ],
                    link_fields: [],
                },
                "inv",
            );

            expect(values(w, "Total field")).toEqual(["net", "paid"]);
            expect(select(w, "Lines table").props("options")).toEqual([
                { value: "items", label: "Items" },
                { value: "items2", label: "Credits" },
            ]);

            select(w, "Lines table").vm.$emit("update:modelValue", "items2");
            await w.find("[data-test='confirm']").trigger("click");
            expect(appService.saveTableRules.mock.lastCall[2].totals).toEqual([
                { target_field: "net", lines_table_id: "items2", source_field: "a", op: "SUM" },
            ]);
        });

        it("sends no totals over a table that is no longer its lines", async () => {
            appService.saveTableRules.mockResolvedValue({
                data: { rules: { table_id: "inv", rules: {} }, lines_tables: [], link_fields: [] },
            });
            const w = await mountDialog(
                {
                    rules: {
                        table_id: "inv",
                        rules: {
                            totals: [
                                {
                                    target_field: "net",
                                    lines_table_id: "items",
                                    source_field: "a",
                                    op: "SUM",
                                },
                            ],
                        },
                    },
                    lines_tables: [],
                    link_fields: [],
                },
                "inv",
            );

            await w.find("[data-test='confirm']").trigger("click");
            expect(appService.saveTableRules.mock.lastCall[2].totals).toEqual([]);
        });
    });
});
