// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useSettingsStore } from "@/store/settings";
import workspaceService from "@/services/workspaceService";
import CreateRole from "@/components/Projects/Members/CreateRole.vue";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTablesForRoleEditor: () => Promise.resolve({ data: { tables: [] } }),
        getAppsForRoleEditor: vi.fn(() =>
            Promise.resolve({ data: [{ id: "a1", name: "Invoices" }] }),
        ),
    },
}));

async function roleEditorText(appBuilderOn, workspaceRoles = true) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useSettingsStore().setConfig({
        FeatureFlags: { AppBuilder: appBuilderOn },
        EnterpriseModule: true,
    });
    useSettingsStore().setLicense({ workspace_roles: workspaceRoles });
    workspaceService.getAppsForRoleEditor.mockClear();

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div/>" } }],
    });

    await router.push("/p/w1/roles/new");
    await router.isReady();

    const wrapper = mount(CreateRole, { global: { plugins: [pinia, router] } });

    await flushPromises();

    const text = wrapper.text();

    wrapper.unmount();

    return text;
}

describe("CreateRole with the AppBuilder flag", () => {
    it("hides the app permissions and asks for no apps when AppBuilder is off", async () => {
        const text = await roleEditorText(false);

        expect(workspaceService.getAppsForRoleEditor).not.toHaveBeenCalled();
        expect(text).not.toContain("Create App");
        expect(text).not.toContain("App access");
    });

    it("hides the app permissions and asks for no apps without workspace roles in the licence", async () => {
        const text = await roleEditorText(true, false);

        expect(workspaceService.getAppsForRoleEditor).not.toHaveBeenCalled();
        expect(text).not.toContain("Create App");
        expect(text).not.toContain("App access");
    });

    it("shows the app permissions when AppBuilder is on", async () => {
        const text = await roleEditorText(true);

        expect(text).toContain("Create App");
        expect(text).toContain("App access");
    });
});
