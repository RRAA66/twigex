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
                Promise.resolve({ data: { tables: [{ id: "t1", name: "Orders" }] } }),
            ),
            getAppsForRoleEditor: vi.fn(ok),
            getWorkspaceRoles: vi.fn(() =>
                Promise.resolve({
                    data: [{ id: "r1", name: "sales", permissions: [], per_table_mode: true }],
                }),
            ),
            getRoleTablePermissions: vi.fn(() =>
                Promise.resolve({ data: [{ table_id: "t1", action: "view" }] }),
            ),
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

async function editRole(appBuilderOn) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useSettingsStore().setConfig({
        FeatureFlags: { AppBuilder: appBuilderOn },
        EnterpriseModule: true,
    });
    useSettingsStore().setLicense({ workspace_roles: true });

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

async function save(wrapper) {
    await wrapper.find("textarea").setValue("Changed");

    const button = wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

    await button.trigger("click");
    await flushPromises();
}

const ruleCalls = () => [
    workspaceService.getRoleRowRules,
    workspaceService.getRoleFieldPermissions,
    workspaceService.getRoleStatusMoves,
    workspaceService.updateRoleRowRules,
    workspaceService.updateRoleFieldPermissions,
    workspaceService.updateRoleStatusMoves,
];

describe("CreateRole role rules and the AppBuilder flag", () => {
    beforeEach(() => vi.clearAllMocks());

    it("neither shows, reads nor saves role rules when AppBuilder is off", async () => {
        const wrapper = await editRole(false);
        const text = wrapper.text();

        expect(text).not.toContain("Row rules");
        expect(text).not.toContain("Field access");
        expect(text).not.toContain("Status changes");
        expect(text).not.toContain("Edit Locked Fields");

        await save(wrapper);

        expect(workspaceService.updateWorkspaceRole).toHaveBeenCalled();
        for (const call of ruleCalls()) {
            expect(call).not.toHaveBeenCalled();
        }

        wrapper.unmount();
    });

    it("shows, reads and saves role rules when AppBuilder is on", async () => {
        const wrapper = await editRole(true);
        const text = wrapper.text();

        expect(text).toContain("Row rules");
        expect(text).toContain("Field access");
        expect(text).toContain("Status changes");
        expect(text).toContain("Edit Locked Fields");

        await save(wrapper);

        for (const call of ruleCalls()) {
            expect(call).toHaveBeenCalled();
        }

        wrapper.unmount();
    });

    it("keeps a role's rules when it leaves per-table mode", async () => {
        const rule = { table_id: "t1", field_name: "client", record_id: "c1" };

        workspaceService.getRoleRowRules.mockResolvedValueOnce({ data: [rule] });

        const wrapper = await editRole(true);
        const workspaceLevel = wrapper
            .findAll("button")
            .find((b) => b.text() === "Workspace level");

        await workspaceLevel.trigger("click");
        await save(wrapper);

        expect(workspaceService.updateRoleRowRules).toHaveBeenCalledWith("w1", "r1", [rule]);
        wrapper.unmount();
    });

    it("lets a change to the row rules alone be saved", async () => {
        const wrapper = await editRole(true);
        const update = () =>
            wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

        expect(update().attributes("disabled")).toBeDefined();

        wrapper.vm.rowRules = [{ table_id: "t1", field_name: "client", record_id: "c1" }];
        await flushPromises();

        expect(update().attributes("disabled")).toBeUndefined();
        wrapper.unmount();
    });

    it("lets a change to field access alone be saved", async () => {
        const wrapper = await editRole(true);
        const update = () =>
            wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

        wrapper.vm.fieldPerms = [{ table_id: "t1", field_name: "price", access: "read_only" }];
        await flushPromises();

        expect(update().attributes("disabled")).toBeUndefined();
        wrapper.unmount();
    });

    it("lets a change to the status changes alone be saved", async () => {
        const wrapper = await editRole(true);
        const update = () =>
            wrapper.findAll("button").find((b) => b.attributes("type") !== "button");

        wrapper.vm.statusMoves = [
            { table_id: "t1", from_status: "", to_status: "done", locks_row: false },
        ];
        await flushPromises();

        expect(update().attributes("disabled")).toBeUndefined();
        wrapper.unmount();
    });
});
