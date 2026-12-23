// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridView from "@/components/Projects/Grid/GridView.vue";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => {
    const pending = () => new Promise(() => {});

    return { default: new Proxy({}, { get: () => pending }) };
});

async function mountGrid(permissions) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");

    const headers = [
        { name: "name", header_type: "TEXT", header_usage: "text" },
        { name: "qty", header_type: "INT", header_usage: "number" },
        {
            name: "total",
            header_type: "TEXT",
            header_usage: "calculations",
            formula: { name: "SUM", args: [{ type: "field", value: "qty" }] },
        },
    ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));

    const w = mount(GridView, {
        props: {
            isDialog: true,
            tableHeaders: headers,
            tableData: [
                { id: "r1", name: "A", qty: 2 },
                { id: "r2", name: "B", qty: 5 },
            ],
            columnWidths: headers.map(() => 200),
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("GridView footer", () => {
    it("shows the column totals to a role that may only read, without the add-task button", async () => {
        const w = await mountGrid(["view_grid"]);
        const footer = w.find(".new-task-row-sticky");

        expect(footer.exists()).toBe(true);
        expect(footer.text()).toContain("7");
        expect(footer.find("[aria-label='Add task']").exists()).toBe(false);
        w.unmount();
    });

    it("shows the column totals and the add-task button to a role that may add rows", async () => {
        const w = await mountGrid(["view_grid", "create_task"]);
        const footer = w.find(".new-task-row-sticky");

        expect(footer.text()).toContain("7");
        expect(footer.find("[aria-label='Add task']").exists()).toBe(true);
        w.unmount();
    });

    it("shows both while no role is loaded", async () => {
        const w = await mountGrid([]);
        const footer = w.find(".new-task-row-sticky");

        expect(footer.text()).toContain("7");
        expect(footer.find("[aria-label='Add task']").exists()).toBe(true);
        w.unmount();
    });
});
