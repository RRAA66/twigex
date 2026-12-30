// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useWorkspaceStore } from "@/store/workspaces";
import workspaceService from "@/services/workspaceService";
import { useProjectRealtime } from "../useProjectRealtime";
import { RELOAD_MAX_WAIT_MS, RELOAD_QUIET_MS } from "../realtime/coalescedReload";

let deliver;
let router;

vi.mock("@/js/websocket", () => ({
    onProjectChange: (listener) => {
        deliver = listener;

        return () => {};
    },
    onReconnect: () => () => {},
}));

// A change as the server sends it for the open workspace, from another tab.
const change = (fields) => ({ workspace_id: "w1", origin_client_id: "other-tab", ...fields });

async function setup() {
    const pinia = createPinia();

    setActivePinia(pinia);
    router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/p/:id/grid/:tid/view/:fid?",
                name: "grid-view",
                component: { template: "<div/>" },
            },
            {
                path: "/p/:id/project-folder/:fid?",
                name: "project-folder",
                component: { template: "<div/>" },
            },
            { path: "/:pathMatch(.*)*", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/w1/grid/t1/view/v1");
    await router.isReady();

    const Host = defineComponent({ setup: () => useProjectRealtime(), template: "<div/>" });

    mount(Host, { global: { plugins: [pinia, router] } });

    return useWorkspaceStore();
}

