// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import WorkspaceSettingsView from "@/views/Projects/WorkspaceSettingsView.vue";
import { useSettingsStore } from "@/store/settings";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/workspaceService", () => ({ default: {} }));

async function mountWith(permissions, tab = "automations", automationsOn = true) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useSettingsStore().setConfig({ FeatureFlags: { Automations: automationsOn } });
    useWorkspaceStore().setWorkspaces([{ id: "ws", title: "Shop", user_permissions: permissions }]);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/p/:id/settings/:tab?",
                name: "workspace-settings",
                component: WorkspaceSettingsView,
            },
        ],
    });

    await router.push(`/p/ws/settings/${tab}`);

    const w = mount(WorkspaceSettingsView, {
        global: {
            plugins: [pinia, router],
            stubs: { WorkspaceMembers: true, AutomationsPanel: true },
        },
    });

    await flushPromises();

    return w;
}

describe("WorkspaceSettingsView", () => {
    it("shows the Automations tab to a member who may manage automations", async () => {
        const w = await mountWith(["manage_automations"]);

        expect(w.findAll("nav button").map((b) => b.text())).toContain("Automations");
        expect(w.findComponent({ name: "AutomationsPanel" }).exists()).toBe(true);
    });

    it("hides it with the Automations flag off, even from one who may manage them", async () => {
        const w = await mountWith(["manage_automations"], "automations", false);

        expect(w.findAll("nav button").map((b) => b.text())).not.toContain("Automations");
        expect(w.findComponent({ name: "AutomationsPanel" }).exists()).toBe(false);
    });

    it("hides it from one who may not, even with a link to it", async () => {
        const w = await mountWith(["update_workspace"]);

        expect(w.findAll("nav button").map((b) => b.text())).not.toContain("Automations");
        expect(w.findComponent({ name: "AutomationsPanel" }).exists()).toBe(false);
    });
});
