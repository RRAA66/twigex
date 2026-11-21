// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import ProjectCreationMenu from "@/components/Projects/Menu/ProjectCreationMenu.vue";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import { useSettingsStore } from "@/store/settings";

vi.mock("@/services/appService", () => ({ default: { createWorkspaceApp: vi.fn() } }));
vi.mock("@/services/workspaceService", () => ({ default: {} }));

async function openMenu(permissions, appBuilderOn = true, workspaceRoles = true) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions });
    useSettingsStore().setConfig({
        FeatureFlags: { AppBuilder: appBuilderOn },
        EnterpriseModule: true,
    });
    useSettingsStore().setLicense({ workspace_roles: workspaceRoles });

    const Stub = { template: "<div />" };
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id", name: "project", component: Stub }],
    });

    await router.push("/p/ws");

    const w = mount(ProjectCreationMenu, {
        global: { plugins: [pinia, router], stubs: { FormDialog: true } },
        attachTo: document.body,
    });

    await w.find("button").trigger("click");
    await flushPromises();

    return w;
}

describe("ProjectCreationMenu", () => {
    it("offers a new app only to a role that may create one", async () => {
        const without = await openMenu([]);

        expect(without.text()).not.toContain("New app");
        without.unmount();

        const allowed = await openMenu(["create_app"]);

        expect(allowed.text()).toContain("New app");
        allowed.unmount();
    });

    it("offers no new app with the AppBuilder flag off", async () => {
        const w = await openMenu(["create_app"], false);

        expect(w.text()).not.toContain("New app");
        w.unmount();
    });

    it("offers no new app without workspace roles in the licence", async () => {
        const w = await openMenu(["create_app"], true, false);

        expect(w.text()).not.toContain("New app");
        w.unmount();
    });
});
