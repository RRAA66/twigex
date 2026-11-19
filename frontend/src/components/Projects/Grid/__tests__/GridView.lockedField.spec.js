// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridView from "@/components/Projects/Grid/GridView.vue";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

async function mountGrid(headers, row, permissions = []) {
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

    const w = mount(GridView, {
        props: {
            isDialog: true,
            tableHeaders: headers,
            tableData: [row],
            columnWidths: headers.map(() => 200),
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("GridView", () => {
    it("says why a locked cell is locked, to the pointer and to a screen reader", async () => {
        const headers = ["name", "notes"].map((name) => ({
            name,
            display_name: name,
            header_type: "TEXT",
            header_usage: "text",
            visible: true,
        }));
        const w = await mountGrid(headers, {
            id: "r1",
            name: "A",
            notes: "x",
            locked_fields: ["notes"],
        });
        const hint = w.find("[title='Set by an app submission']");

        expect(hint.exists()).toBe(true);
        expect(hint.find(".sr-only").text()).toBe("Set by an app submission");
        w.unmount();
    });
});
