// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import ProjectFolderView from "@/views/Projects/ProjectFolderView.vue";
import appService from "@/services/appService";
import { useSettingsStore } from "@/store/settings";

vi.mock("@/services/appService", () => ({ default: { getWorkspaceApps: vi.fn() } }));
vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

async function mountAt(path, appBuilderOn = true, workspaceRoles = true) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useSettingsStore().setConfig({
        FeatureFlags: { AppBuilder: appBuilderOn },
        EnterpriseModule: true,
    });
    useSettingsStore().setLicense({ workspace_roles: workspaceRoles });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/p/:id/project-folder/:fid?",
                name: "project-folder",
                component: ProjectFolderView,
            },
            {
                path: "/p/:id/app-builder/:appId?",
                name: "app-builder",
                component: { template: "<div/>" },
            },
        ],
    });

    await router.push(path);

    const w = mount(ProjectFolderView, { global: { plugins: [pinia, router] } });

    await flushPromises();

    return { w, router };
}

describe("ProjectFolderView", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        appService.getWorkspaceApps.mockResolvedValue({ data: [{ id: "a1", name: "Invoices" }] });
    });

    it("lists the workspace's apps at its root only", async () => {
        const root = await mountAt("/p/ws/project-folder");

        expect(root.w.text()).toContain("Invoices");

        const sub = await mountAt("/p/ws/project-folder/f1");

        expect(sub.w.text()).not.toContain("Invoices");
    });

    it("lists the apps at the workspace's own folder, where the sidebar leads", async () => {
        const { w } = await mountAt("/p/ws/project-folder/ws");

        expect(w.text()).toContain("Invoices");
    });

    it("asks for no apps without workspace roles in the licence", async () => {
        const { w } = await mountAt("/p/ws/project-folder", true, false);

        expect(appService.getWorkspaceApps).not.toHaveBeenCalled();
        expect(w.text()).not.toContain("Invoices");
    });

    it("lists the apps once the licence arrives after mounting", async () => {
        const { w } = await mountAt("/p/ws/project-folder", true, false);

        useSettingsStore().setLicense({ workspace_roles: true });
        await flushPromises();

        expect(w.text()).toContain("Invoices");
    });

    it("asks for no apps with the AppBuilder flag off", async () => {
        const { w } = await mountAt("/p/ws/project-folder", false);

        expect(appService.getWorkspaceApps).not.toHaveBeenCalled();
        expect(w.text()).not.toContain("Invoices");
    });

    it("shows the apps of the workspace moved to when an earlier answer comes late", async () => {
        const slow = deferred();

        appService.getWorkspaceApps
            .mockReturnValueOnce(slow.promise)
            .mockResolvedValueOnce({ data: [{ id: "b1", name: "Orders" }] });

        const { w, router } = await mountAt("/p/ws/project-folder");

        await router.push("/p/ws2/project-folder");
        await flushPromises();
        slow.resolve({ data: [{ id: "a1", name: "Invoices" }] });
        await flushPromises();

        expect(w.text()).toContain("Orders");
        expect(w.text()).not.toContain("Invoices");
    });
});
