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
    link_fields: [{ name: "invoice", display_name: "Invoice", target_table_id: "inv" }],
};

async function mountDialog(view) {
    setActivePinia(createPinia());
    appService.getTableRules.mockResolvedValue({ data: view });
    appService.getAllTablesForUser.mockResolvedValue({
        data: [
            { id: "inv", name: "Invoices" },
            { id: "items", name: "Items" },
        ],
    });

    const w = mount(TableRulesDialog, {
        props: { open: true, workspaceId: "ws", tableId: "items", tableName: "Items" },
        global: {
            stubs: {
                FormDialog: {
                    template: `<div><slot /><button data-test="confirm" @click="$emit('confirm')" /></div>`,
                },
            },
        },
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
});
