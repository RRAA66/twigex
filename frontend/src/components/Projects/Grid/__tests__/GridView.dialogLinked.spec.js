// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";

const headers = [{ name: "name", header_type: "TEXT", header_usage: "text" }].map((h) => ({
    ...h,
    linked_id: "",
    display_name: h.name,
    visible: true,
}));

vi.mock("@/services/workspaceService", () => {
    const calls = {
        getFilteredTableData: vi.fn((req) => {
            const searched = req.filters.flatFilters.length > 0;

            if (req.count_only)
                return Promise.resolve({ data: { total: searched ? 1 : 2000, root_total: 0 } });

            const rows = searched
                ? [{ id: "c9", name: "Customer 00009" }]
                : [{ id: "c1", name: "Customer 00001" }];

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

async function mountPicker(props) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/w1/grid/source");
    await router.isReady();
    const GridView = (await import("@/components/Projects/Grid/GridView.vue")).default;

    const w = mount(GridView, {
        props: {
            isDialog: true,
            tableHeaders: headers,
            tableData: [{ id: "c1", name: "Customer 00001" }],
            columnWidths: [],
            totalCount: 2000,
            dialogTableId: "customers",
            dialogViewId: "v1",
            dialogWorkspaceId: "w1",
            "onUpdate:tableData": (rows) => w.setProps({ tableData: rows }),
            ...props,
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    return w;
}

it("ticks a linked row in the search results, though it was not on the loaded page", async () => {
    const w = await mountPicker({ dialogSelectedIds: ["c9"] });

    await flushPromises();
    await w.setProps({ dialogSearch: "9" });
    await flushPromises();

    const ticked = w.findAll('input[type="checkbox"]').map((box) => box.element.checked);

    expect(ticked).toEqual([true]);
    w.unmount();
}, 30000);
