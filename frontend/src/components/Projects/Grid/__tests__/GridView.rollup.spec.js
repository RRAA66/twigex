// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import FieldEditorPopover from "@/components/Projects/Grid/FieldEditorPopover.vue";
import { useUserStore } from "@/store/user";
import { useWorkspaceStore } from "@/store/workspaces";
import workspaceService from "@/services/workspaceService";

const headers = [
    { name: "name", header_type: "TEXT", header_usage: "text" },
    { name: "total", header_type: "DECIMAL", header_usage: "calculations" },
].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));

vi.mock("@/services/workspaceService", () => {
    const calls = {
        getWorkspaceTables: vi.fn(() =>
            Promise.resolve({
                data: [{ id: "t1", headers, options: [{ id: "v1" }], views: [] }],
            }),
        ),
        getFilteredTableData: vi.fn((req) => {
            if (req.footer_only) return Promise.resolve({ data: { totals: {} } });
            if (req.count_only) return Promise.resolve({ data: { total: 1, root_total: 1 } });

            return Promise.resolve({
                data: {
                    data_base: [{ id: "r1", name: "A", total: "12.50", orders: "3", lines: "4" }],
                    headers,
                },
            });
        }),
    };

    return {
        default: new Proxy(calls, {
            get: (target, name) => target[name] || (() => Promise.resolve({ data: [] })),
        }),
    };
});
globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

async function mountGrid() {
    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/p/:id/grid/:tid/view/:fid?",
                name: "grid-view",
                component: { template: "<div/>" },
            },
        ],
    });

    await router.push("/p/w1/grid/t1/view/v1");
    await router.isReady();
    const GridView = (await import("@/components/Projects/Grid/GridView.vue")).default;
    const w = mount(GridView, {
        props: { isDialog: false, tableHeaders: [], tableData: [], columnWidths: [] },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await vi.waitFor(() => expect(w.text()).toContain("12.50"), { timeout: 5000 });

    return w;
}

const pageReads = () =>
    workspaceService.getFilteredTableData.mock.calls.filter(
        ([req]) => !req.footer_only && !req.count_only,
    ).length;

it("reads the rows again once a Linked-rows column is made, so it shows its values", async () => {
    const w = await mountGrid();
    const before = pageReads();

    w.findComponent(FieldEditorPopover).vm.$emit("created", {
        name: "orders",
        header_type: "DECIMAL",
        header_usage: "calculations",
        formula: { type: "rollup", name: "ROLLUP" },
    });
    await flushPromises();

    await vi.waitFor(() => expect(pageReads()).toBe(before + 1), { timeout: 5000 });
    w.unmount();
}, 30000);

it("fills a second new Linked-rows column too, not only the first", async () => {
    const w = await mountGrid();
    const editor = w.findComponent(FieldEditorPopover);
    const rollup = (name) => ({
        name,
        header_type: "DECIMAL",
        header_usage: "calculations",
        formula: { type: "rollup", name: "ROLLUP" },
    });

    editor.vm.$emit("created", rollup("orders"));
    await vi.waitFor(() => expect(useWorkspaceStore().getTableData[0]?.orders).toBe("3"));

    editor.vm.$emit("created", rollup("lines"));
    await vi.waitFor(() => expect(useWorkspaceStore().getTableData[0]?.lines).toBe("4"));
    w.unmount();
}, 30000);

it("reads the rows again once a Linked-rows column is changed, but not for a plain formula", async () => {
    const w = await mountGrid();
    const before = pageReads();
    const editor = w.findComponent(FieldEditorPopover);

    editor.vm.$emit("update-header", "total", { formula: { name: "SUM", args: [] } });
    await flushPromises();
    expect(pageReads()).toBe(before);

    editor.vm.$emit("update-header", "total", { formula: { type: "rollup", name: "ROLLUP" } });
    await vi.waitFor(() => expect(pageReads()).toBe(before + 1), { timeout: 5000 });
    w.unmount();
}, 30000);
