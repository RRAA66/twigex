// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { shallowMount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";
import { useWorkspaceStore } from "@/store/workspaces";
import workspaceService from "@/services/workspaceService";
import ProjectNavigation from "@/components/Projects/ProjectNavigation.vue";

vi.mock("@/services/userService", () => ({
    default: { me: () => Promise.resolve({ data: { id: "u1", name: "Ann" } }) },
}));

vi.mock("@/services/workspaceService", () => ({
    default: {
        getWorkspaces: () =>
            Promise.resolve({
                data: [
                    { id: "w1", title: "First" },
                    { id: "w2", title: "Second" },
                ],
            }),
        getWorkspaceNav: vi.fn(),
        me: () => Promise.resolve({ data: null }),
    },
}));

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

describe("ProjectNavigation", () => {
    it("opens the workspace chosen last when an earlier choice answers after it", async () => {
        const pinia = createPinia();

        setActivePinia(pinia);
        useUserStore().setUser({ id: "u1", name: "Ann" });

        const router = createRouter({
            history: createMemoryHistory(),
            routes: [
                {
                    path: "/p/:id/f/:fid",
                    name: "project-folder",
                    component: { template: "<div/>" },
                },
                { path: "/:pathMatch(.*)*", component: { template: "<div/>" } },
            ],
        });

        await router.push("/");
        await router.isReady();

        const first = deferred();
        const second = deferred();

        workspaceService.getWorkspaceNav.mockImplementation((id) =>
            id === "w1" ? first.promise : second.promise,
        );

        const wrapper = shallowMount(ProjectNavigation, { global: { plugins: [pinia, router] } });

        await flushPromises();

        const titles = wrapper.findAll(".workspace-title");

        await titles.find((w) => w.text() === "First").trigger("click");
        await titles.find((w) => w.text() === "Second").trigger("click");

        second.resolve({ data: { id: "w2", title: "Second" } });
        await flushPromises();
        first.resolve({ data: { id: "w1", title: "First" } });
        await flushPromises();

        expect(useWorkspaceStore().getWorkspace.id).toBe("w2");
        expect(router.currentRoute.value.params.id).toBe("w2");
        wrapper.unmount();
    });
});
