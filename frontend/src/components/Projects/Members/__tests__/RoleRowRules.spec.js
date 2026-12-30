// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import RoleRowRules from "@/components/Projects/Members/RoleRowRules.vue";
import workspaceService from "@/services/workspaceService";
import { t } from "@/i18n/index.js";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTableLinkFieldsForRoleEditor: vi.fn(),
        getLinkedRecordsLite: vi.fn(),
    },
}));

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

describe("RoleRowRules", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.useFakeTimers();
        setActivePinia(createPinia());
        workspaceService.getTableLinkFieldsForRoleEditor.mockResolvedValue({ data: [] });
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    it("names a table by its shown name, its name, or else its id", async () => {
        const w = mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [
                    {
                        id: "t1",
                        name: "Clients",
                        display_name: { String: "Customers", Valid: true },
                    },
                    { id: "t2", name: "Orders", display_name: { String: "", Valid: false } },
                ],
                modelValue: [
                    { table_id: "t1", field_name: "", record_id: "r1" },
                    { table_id: "t2", field_name: "", record_id: "r2" },
                    { table_id: "gone", field_name: "", record_id: "r3" },
                ],
            },
        });

        await flushPromises();

        const shown = w.findAll("span.font-medium.text-gray-900").map((s) => s.text());

        expect(shown).toEqual(["Customers", "Orders", "gone"]);
    });

    it("shows the records of the latest search when an earlier one answers late", async () => {
        const slow = deferred();

        workspaceService.getLinkedRecordsLite.mockImplementation((_ws, _table, params) => {
            if (params.q === "a") return slow.promise;

            return Promise.resolve({ data: [{ id: params.q || "initial", name: params.q }] });
        });

        const w = mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Clients" }],
                modelValue: [{ table_id: "t1", field_name: "", record_id: "r1" }],
            },
        });

        await flushPromises();

        const edit = w
            .findAll("button")
            .find((b) => b.text().includes(t.value("projects.create_role.row_rules.edit")));

        await edit.trigger("click");
        await vi.runAllTimersAsync();

        const search = w.find("input[type='search']");

        await search.setValue("a");
        await vi.advanceTimersByTimeAsync(250);
        await search.setValue("ab");
        await vi.advanceTimersByTimeAsync(250);
        await flushPromises();

        slow.resolve({ data: [{ id: "a", name: "a" }] });
        await flushPromises();

        const shown = w.findAll("label span").map((s) => s.text());

        expect(shown).toEqual(["ab"]);
    });

    it("shows the records of the table as the first choice of a new rule", async () => {
        workspaceService.getLinkedRecordsLite.mockResolvedValue({ data: [] });

        const w = mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Clients" }],
                modelValue: [],
            },
        });

        await flushPromises();
        await w
            .findAll("button")
            .find((b) => b.text().includes(t.value("projects.create_role.row_rules.add")))
            .trigger("click");
        await vi.runAllTimersAsync();

        const field = w.findAll("select")[1];

        expect(field.element.selectedOptions[0].text.trim()).toBe(
            t.value("projects.create_role.row_rules.records_of_table"),
        );
    });

    it("names a rule's records in pages the server accepts", async () => {
        const ids = Array.from({ length: 250 }, (_, i) => `r${i}`);

        workspaceService.getLinkedRecordsLite.mockResolvedValue({ data: [] });

        mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Clients" }],
                modelValue: ids.map((id) => ({ table_id: "t1", field_name: "", record_id: id })),
            },
        });

        await flushPromises();

        const asked = workspaceService.getLinkedRecordsLite.mock.calls.map(
            ([, , params]) => params.ids.split(",").length,
        );

        expect(asked).toEqual([200, 50]);
    });

    it("lists a rule's records by name, and by id only for one that is gone", async () => {
        workspaceService.getTableLinkFieldsForRoleEditor.mockResolvedValue({
            data: [{ name: "ord", display_name: "Order", linked_table_id: "orders" }],
        });
        workspaceService.getLinkedRecordsLite.mockResolvedValue({
            data: [{ id: "r1", name: "Order 1" }],
        });

        const w = mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "lines", name: "Lines" }],
                modelValue: [
                    { table_id: "lines", field_name: "ord", record_id: "r1" },
                    { table_id: "lines", field_name: "ord", record_id: "gone" },
                ],
            },
        });

        await flushPromises();

        expect(w.text()).toContain("Order: Order 1, gone");
    });

    it("loads the next records of the search on Load more, and offers it only while more exist", async () => {
        const all = Array.from({ length: 70 }, (_, i) => ({ id: `c${i}`, name: `Customer ${i}` }));

        workspaceService.getLinkedRecordsLite.mockImplementation((_ws, _table, params) => {
            const offset = params.offset || 0;

            return Promise.resolve({ data: all.slice(offset, offset + params.limit) });
        });

        const w = mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Customers" }],
                modelValue: [],
            },
        });
        const loadMore = () =>
            w.findAll("button").find((b) => b.text() === t.value("projects.kanban_view.load_more"));

        await flushPromises();
        await w
            .findAll("button")
            .find((b) => b.text().includes(t.value("projects.create_role.row_rules.add")))
            .trigger("click");
        await vi.runAllTimersAsync();

        expect(w.findAll("label input[type='checkbox']")).toHaveLength(50);

        await loadMore().trigger("click");
        await flushPromises();

        const shown = w.findAll("label span").map((s) => s.text());

        expect(shown).toHaveLength(70);
        expect(new Set(shown).size).toBe(70);
        expect(shown.at(-1)).toBe("Customer 69");
        expect(workspaceService.getLinkedRecordsLite).toHaveBeenLastCalledWith(
            "ws",
            "t1",
            expect.objectContaining({ q: "", offset: 50 }),
        );
        expect(loadMore()).toBeUndefined();
    });

    it("drops the next records of a search once a newer search has started", async () => {
        const all = Array.from({ length: 70 }, (_, i) => ({ id: `c${i}`, name: `Customer ${i}` }));
        const slow = deferred();

        workspaceService.getLinkedRecordsLite.mockImplementation((_ws, _table, params) => {
            if (params.offset === 50) return slow.promise;

            const found = all.filter((record) => record.name.includes(params.q));

            return Promise.resolve({ data: found.slice(0, params.limit) });
        });

        const w = mount(RoleRowRules, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Customers" }],
                modelValue: [],
            },
        });

        await flushPromises();
        await w
            .findAll("button")
            .find((b) => b.text().includes(t.value("projects.create_role.row_rules.add")))
            .trigger("click");
        await vi.runAllTimersAsync();

        await w
            .findAll("button")
            .find((b) => b.text() === t.value("projects.kanban_view.load_more"))
            .trigger("click");
        await w.find("input[type='search']").setValue("Customer 6");
        await vi.advanceTimersByTimeAsync(250);
        await flushPromises();

        slow.resolve({ data: all.slice(50, 70) });
        await flushPromises();

        const shown = w.findAll("label span").map((s) => s.text());

        expect(shown).toEqual(["Customer 6", ...all.slice(60, 70).map((record) => record.name)]);
    });
});
