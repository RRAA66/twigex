// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import FullTaskNavigation from "@/components/Projects/Task/FullTaskNavigation.vue";
import LinkedTableDialog from "@/components/Projects/Dialogs/LinkedTableDialog.vue";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

async function mountTask(headers, item) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);

    const store = useWorkspaceStore();

    store.setFullViewHeaders(headers);
    store.setSelectedItem(item);

    const Stub = { template: "<div />" };
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/grid/:tid", name: "grid-view", component: Stub }],
    });

    await router.push("/p/ws/grid/t1");

    const w = mount(FullTaskNavigation, {
        global: { plugins: [pinia, router], stubs: { LinkedTableDialog: true } },
    });

    await flushPromises();

    return w;
}

describe("FullTaskNavigation", () => {
    it("lets a single-link field's picker keep only one record", async () => {
        const header = {
            name: "client",
            display_name: "Client",
            header_usage: "link",
            header_type: "TEXT",
            linked_id: "j1",
            parent_table_id: "t2",
            single_link: true,
        };
        const w = await mountTask([header], { id: "r1", client: [] });

        await w.find("button[aria-label='Add']").trigger("click");
        await flushPromises();

        expect(w.findComponent(LinkedTableDialog).props("limitToOne")).toBe(true);
    });

    it("opens no editor on a field the role may only read", async () => {
        const header = (name, extra) => ({
            name,
            display_name: name,
            header_usage: "text",
            header_type: "TEXT",
            linked_id: "",
            ...extra,
        });
        const w = await mountTask([header("name"), header("notes", { read_only: true })], {
            id: "r1",
            name: "A",
            notes: "kept",
        });
        const notes = w.findAll("button").find((b) => b.text() === "kept");

        expect(notes.attributes("disabled")).toBeDefined();

        await notes.trigger("click");

        expect(w.find("#task-field-1").exists()).toBe(false);
    });
});
