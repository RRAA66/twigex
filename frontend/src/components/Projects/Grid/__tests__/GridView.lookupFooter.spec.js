// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { it, expect, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";

const lookup = (name, source) => ({
    name,
    header_type: "TEXT",
    header_usage: "calculations",
    formula: {
        type: "rollup",
        name: "ROLLUP",
        args: [
            { type: "table", value: "people" },
            { type: "link", value: "ref" },
            { type: "source", value: source },
            { type: "op", value: "LOOKUP" },
        ],
    },
});

const headers = [
    { name: "name", header_type: "TEXT", header_usage: "text" },
    { name: "ref", header_type: "TEXT", header_usage: "link", linked_id: "people" },
    lookup("look", "score"),
    lookup("code", "city"),
].map((h) => ({ linked_id: "", display_name: h.name, visible: true, ...h }));

const people = [
    { name: "name", header_type: "VARCHAR", header_usage: "text" },
    { name: "score", header_type: "DECIMAL", header_usage: "decimal" },
    { name: "city", header_type: "TEXT", header_usage: "text" },
].map((h) => ({ linked_id: "", display_name: h.name, visible: true, ...h }));

vi.mock("@/services/workspaceService", () => {
    const calls = {
        getWorkspaceTables: () =>
            Promise.resolve({
                data: [
                    { id: "t1", headers, options: [{ id: "v1" }], views: [] },
                    { id: "people", headers: people, options: [{ id: "v2" }], views: [] },
                ],
            }),
        getFilteredTableData: (req) => {
            if (req.footer_only) {
                return Promise.resolve({ data: { totals: { look: 4532.5, code: 7 } } });
            }

            if (req.count_only) return Promise.resolve({ data: { total: 1, root_total: 1 } });

            return Promise.resolve({
                data: {
                    data_base: [{ id: "r1", name: "A", look: "24.50", code: "Riga" }],
                    headers,
                },
            });
        },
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

it("totals a lookup of a decimal field with the two decimals its cells show", async () => {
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

    await vi.waitFor(() => expect(w.find(".new-task-row-sticky").text()).toContain("4532.5"), {
        timeout: 5000,
    });

    const totals = w.findAll(".new-task-row-sticky .grid-item-text").map((c) => c.text());

    expect(totals).toContain("4532.50");
    expect(totals).toContain("7");
    w.unmount();
}, 30000);
