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
            getTablesForRoleEditor: vi.fn(() =>
                Promise.resolve({
                    data: {
                        tables: [
                            { id: "t1", name: "Invoices" },
                            { id: "t2", name: "Expenses" },
                        ],
                    },
                }),
            ),
            getAppsForRoleEditor: vi.fn(ok),
            getWorkspaceRoles: vi.fn(),
            getRoleTablePermissions: vi.fn(),
            getRoleAppPermissions: vi.fn(ok),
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

async function editRole(appBuilder, stored) {
    workspaceService.getWorkspaceRoles.mockResolvedValue({
        data: [{ id: "r1", name: "field staff", permissions: [], per_table_mode: true }],
    });
    workspaceService.getRoleTablePermissions.mockResolvedValue({ data: stored });

    const pinia = createPinia();

    setActivePinia(pinia);

    const settingsStore = useSettingsStore();

    settingsStore.setConfig({ FeatureFlags: { AppBuilder: appBuilder }, EnterpriseModule: true });
    settingsStore.setLicense({ workspace_roles: true });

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

    return wrapper;
}

async function saveWithNewDescription(wrapper) {
    await wrapper.find("textarea").setValue("Changed");

    const button = wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

    await button.trigger("click");
    await flushPromises();
}

// A saved per-table role opens as it was stored: opening it ticks nothing,
// so saving it unchanged grants nothing.
describe("CreateRole opening a saved per-table role", () => {
    beforeEach(() => vi.clearAllMocks());

    it("keeps Create without View on one table and no entry on the other", async () => {
        const stored = [{ table_id: "t2", action: "create_task" }];
        const wrapper = await editRole(true, stored);

        expect(wrapper.vm.tablePerms).toEqual(stored);

        await saveWithNewDescription(wrapper);

        expect(workspaceService.updateRoleTablePermissions).toHaveBeenCalledWith(
            "w1",
            "r1",
            stored,
        );
        wrapper.unmount();
    });

    it("keeps a per-table role with no entries without App Builder", async () => {
        const wrapper = await editRole(false, []);

        expect(wrapper.vm.tablePerms).toEqual([]);
        expect(wrapper.find("button:disabled").exists()).toBe(true);

        await saveWithNewDescription(wrapper);

        expect(workspaceService.updateRoleTablePermissions).toHaveBeenCalledWith("w1", "r1", []);
        wrapper.unmount();
    });
});
