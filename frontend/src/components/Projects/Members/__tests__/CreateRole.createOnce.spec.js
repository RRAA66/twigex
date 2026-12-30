// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useSettingsStore } from "@/store/settings";
import CreateRole from "@/components/Projects/Members/CreateRole.vue";

let finishCreate;

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTablesForRoleEditor: () => Promise.resolve({ data: { tables: [] } }),
        createWorkspaceRole: vi.fn(
            () => new Promise((resolve) => (finishCreate = () => resolve({ data: { id: "r1" } }))),
        ),
    },
}));

globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

describe("CreateRole Create", () => {
    it("cannot be clicked again while the role is being added", async () => {
        const pinia = createPinia();

        setActivePinia(pinia);
        useSettingsStore().setConfig({ EnterpriseModule: true });
        useSettingsStore().setLicense({ workspace_roles: true });

        const router = createRouter({
            history: createMemoryHistory(),
            routes: [
                { path: "/members", name: "workspace-members", component: { template: "<div/>" } },
                { path: "/:pathMatch(.*)*", component: { template: "<div/>" } },
            ],
        });

        await router.push("/p/w1/roles/new");
        await router.isReady();

        const wrapper = mount(CreateRole, { global: { plugins: [pinia, router] } });

        await flushPromises();
        await wrapper.find("input[type=text]").setValue("Order Taker");

        const create = () => wrapper.findAll("button").find((b) => b.text() === "Create");

        await create().trigger("click");
        await flushPromises();

        expect(create().attributes("disabled")).toBeDefined();

        finishCreate();
        await flushPromises();
        wrapper.unmount();
    });
});
