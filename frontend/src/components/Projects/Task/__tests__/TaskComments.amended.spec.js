// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// The activity line names the other document only if the component hands the
// document's name on to the translation.

import { expect, it, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy(
        {
            getTaskComments: async () => ({
                status: 200,
                data: [
                    {
                        id: "a1",
                        user_id: "u1",
                        created_at: 1700000000,
                        activity_type: "document_amended",
                        document: "INV-0001",
                    },
                    {
                        id: "a2",
                        user_id: "u1",
                        created_at: 1700000100,
                        activity_type: "document_amended_into",
                        document: "INV-0001-1",
                    },
                ],
            }),
        },
        { get: (target, key) => target[key] || (() => new Promise(() => {})) },
    ),
}));
globalThis.IntersectionObserver = class {
    observe() {}
    disconnect() {}
};

it("shows the name of the document an amendment came from and went into", async () => {
    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
    useUserStore().usersMap = { u1: { id: "u1", name: "Test", lastname: "User" } };
    useWorkspaceStore().setSelectedItem({ id: "r1" });
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/grid/:tid", component: { template: "<div/>" } }],
    });

    await router.push("/p/w1/grid/t1");
    await router.isReady();
    const { default: TaskComments } = await import("../TaskComments.vue");
    const w = mount(TaskComments, {
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();
    expect(w.text()).toContain("INV-0001.");
    expect(w.text()).toContain("INV-0001-1.");
    expect(w.text()).not.toContain("{name}");
    w.unmount();
});
