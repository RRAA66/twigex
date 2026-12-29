// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useSettingsStore } from "@/store/settings";
import CreateRole from "@/components/Projects/Members/CreateRole.vue";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTablesForRoleEditor: () => Promise.resolve({ data: { tables: [] } }),
    },
}));

async function roleEditorText(automationsOn) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useSettingsStore().setConfig({ FeatureFlags: { Automations: automationsOn } });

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

describe("CreateRole with the Automations flag", () => {
    it("hides the permission to manage automations when the flag is off", async () => {
        expect(await roleEditorText(false)).not.toContain("Manage automations");
    });

    it("shows the permission to manage automations when the flag is on", async () => {
        expect(await roleEditorText(true)).toContain("Manage automations");
    });
});
