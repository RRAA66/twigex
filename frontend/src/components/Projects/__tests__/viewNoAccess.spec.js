// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import { useUserStore } from "@/store/user";
import KanbanView from "@/components/Projects/Kanban/KanbanView.vue";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getKanbanData: vi.fn(() => new Promise(() => {})),
        getWorkspaceTables: vi.fn(() => Promise.resolve({ data: [] })),
        getTableStatusTypes: vi.fn(() => Promise.resolve({ data: { options: [] } })),
        getWorkspace: vi.fn(() => new Promise(() => {})),
        getWorkspaceNav: vi.fn(() => new Promise(() => {})),
    },
}));

globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

const NO_PERMISSION = "You do not have permission to perform this action.";

async function mountView(component, path, permissions) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
    useWorkspaceRolesStore().setUser({ role: "limited", permissions });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/projects/:id/kanban/:tid/view/:fid", component: { template: "<div/>" } },
            { path: "/:pathMatch(.*)*", component: { template: "<div/>" } },
        ],
    });

    await router.push(path);
    await router.isReady();

    const wrapper = mount(component, {
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return wrapper;
}

describe("a view the role does not show", () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    it("says on a Kanban board that the user may not open it, and loads no cards", async () => {
        const wrapper = await mountView(KanbanView, "/projects/w1/kanban/t1/view/k1", [
            "views_grid",
        ]);

        expect(workspaceService.getKanbanData).not.toHaveBeenCalled();
        expect(wrapper.text()).toContain(NO_PERMISSION);
        expect(wrapper.text()).not.toContain("Loading");
        wrapper.unmount();
    });

    it("loads a Kanban board for a role that shows Kanban views", async () => {
        const wrapper = await mountView(KanbanView, "/projects/w1/kanban/t1/view/k1", [
            "views_grid",
            "views_kanban",
        ]);

        expect(workspaceService.getKanbanData).toHaveBeenCalled();
        expect(wrapper.text()).not.toContain(NO_PERMISSION);
        wrapper.unmount();
    });
});
