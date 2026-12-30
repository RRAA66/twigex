// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import FullTaskNavigation from "@/components/Projects/Task/FullTaskNavigation.vue";
import ShareWorkspaceDialog from "@/components/Projects/Members/ShareWorkspaceDialog.vue";
import { useWorkspaceStore } from "@/store/workspaces";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

const header = (name, usage) => ({
    name,
    display_name: name,
    header_usage: usage,
    header_type: "TEXT",
    linked_id: "",
});

async function mountTask(owner) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions: ["update_task"] });

    const store = useWorkspaceStore();

    store.setWorkspaceDetails({ id: "ws", tables: [{ id: "t1" }] });
    store.setFullViewHeaders([header("name", "text"), header("owner", "assignee")]);
    store.setSelectedItem({ id: "r1", name: "A", owner });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");

    const w = mount(FullTaskNavigation, {
        global: {
            plugins: [pinia, router],
            stubs: { LinkedTableDialog: true, ShareWorkspaceDialog: true },
        },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("FullTaskNavigation person field", () => {
    it("opens the assign dialog with nobody chosen when the field is empty", async () => {
        const w = await mountTask("");

        await w.find("div.cursor-pointer.flex.items-center").trigger("click");

        expect(w.findComponent(ShareWorkspaceDialog).props("selectedUserID")).toBeNull();
        w.unmount();
    });

    it("opens the assign dialog with the person the field holds", async () => {
        const w = await mountTask("u7");

        await w.find("div.cursor-pointer.flex.items-center").trigger("click");

        expect(w.findComponent(ShareWorkspaceDialog).props("selectedUserID")).toBe("u7");
        w.unmount();
    });
});
