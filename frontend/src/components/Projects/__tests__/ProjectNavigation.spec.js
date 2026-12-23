// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import ProjectNavigation from "@/components/Projects/ProjectNavigation.vue";
import ProjectFolderView from "@/views/Projects/ProjectFolderView.vue";
import workspaceService from "@/services/workspaceService";
import userService from "@/services/userService";
import { useWorkspaceStore } from "@/store/workspaces";
import { useSettingsStore } from "@/store/settings";
import { useUserStore } from "@/store/user";
import { navigationChanges } from "@/composables/projects/realtime/navigationChanges";

vi.mock("@/services/userService", () => ({ default: { me: vi.fn() } }));
vi.mock("@/services/appService", () => ({
    default: { getWorkspaceApps: vi.fn().mockResolvedValue({ data: [] }) },
}));
vi.mock("@/services/workspaceService", () => ({
    default: {
        getWorkspaces: vi.fn(),
        getWorkspaceNav: vi.fn(),
        me: vi.fn(),
    },
}));
vi.mock("@/js/websocket", () => ({ onReconnect: () => () => {} }));

const table = (id, name) => ({ id, name, options: [{ id: `${id}-view` }] });
const navWithout = (...gone) => {
    const tables = [table("t1", "Open one"), table("t2", "Remaining")].filter(
        (t) => !gone.includes(t.id),
    );

    return {
        id: "ws",
        title: "Space",
        is_folder: true,
        folders: [{ id: "ws", name: "Space", is_folder: true, children: [], tables }],
        tables,
    };
};

describe("a folder page reached after another tab deleted the open table", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        userService.me.mockResolvedValue({ data: { id: "u1", name: "Ann" } });
        workspaceService.getWorkspaces.mockResolvedValue({ data: [{ id: "ws", title: "Space" }] });
        workspaceService.getWorkspaceNav.mockResolvedValue({ data: navWithout("t1") });
        workspaceService.me.mockResolvedValue({ data: null });
    });

    it("lists the remaining tables", async () => {
        const pinia = createPinia();

        setActivePinia(pinia);
        useSettingsStore().setConfig({ FeatureFlags: {} });
        useUserStore().setUser({ id: "u1", name: "Ann" });

        const router = createRouter({
            history: createMemoryHistory(),
            routes: [
                {
                    path: "/projects/:id/grid/:tid/view/:fid?",
                    name: "grid-view",
                    component: { template: "<div/>" },
                },
                {
                    path: "/projects/:id/project-folder/:fid?",
                    name: "project-folder",
                    component: ProjectFolderView,
                },
                { path: "/:pathMatch(.*)*", component: { template: "<div/>" } },
            ],
        });
        const view = { template: "<div><ProjectNavigation /><router-view /></div>" };

        await router.push("/projects/ws/grid/t1/view/t1-view");

        const workspaceStore = useWorkspaceStore();
        const wrapper = mount(view, {
            global: { plugins: [pinia, router], components: { ProjectNavigation } },
        });

        await flushPromises();
        workspaceStore.setWorkspace(navWithout());
        workspaceStore.setWorkspaceFolders([]);

        navigationChanges({
            route: router.currentRoute.value,
            router,
            workspaceStore,
            workspaces: {
                get value() {
                    return workspaceStore.workspaces;
                },
                set value(v) {
                    workspaceStore.setWorkspaces(v);
                },
            },
            realoadUI: { value: 0 },
            foldersStore: {
                get value() {
                    return workspaceStore.workspaceFolders;
                },
                set value(v) {
                    workspaceStore.setWorkspaceFolders(v);
                },
            },
            workspaceTables: { value: [] },
        }).onDeleteTable({ workspace_id: "ws", table_id: "t1" });

        await flushPromises();

        expect(router.currentRoute.value.name).toBe("project-folder");
        expect(wrapper.text()).toContain("Remaining");
        expect(wrapper.text()).not.toContain("This folder is empty");
    });
});
