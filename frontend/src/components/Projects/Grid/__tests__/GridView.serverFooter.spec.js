// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";
import workspaceService from "@/services/workspaceService";

const headers = [
    { name: "name", header_type: "TEXT", header_usage: "text" },
    { name: "note", header_type: "TEXT", header_usage: "text" },
    {
        name: "qty",
        header_type: "TEXT",
        header_usage: "calculations",
        formula: { name: "SUM", args: [{ type: "field", value: "name" }] },
    },
].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));

vi.mock("@/services/workspaceService", () => {
    const rows = [
        { id: "r1", name: "A", qty: "2.00" },
        { id: "r2", name: "B", qty: "5.00" },
    ];
    const calls = {
        getWorkspaceTables: vi.fn(() =>
            Promise.resolve({
                data: [{ id: "t1", headers, options: [{ id: "v1" }], views: [] }],
            }),
        ),
        getFilteredTableData: vi.fn((req) => {
            if (req.footer_only) return Promise.resolve({ data: { totals: { qty: 450 } } });
            if (req.count_only) return Promise.resolve({ data: { total: 250, root_total: 250 } });

            return Promise.resolve({ data: { data_base: rows, headers } });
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

it("shows a column's total over every row the filter shows, not the loaded page", async () => {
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

    await vi.waitFor(
        () => {
            const asked = workspaceService.getFilteredTableData.mock.calls;

            expect(asked.some(([req]) => req.footer_only)).toBe(true);
        },
        { timeout: 5000 },
    );
    await flushPromises();
    await vi.waitFor(() => expect(w.find(".new-task-row-sticky").text()).toContain("450"), {
        timeout: 5000,
    });
    expect(w.find(".new-task-row-sticky").text()).not.toContain("7.00");
    w.unmount();
}, 30000);
