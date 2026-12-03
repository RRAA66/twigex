// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";
import workspaceService from "@/services/workspaceService";

vi.mock("@/services/workspaceService", () => {
    const calls = {
        getWorkspaceTables: vi.fn(() =>
            Promise.resolve({
                data: [{ id: "t1", headers: [], options: [{ id: "v-first" }], views: [] }],
            }),
        ),
        getFilteredTableData: vi.fn(() => Promise.resolve({ data: { data_base: [] } })),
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

it("loads the rows of the table's first view when the address names none", async () => {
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

    await router.push("/p/w1/grid/t1/view");
    await router.isReady();
    const GridView = (await import("@/components/Projects/Grid/GridView.vue")).default;
    const w = mount(GridView, {
        props: { isDialog: false, tableHeaders: [], tableData: [], columnWidths: [] },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await vi.waitFor(() => expect(workspaceService.getFilteredTableData).toHaveBeenCalled(), {
        timeout: 5000,
    });
    await flushPromises();
    w.unmount();

    const viewIds = workspaceService.getFilteredTableData.mock.calls.map(([req]) => req.view_id);

    expect(viewIds).toEqual(viewIds.map(() => "v-first"));
}, 30000);
