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
        getTablesForRoleEditor: () =>
            Promise.resolve({ data: { tables: [{ id: "t1", name: "Orders" }] } }),
    },
}));

// The dialog watches its size, which jsdom cannot.
globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

async function perTableEditor(appBuilder) {
    const pinia = createPinia();

    setActivePinia(pinia);

    const settingsStore = useSettingsStore();

    settingsStore.setConfig({ FeatureFlags: { AppBuilder: appBuilder }, EnterpriseModule: true });
    settingsStore.setLicense({ workspace_roles: true });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div/>" } }],
    });

    await router.push("/p/w1/roles/new");
    await router.isReady();

    const wrapper = mount(CreateRole, { global: { plugins: [pinia, router] } });

    await flushPromises();
    wrapper.vm.tableRestrictEnabled = true;
    await flushPromises();

    return wrapper;
}

// The checkboxes of the table's own row, one per column.
const rowBoxes = (wrapper) => wrapper.findAll("tbody tr")[0].findAll("input[type=checkbox]");

describe("CreateRole per-table matrix", () => {
    it("is the same as before while App Builder is off", async () => {
        const wrapper = await perTableEditor(false);
        const headers = wrapper.findAll("th").map((th) => th.text());

        expect(headers).toContain("Show Only Assigned Tasks");
        expect(headers).not.toContain("Show Only Tasks They Created");
        expect(wrapper.text()).not.toContain("Create Task without View Tasks");

        const [, view, create] = rowBoxes(wrapper);

        await view.setValue(true);
        await create.setValue(true);
        await view.setValue(false);

        expect(wrapper.vm.tablePerms).toEqual([]);
        expect(create.element.disabled).toBe(true);
        wrapper.unmount();
    });

    it("offers created-only and Create without View with App Builder", async () => {
        const wrapper = await perTableEditor(true);
        const headers = wrapper.findAll("th").map((th) => th.text());

        expect(headers).toContain("Show Only Tasks They Created");
        expect(wrapper.text()).toContain("Create Task without View Tasks");

        const [, view, create] = rowBoxes(wrapper);

        await view.setValue(true);
        await create.setValue(true);
        await view.setValue(false);

        expect(wrapper.vm.tablePerms).toEqual([{ table_id: "t1", action: "create_task" }]);
        expect(create.element.disabled).toBe(false);
        wrapper.unmount();
    });
});

describe("CreateRole per-table matrix labels", () => {
    it("names every checkbox after its action and table", async () => {
        const wrapper = await perTableEditor(true);
        const labels = (selector) =>
            wrapper.findAll(selector).map((box) => box.attributes("aria-label"));

        const [all, view, create] = labels("tbody tr:first-child input[type=checkbox]");

        expect(all).toBe("All actions for Orders");
        expect(view).toBe("View Tasks for Orders");
        expect(create).toBe("Create Task for Orders");
        expect(labels("thead input[type=checkbox]")[0]).toBe("View Tasks for all tables");
    });
});
