// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";
import workspaceService from "@/services/workspaceService";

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
                return Promise.resolve({ data: { total: searched ? 0 : 2000, root_total: 0 } });

            const rows = searched ? [] : [{ id: "c1", name: "Customer 00001" }];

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

it("searches a link picker's rows by name on the server, from its first page", async () => {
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
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();
    await w.setProps({ dialogSearch: " Riga " });
    await flushPromises();

    const searched = workspaceService.getFilteredTableData.mock.calls
        .map(([req]) => req)
        .filter((req) => req.filters.flatFilters.length > 0);

    expect(searched.some((req) => req.skip_count && req.filters.page === 1)).toBe(true);
    expect(searched.some((req) => req.count_only)).toBe(true);
    expect(searched[0].table_id).toBe("customers");
    expect(searched[0].filters.flatFilters).toEqual([
        { field: "name", operator: "contains", value: "Riga", operatorBetween: "AND" },
    ]);
    expect(w.emitted("update:tableData").at(-1)[0]).toEqual([]);
    expect(w.text()).toContain("Total Items: 0");
    w.unmount();
}, 30000);
