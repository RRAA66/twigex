// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import TopNavigation from "@/components/Projects/TopNavigation.vue";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));
globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

async function newTaskButtonShown(user) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().user = user;

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/p/:id/grid/:tid/view/:fid?",
                name: "grid-view",
                component: { template: "<div/>" },
            },
            { path: "/:pathMatch(.*)*", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/w1/grid/t1/view/v1");
    await router.isReady();

    const wrapper = mount(TopNavigation, { global: { plugins: [pinia, router] } });

    await flushPromises();
    const shown = wrapper.findAll("button").some((b) => b.text() === "New task");

    wrapper.unmount();

    return shown;
}

describe("TopNavigation New task button", () => {
    it("shows for a role that may create rows in this table only", async () => {
        const shown = await newTaskButtonShown({
            permissions: ["view_projects"],
            per_table_mode: true,
            table_permissions: [{ table_id: "t1", action: "create_task" }],
        });

        expect(shown).toBe(true);
    });

    it("hides for a role that may create rows in another table only", async () => {
        const shown = await newTaskButtonShown({
            permissions: ["view_projects", "create_task"],
            per_table_mode: true,
            table_permissions: [{ table_id: "t2", action: "create_task" }],
        });

        expect(shown).toBe(false);
    });

    it("shows for a workspace role with create rights", async () => {
        const shown = await newTaskButtonShown({ permissions: ["create_task"] });

        expect(shown).toBe(true);
    });
});
