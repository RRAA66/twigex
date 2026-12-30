// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import FullTaskNavigation from "@/components/Projects/Task/FullTaskNavigation.vue";
import { useWorkspaceStore } from "@/store/workspaces";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

async function mountTask() {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions: ["update_task"] });

    const store = useWorkspaceStore();

    store.setFullViewHeaders([
        { name: "name", display_name: "name", header_usage: "text", header_type: "TEXT" },
    ]);
    store.setSelectedItem({ id: "r1", name: "A" });
    store.setFullTask(true);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");

    const w = mount(FullTaskNavigation, {
        global: { plugins: [pinia, router], stubs: { LinkedTableDialog: true } },
        attachTo: document.body,
    });

    await flushPromises();

    return { w, store };
}

const escape = (target = document.body) =>
    target.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));

describe("FullTaskNavigation Esc", () => {
    it("closes the panel", async () => {
        const { w, store } = await mountTask();

        escape();

        expect(store.getFullTask).toBe(false);
        w.unmount();
    });

    it("leaves the panel open while a field is typed in", async () => {
        const { w, store } = await mountTask();
        const input = document.createElement("input");

        document.body.appendChild(input);
        escape(input);

        expect(store.getFullTask).toBe(true);
        input.remove();
        w.unmount();
    });

    it("leaves the panel open while a dialog is open over it", async () => {
        const { w, store } = await mountTask();
        const dialog = document.createElement("div");

        dialog.setAttribute("role", "dialog");
        document.body.appendChild(dialog);
        escape();

        expect(store.getFullTask).toBe(true);
        dialog.remove();
        w.unmount();
    });

    it("stops listening once the panel is gone", async () => {
        const { w, store } = await mountTask();

        w.unmount();
        store.setFullTask(true);
        escape();

        expect(store.getFullTask).toBe(true);
    });
});
