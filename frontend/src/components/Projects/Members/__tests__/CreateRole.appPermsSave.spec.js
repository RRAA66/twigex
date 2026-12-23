// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi, beforeEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useSettingsStore } from "@/store/settings";
import workspaceService from "@/services/workspaceService";
import CreateRole from "@/components/Projects/Members/CreateRole.vue";

vi.mock("@/services/workspaceService", () => {
    const ok = () => Promise.resolve({ data: [] });

    return {
        default: {
            getTablesForRoleEditor: vi.fn(() => Promise.resolve({ data: { tables: [] } })),
            getAppsForRoleEditor: vi.fn(() =>
                Promise.resolve({ data: [{ id: "a1", name: "Invoices" }] }),
            ),
            getWorkspaceRoles: vi.fn(() =>
                Promise.resolve({ data: [{ id: "r1", name: "sales", permissions: [] }] }),
            ),
            getRoleTablePermissions: vi.fn(ok),
            getRoleAppPermissions: vi.fn(() =>
                Promise.resolve({ data: [{ app_id: "a1", action: "view", level: 3 }] }),
            ),
            getRoleRowRules: vi.fn(ok),
            getRoleFieldPermissions: vi.fn(ok),
            getRoleStatusMoves: vi.fn(ok),
            updateWorkspaceRole: vi.fn(ok),
            updateRoleTablePermissions: vi.fn(ok),
            updateRoleAppPermissions: vi.fn(ok),
            updateRoleFieldPermissions: vi.fn(ok),
            updateRoleStatusMoves: vi.fn(ok),
            updateRoleRowRules: vi.fn(ok),
        },
    };
});

async function editRole(workspaceRolesAtMount) {
    const pinia = createPinia();

    setActivePinia(pinia);

    const settingsStore = useSettingsStore();

    settingsStore.setConfig({ FeatureFlags: { AppBuilder: true }, EnterpriseModule: true });
    settingsStore.setLicense({ workspace_roles: workspaceRolesAtMount });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/role/update/:rid", component: CreateRole },
            {
                path: "/:pathMatch(.*)*",
                name: "workspace-members",
                component: { template: "<div/>" },
            },
        ],
    });

    await router.push("/p/w1/role/update/r1");
    await router.isReady();

    const wrapper = mount(CreateRole, { global: { plugins: [pinia, router] } });

    await flushPromises();

    return { wrapper, settingsStore };
}

async function save(wrapper) {
    await wrapper.find("textarea").setValue("Changed");

    const button = wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

    await button.trigger("click");
    await flushPromises();
}

describe("CreateRole saving app permissions", () => {
    beforeEach(() => vi.clearAllMocks());

    it("leaves the role's app access alone when it was not loaded", async () => {
        const { wrapper, settingsStore } = await editRole(false);

        settingsStore.setLicense({ workspace_roles: true });
        await flushPromises();
        await save(wrapper);

        expect(workspaceService.updateWorkspaceRole).toHaveBeenCalled();
        expect(workspaceService.updateRoleAppPermissions).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it("saves the app access it loaded, without a level", async () => {
        const { wrapper } = await editRole(true);

        await save(wrapper);

        expect(workspaceService.updateRoleAppPermissions).toHaveBeenCalledWith("w1", "r1", [
            { app_id: "a1", action: "view" },
        ]);
        wrapper.unmount();
    });

    it("lets a change to app access alone be saved", async () => {
        const { wrapper } = await editRole(true);
        const update = () =>
            wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

        expect(update().attributes("disabled")).toBeDefined();

        wrapper.vm.appsCustom = !wrapper.vm.appsCustom;
        await flushPromises();

        expect(update().attributes("disabled")).toBeUndefined();
        wrapper.unmount();
    });
});