// One change of each kind the composable hands to a different file, so a
// handler that is not wired up shows here rather than when that change
// arrives in the app.
describe("useProjectRealtime", () => {
    let store;

    beforeEach(async () => {
        store = await setup();
    });

    it("takes a deleted task off the grid page", () => {
        store.setTableData([{ id: "a" }, { id: "b" }]);
        deliver(change({ type: "task_deleted", table_id: "t1", task: { id: "a" } }));

        expect(store.getTableData.map((r) => r.id)).toEqual(["b"]);
    });

    it("recounts the grid when another tab deletes a task", () => {
        store.setTableData([{ id: "a" }]);
        deliver(change({ type: "task_deleted", table_id: "t1", task: { id: "a" } }));

        expect(store.getGridCountToken).toBe(1);
    });

    it("recounts the grid when another tab creates a task", async () => {
        store.setTableData([]);
        deliver(change({ type: "task_created", table_id: "t1", task: { id: "a" } }));
        await flushPromises();

        expect(store.getTableData.map((r) => r.id)).toEqual(["a"]);
        expect(store.getGridCountToken).toBe(1);
    });

    it("recounts a filtered grid when another tab changes a task off this page", async () => {
        store.setTableData([]);
        store.setFilterActive(true);
        store.setSavedGroups([{ conditions: [{ field: "status" }] }]);
        vi.spyOn(workspaceService, "taskMatchesFilter").mockResolvedValue({
            data: { matches: false },
        });
        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "elsewhere" } }));
        await flushPromises();

        expect(store.getGridCountToken).toBe(1);
    });

    it("recounts an unfiltered grid, whose footer totals it, for a task off this page", async () => {
        store.setTableData([{ id: "a" }]);
        deliver(
            change({ type: "task_updated", table_id: "t1", task: { id: "elsewhere", qty: 3 } }),
        );
        await flushPromises();

        expect(store.getGridCountToken).toBe(1);
    });

    it("does not recount an unfiltered grid for a changed task", async () => {
        store.setTableData([{ id: "a" }]);
        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "a", name: "x" } }));
        await flushPromises();

        expect(store.getGridCountToken).toBe(0);
    });

    it("takes only the calculations from its own task change, as a picked link changes them", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([
            { name: "name", header_usage: "text" },
            { name: "customer", header_usage: "link" },
            { name: "city", header_usage: "calculations" },
        ]);
        store.setTableData([{ id: "a", name: "typing", customer: [{ id: "c1" }], city: "" }]);
        deliver(
            change({
                type: "task_updated",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "a", name: "saved", customer: [], city: "Riga" },
            }),
        );

        expect(store.getTableData[0]).toEqual({
            id: "a",
            name: "typing",
            customer: [{ id: "c1" }],
            city: "Riga",
        });
    });

    it("keeps the grid's own row object when its own change arrives before the save answers", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([
            { name: "qty", header_usage: "number" },
            { name: "amount", header_usage: "calculations" },
        ]);
        store.setTableData([{ id: "a", qty: 2, amount: 20 }]);
        const row = store.getTableData[0];

        deliver(
            change({
                type: "task_updated",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "a", qty: 5, amount: 50 },
            }),
        );
        row.qty = 5;

        expect(store.getTableData[0]).toEqual({ id: "a", qty: 5, amount: 50 });
    });

    it("takes a task this tab deleted in another table out of the grid's links, in place", () => {
        store.setConnectionID("tab-1");
        store.setTableData([{ id: "c1", sold: [{ id: "l1" }, { id: "l2" }] }]);
        const row = store.getTableData[0];

        deliver(
            change({
                type: "task_deleted",
                table_id: "t2",
                origin_client_id: "tab-1",
                task: { id: "l1" },
            }),
        );

        expect(store.getTableData[0]).toBe(row);
        expect(row.sold).toEqual([{ id: "l2" }]);
        expect(store.patchedRows.c1).toBe(1);
        expect(store.getGridCountToken).toBe(0);
    });

    it.each([
        ["this tab", "tab-1"],
        ["another tab", "other-tab"],
    ])("takes a task %s deleted out of the open record's links", (_, origin) => {
        store.setConnectionID("tab-1");
        store.setSelectedItem({ id: "c1", orders: [{ id: "o1" }, { id: "o2" }] });
        deliver(
            change({
                type: "task_deleted",
                table_id: "t2",
                origin_client_id: origin,
                task: { id: "o1" },
            }),
        );

        expect(store.getSelectedItem).toEqual({ id: "c1", orders: [{ id: "o2" }] });
    });

    it("renames an option in this tab's cells when this tab renamed it in the option dialog", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([{ name: "status", linked_id: "opts" }]);
        store.setTableData([{ id: "r1", status: { id: "o1", name: "Open" } }]);

        deliver(
            change({
                type: "task_updated",
                table_id: "opts",
                origin_client_id: "tab-1",
                task: { id: "o1", name: "Started" },
            }),
        );

        expect(store.getTableData[0].status.name).toBe("Started");
    });

    it("keeps the grid's own row object when its own change to the row's parent arrives before the save answers", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([
            { name: "qty", header_usage: "number" },
            { name: "order", linked_id: "orders" },
        ]);
        store.setTableData([{ id: "l1", qty: 2, order: { id: "o1", name: "Order 1" } }]);
        const row = store.getTableData[0];

        deliver(
            change({
                type: "task_updated",
                table_id: "orders",
                origin_client_id: "tab-1",
                task: { id: "o1", name: "Order 1b" },
            }),
        );
        row.qty = 5;

        expect(store.getTableData[0]).toEqual({
            id: "l1",
            qty: 5,
            order: { id: "o1", name: "Order 1b" },
        });
        expect(store.patchedRows.l1).toBe(1);
    });

    it("leaves the grid's own delete to the grid", () => {
        store.setConnectionID("tab-1");
        store.setTableData([{ id: "b" }]);
        deliver(
            change({
                type: "task_deleted",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "a" },
            }),
        );

        expect(store.getTableData.map((r) => r.id)).toEqual(["b"]);
        expect(store.getGridCountToken).toBe(0);
    });

    it("shows every calculation of its own change in a pane opened from a linked record", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([{ name: "invoices", header_usage: "link" }]);
        store.setTableData([{ id: "c1", invoices: [{ id: "i9" }] }]);
        store.setTableID("t2");
        store.setFullViewHeaders([
            { name: "qty", header_usage: "number" },
            { name: "amount", header_usage: "calculations" },
            { name: "vat", header_usage: "calculations" },
            { name: "total", header_usage: "calculations" },
        ]);
        store.setSelectedItem({ id: "i9", qty: 8, amount: 106.05, vat: 22.27, total: 128.32 });
        deliver(
            change({
                type: "task_updated",
                table_id: "t2",
                origin_client_id: "tab-1",
                task: { id: "i9", qty: 8, amount: 121.2, vat: 25.45, total: 146.65 },
            }),
        );

        expect(store.getSelectedItem).toEqual({
            id: "i9",
            qty: 8,
            amount: 121.2,
            vat: 25.45,
            total: 146.65,
        });
        expect(store.getTableData[0]).toEqual({ id: "c1", invoices: [{ id: "i9" }] });
    });

    it("recounts the grid when a task leaves what this user may see", () => {
        store.setTableData([{ id: "a" }, { id: "b" }]);
        deliver(change({ type: "task_unassigned", table_id: "t1", task_id: "a" }));

        expect(store.getTableData.map((r) => r.id)).toEqual(["b"]);
        expect(store.getGridCountToken).toBe(1);
    });

    it("does not recount for a task in another table", () => {
        deliver(change({ type: "task_deleted", table_id: "t2", task: { id: "a" } }));

        expect(store.getGridCountToken).toBe(0);
    });

    it("puts a field's new formula on the table's headers", () => {
        store.setTableHeaders([{ name: "c1" }, { name: "c2" }]);
        deliver(
            change({
                type: "field_formula_updated",
                table_id: "t1",
                field_name: "c1",
                formula: { name: "SUM" },
            }),
        );

        expect(store.getTableHeaders[0].formula).toEqual({ name: "SUM" });
        expect(store.getTableHeaders[1].formula).toBeUndefined();
    });

    it("shows a renamed field in this view unless the view named the column", () => {
        store.setTableHeaders([
            { name: "c1", display_name: "Old" },
            { name: "c2", display_name: "Mine", view_label: "Mine" },
        ]);
        deliver(
            change({
                type: "field_renamed",
                table_id: "t1",
                field_name: "c1",
                display_name: "New",
            }),
        );
        deliver(
            change({
                type: "field_renamed",
                table_id: "t1",
                field_name: "c2",
                display_name: "New",
            }),
        );

        expect(store.getTableHeaders.map((h) => h.display_name)).toEqual(["New", "Mine"]);
    });

    it("reads the open table again once its stored values are refreshed", () => {
        vi.useFakeTimers();
        const before = store.getGridReloadToken;

        deliver(change({ type: "stored_values_refreshed", table_id: "t2", fields: ["c1"] }));
        vi.advanceTimersByTime(RELOAD_QUIET_MS);
        expect(store.getGridReloadToken).toBe(before);

        deliver(change({ type: "stored_values_refreshed", table_id: "t1", fields: ["c1"] }));
        vi.advanceTimersByTime(RELOAD_QUIET_MS);
        expect(store.getGridReloadToken).toBe(before + 1);
        vi.useRealTimers();
    });

    it("reads the open table once for a burst of refreshes", () => {
        vi.useFakeTimers();
        const before = store.getGridReloadToken;

        for (let i = 0; i < 20; i++) {
            deliver(change({ type: "stored_values_refreshed", table_id: "t1", fields: [] }));
            vi.advanceTimersByTime(100);
        }

        expect(store.getGridReloadToken).toBe(before);

        vi.advanceTimersByTime(RELOAD_QUIET_MS);
        expect(store.getGridReloadToken).toBe(before + 1);
        vi.useRealTimers();
    });

    it("still reads the open table while a burst of refreshes goes on", () => {
        vi.useFakeTimers();
        const before = store.getGridReloadToken;

        for (let i = 0; i < 100; i++) {
            deliver(change({ type: "stored_values_refreshed", table_id: "t1", fields: [] }));
            vi.advanceTimersByTime(200);
        }

        expect(store.getGridReloadToken - before).toBe((100 * 200) / RELOAD_MAX_WAIT_MS);
        vi.useRealTimers();
    });

    it("reads a grid sorted on a field again when a change moves that field", async () => {
        vi.useFakeTimers();
        store.setSortActive(true);
        store.setSortOptions([{ field: "total", direction: "asc" }]);
        store.setTableData([{ id: "a", total: 10, name: "A" }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "a", name: "B" } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);
        expect(store.getGridReloadToken).toBe(before);

        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "a", total: 50 } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);
        expect(store.getGridReloadToken).toBe(before + 1);
        vi.useRealTimers();
    });

    it("reads a sorted grid again when this tab's own change moves the sorted field", () => {
        vi.useFakeTimers();
        store.setConnectionID("tab-1");
        store.setSortActive(true);
        store.setSortOptions([{ field: "total", direction: "asc" }]);
        store.setTableHeaders([{ name: "total", header_usage: "calculations" }]);
        store.setTableData([{ id: "a", total: 10 }]);
        const before = store.getGridReloadToken;

        deliver(
            change({
                type: "task_updated",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "a", total: 50 },
            }),
        );
        vi.advanceTimersByTime(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        vi.useRealTimers();
    });

    it("reads the shown page again, not the first, when a change moves the sorted field", async () => {
        vi.useFakeTimers();
        store.setSortActive(true);
        store.setSortOptions([{ field: "total", direction: "asc" }]);
        store.gridPage = 3;
        store.setTableData([{ id: "a", total: 10 }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "a", total: 50 } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        expect(store.gridReloadPage).toBe(3);
        vi.useRealTimers();
    });

    it("reads the shown page again once when changes may move rows from another page into it", async () => {
        vi.useFakeTimers();
        store.setSortActive(true);
        store.setSortOptions([{ field: "qty", direction: "asc" }]);
        store.gridPage = 2;
        store.setTableData([{ id: "c", qty: 50 }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "a", qty: 125 } }));
        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "b", qty: 90 } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        expect(store.gridReloadPage).toBe(2);
        vi.useRealTimers();
    });

    it("leaves a later page alone for a change to a row of another page that the sort does not read", async () => {
        vi.useFakeTimers();
        store.setSortActive(true);
        store.setSortOptions([{ field: "qty", direction: "asc" }]);
        store.gridPage = 2;
        store.setTableData([{ id: "c", qty: 50 }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_updated", table_id: "t1", task: { id: "a", note: "x" } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before);
        vi.useRealTimers();
    });

    it("reads a later page again once when other tabs add and delete rows that shift it", async () => {
        vi.useFakeTimers();
        store.gridPage = 2;
        store.setTableData([{ id: "c" }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_created", table_id: "t1", task: { id: "a" } }));
        deliver(change({ type: "task_deleted", table_id: "t1", task: { id: "x" } }));
        deliver(change({ type: "task_created", table_id: "t1", task: { id: "b" } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        expect(store.gridReloadPage).toBe(2);
        expect(store.getTableData.map((r) => r.id)).toEqual(["c"]);
        vi.useRealTimers();
    });

    it("reads a later page again when a row leaves the rows the user may see", async () => {
        vi.useFakeTimers();
        store.gridPage = 2;
        store.setTableData([{ id: "c" }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_unassigned", table_id: "t1", task_id: "a" }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        expect(store.gridReloadPage).toBe(2);
        vi.useRealTimers();
    });

    it("adds another tab's new row to the first page without reading it again", async () => {
        vi.useFakeTimers();
        store.setTableData([{ id: "c" }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_created", table_id: "t1", task: { id: "a" } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before);
        expect(store.getTableData.map((r) => r.id)).toEqual(["c", "a"]);
        vi.useRealTimers();
    });

    it("fills a full first page again from the next when this tab deletes one of its rows", async () => {
        vi.useFakeTimers();
        store.setConnectionID("tab-1");
        store.setTableData(Array.from({ length: 99 }, (_, i) => ({ id: `r${i}` })));
        const before = store.getGridReloadToken;

        deliver(
            change({
                type: "task_deleted",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "gone" },
            }),
        );
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        expect(store.gridReloadPage).toBe(1);
        vi.useRealTimers();
    });

    it("fills a full first page again when another tab deletes one of its rows, and leaves a short one alone", async () => {
        vi.useFakeTimers();
        store.setTableData(Array.from({ length: 100 }, (_, i) => ({ id: `r${i}` })));
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_deleted", table_id: "t1", task: { id: "r5" } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getTableData).toHaveLength(99);
        expect(store.getGridReloadToken).toBe(before + 1);

        store.setTableData([{ id: "a" }, { id: "b" }]);
        deliver(change({ type: "task_deleted", table_id: "t1", task: { id: "a" } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getTableData.map((r) => r.id)).toEqual(["b"]);
        expect(store.getGridReloadToken).toBe(before + 1);
        vi.useRealTimers();
    });

    it("reads a sorted first page again to put a new row in its place", async () => {
        vi.useFakeTimers();
        store.setSortActive(true);
        store.setSortOptions([{ field: "qty", direction: "asc" }]);
        store.setTableData([{ id: "c", qty: 5 }]);
        const before = store.getGridReloadToken;

        deliver(change({ type: "task_created", table_id: "t1", task: { id: "a", qty: 1 } }));
        await vi.advanceTimersByTimeAsync(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        expect(store.gridReloadPage).toBe(1);
        expect(store.getTableData.map((r) => r.id)).toEqual(["c"]);
        vi.useRealTimers();
    });

    it("shows on this tab a value its own change had the table's rules fill in", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([
            { name: "product", header_usage: "link" },
            { name: "price", header_usage: "decimal", read_only: true },
            { name: "note", header_usage: "text" },
        ]);
        store.setTableData([{ id: "a", product: ["p1"], price: 4.5, note: "typed" }]);

        deliver(
            change({
                type: "task_updated",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "a", product: ["p2"], price: 12, note: "old" },
            }),
        );

        expect(store.getTableData[0].price).toBe(12);
        expect(store.getTableData[0].note).toBe("typed");
    });

    it("shows on this tab the name its own change had the table's rule give an unnamed row", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([
            { name: "name", header_usage: "text", named_by_rule: true },
            { name: "product", header_usage: "link" },
        ]);
        store.setTableData([
            { id: "a", name: "", product: [] },
            { id: "b", name: "typed", product: [] },
        ]);
        store.setSelectedItem({ id: "a", name: "", product: [] });

        for (const id of ["a", "b"]) {
            deliver(
                change({
                    type: "task_updated",
                    table_id: "t1",
                    origin_client_id: "tab-1",
                    task: { id, name: "Item 04", product: ["p4"] },
                }),
            );
        }

        expect(store.getTableData[0].name).toBe("Item 04");
        expect(store.getSelectedItem.name).toBe("Item 04");
        expect(store.getTableData[1].name).toBe("typed");
    });

    it("reads a sorted grid again for this tab's own change even when the save has already put the value in the row", () => {
        vi.useFakeTimers();
        store.setConnectionID("tab-1");
        store.setSortActive(true);
        store.setSortOptions([{ field: "qty", direction: "asc" }]);
        store.setTableData([{ id: "a", qty: 5 }]);
        const before = store.getGridReloadToken;

        deliver(
            change({
                type: "task_updated",
                table_id: "t1",
                origin_client_id: "tab-1",
                task: { id: "a", qty: 5 },
            }),
        );
        vi.advanceTimersByTime(RELOAD_QUIET_MS);

        expect(store.getGridReloadToken).toBe(before + 1);
        vi.useRealTimers();
    });

    it("takes a deleted view out of the view menu", () => {
        store.setViewTypes([{ id: "v2" }, { id: "v3" }]);
        deliver(change({ type: "DELETE_VIEW", table_id: "t1", delete_id: "v2" }));

        expect(store.getViewTypes.map((v) => v.id)).toEqual(["v3"]);
    });

    it("shows the new name of a view another tab renamed", () => {
        store.setViewTypes([
            { id: "v2", name: "Old" },
            { id: "v3", name: "Other" },
        ]);
        deliver(change({ type: "VIEW_RENAMED", table_id: "t1", view_id: "v2", name: "New" }));

        expect(store.getViewTypes.map((v) => v.name)).toEqual(["New", "Other"]);
    });

    it("moves a card another tab moved on the open board", () => {
        store.setKanbanTaskList([
            { id: "todo", tasks: [{ id: "a" }] },
            { id: "done", tasks: [] },
        ]);
        deliver(
            change({
                type: "KANBAN_CARD_MOVED",
                table_id: "t1",
                view_id: "v1",
                task_id: "a",
                column: "done",
                after_id: "",
            }),
        );

        expect(store.getKanbanTaskList.map((c) => c.tasks.map((t) => t.id))).toEqual([[], ["a"]]);
    });

    it("shows a table icon another tab chose", () => {
        store.setWorkspaceFolders([{ id: "f1", isFolder: true, children: [{ id: "t1" }] }]);
        deliver(change({ type: "UPDATE_TABLE_ICON", data: { id: "t1", icon: "StarIcon" } }));

        expect(store.getWorkspaceFolders[0].children[0].icon).toBe("StarIcon");
    });

    it("renames a folder in the navigation", async () => {
        store.setWorkspaceFolders([{ id: "f1", name: "Old" }]);
        deliver(change({ type: "UPDATE_FOLDER_NAME", folder_id: "f1", data: { name: "New" } }));
        await flushPromises();

        expect(store.getWorkspaceFolders[0].name).toBe("New");
    });

    it("removes a deleted folder but not a table with its id", () => {
        store.setWorkspaceFolders([
            { id: "f1", isFolder: true, children: [] },
            { id: "f2", isFolder: true, children: [] },
        ]);
        deliver(change({ type: "DELETE_FOLDER", folder_id: "f1" }));

        expect(store.getWorkspaceFolders.map((f) => f.id)).toEqual(["f2"]);
    });

    it("takes a table another tab deleted off the list and leaves it when it is open", async () => {
        store.setWorkspaceTables([{ id: "t1" }, { id: "t2" }]);
        deliver(change({ type: "DELETE_TABLE", delete_id: "t1" }));
        await flushPromises();

        expect(store.getWorkspaceTables.map((t) => t.id)).toEqual(["t2"]);
        expect(router.currentRoute.value.name).toBe("project-folder");
        expect(router.currentRoute.value.params.id).toBe("w1");
    });

    it("leaves a deleted table for the workspace's root folder, which lists the other tables", async () => {
        store.setWorkspaceTables([{ id: "t1" }, { id: "t2" }]);
        deliver(change({ type: "DELETE_TABLE", delete_id: "t1" }));
        await flushPromises();

        expect(router.currentRoute.value.params.fid).toBe("w1");
    });

    it("stays on the open table when another table is deleted", async () => {
        store.setWorkspaceTables([{ id: "t1" }, { id: "t2" }]);
        deliver(change({ type: "DELETE_TABLE", delete_id: "t2" }));
        await flushPromises();

        expect(store.getWorkspaceTables.map((t) => t.id)).toEqual(["t1"]);
        expect(router.currentRoute.value.path).toBe("/p/w1/grid/t1/view/v1");
    });

    it("marks a field single-link from another tab's change", () => {
        store.setTableHeaders([{ name: "customer", single_link: false }, { name: "amount" }]);
        deliver(
            change({
                type: "FIELD_SINGLE_LINK_UPDATED",
                table_id: "t1",
                field: "customer",
                single_link: true,
            }),
        );

        expect(store.getTableHeaders[0].single_link).toBe(true);
        expect(store.getTableHeaders[1].single_link).toBeUndefined();
    });

    it("ignores its own FIELD_SINGLE_LINK_UPDATED echo", () => {
        store.setConnectionID("tab-1");
        store.setTableHeaders([{ name: "customer", single_link: false }]);
        deliver(
            change({
                type: "FIELD_SINGLE_LINK_UPDATED",
                table_id: "t1",
                field: "customer",
                single_link: true,
                origin_client_id: "tab-1",
            }),
        );

        expect(store.getTableHeaders[0].single_link).toBe(false);
    });

    it("ignores changes to another workspace", () => {
        store.setTableData([{ id: "a" }]);
        deliver(
            change({ type: "task_deleted", workspace_id: "w2", table_id: "t1", task: { id: "a" } }),
        );

        expect(store.getTableData.map((r) => r.id)).toEqual(["a"]);
    });
});
