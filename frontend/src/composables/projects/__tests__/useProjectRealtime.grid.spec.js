// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { useUserStore } from "@/store/user";
import { useWorkspaceStore } from "@/store/workspaces";
import workspaceService from "@/services/workspaceService";
import { useProjectRealtime } from "../useProjectRealtime";

let deliver;

vi.mock("@/js/websocket", () => ({
    onProjectChange: (listener) => {
        deliver = listener;

        return () => {};
    },
    onReconnect: () => () => {},
}));

const headers = [
    { name: "name", header_type: "TEXT", header_usage: "text" },
    { name: "total", header_type: "DECIMAL", header_usage: "calculations" },
    {
        name: "sold",
        header_type: "DECIMAL",
        header_usage: "calculations",
        formula: { type: "rollup", name: "ROLLUP", args: [] },
    },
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
                data: { data_base: [{ id: "r1", name: "Daugava", total: "302.50" }], headers },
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

async function mountGridWithRealtime() {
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
    const Host = defineComponent({ setup: () => useProjectRealtime(), template: "<div/>" });

    mount(Host, { global: { plugins: [pinia, router] } });
    const grid = mount(GridView, {
        props: { isDialog: false, tableHeaders: [], tableData: [], columnWidths: [] },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await vi.waitFor(() => expect(grid.text()).toContain("302.50"), { timeout: 5000 });

    return grid;
}

it("shows a rollup this tab changed through a record of another table at once", async () => {
    const grid = await mountGridWithRealtime();

    useWorkspaceStore().setConnectionID("tab-1");
    deliver({
        type: "task_updated",
        workspace_id: "w1",
        table_id: "t1",
        origin_client_id: "tab-1",
        task: { id: "r1", total: "605.00" },
    });

    await vi.waitFor(() => expect(grid.text()).toContain("605.00"), { timeout: 2000 });
    grid.unmount();
}, 30000);

it("reads the footer again when this tab's change moves a rollup on the page", async () => {
    const grid = await mountGridWithRealtime();
    const footerReads = () =>
        workspaceService.getFilteredTableData.mock.calls.filter(([req]) => req.footer_only).length;

    await vi.waitFor(() => expect(footerReads()).toBeGreaterThan(0), { timeout: 2000 });
    const before = footerReads();

    useWorkspaceStore().setConnectionID("tab-1");
    deliver({
        type: "task_updated",
        workspace_id: "w1",
        table_id: "t1",
        origin_client_id: "tab-1",
        task: { id: "r1", sold: "0" },
    });

    await vi.waitFor(() => expect(footerReads()).toBe(before + 1), { timeout: 2000 });
    grid.unmount();
}, 30000);
