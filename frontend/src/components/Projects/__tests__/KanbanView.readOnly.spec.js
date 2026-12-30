// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { ref } from "vue";
import { useUserStore } from "@/store/user";
import { useWorkspaceStore } from "@/store/workspaces";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

vi.mock("@/composables/projects/useKanbanBoard", () => ({
    KANBAN_PAGE: 20,
    useKanbanBoard: () => ({
        kanbanLoading: ref(false),
        singleSelectValue: ref("status"),
        subtaskMap: ref({}),
        loadMoreTasks: () => {},
    }),
}));

globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

const card = { id: "task-1", name: "SO-1", deleted_at: 0, assignee: "" };

async function mountBoard(user) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
    useWorkspaceRolesStore().setUser(user);
    const workspaceStore = useWorkspaceStore();

    workspaceStore.setKanbanTitles([{ id: "o1", title: "Open", display_name: "", width: 280 }]);
    workspaceStore.setKanbanTaskList([{ id: "o1", title: "Open", tasks: [card] }]);
    workspaceStore.setSelectedViewData({ id: "v1", name: "Board", parent_table_id: "opts" });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/kanban/:tid/view/:fid", component: { template: "<div/>" } }],
    });

    await router.push("/p/w1/kanban/t1/view/v1");
    await router.isReady();
    const KanbanView = (await import("@/components/Projects/Kanban/KanbanView.vue")).default;
    const wrapper = mount(KanbanView, {
        global: {
            plugins: [pinia, router],
            stubs: {
                ShareWorkspaceDialog: {
                    props: ["open"],
                    template: "<div class='assign' v-if='open' />",
                },
            },
        },
        attachTo: document.body,
    });

    await flushPromises();

    return wrapper;
}

const viewOnly = {
    role: "looker",
    permissions: ["views_kanban"],
    per_table_mode: true,
    table_permissions: [{ table_id: "t1", action: "view" }],
};

const editor = {
    role: "editor",
    permissions: ["views_kanban"],
    per_table_mode: true,
    table_permissions: [
        { table_id: "t1", action: "view" },
        { table_id: "t1", action: "create_task" },
        { table_id: "t1", action: "update_task" },
    ],
};

describe("KanbanView for a role that may only read the table", () => {
    it("shows the cards without add, drag, column rename or assign", async () => {
        const wrapper = await mountBoard(viewOnly);

        expect(wrapper.text()).toContain("SO-1");
        expect(wrapper.text()).not.toContain("Add task");

        const cards = wrapper.findAllComponents({ name: "draggable" })[1];

        expect(cards.vm.$attrs.disabled).toBe(true);

        await wrapper.find("h2.column-title").trigger("dblclick");
        expect(wrapper.find(".title-container input").exists()).toBe(false);

        wrapper.findComponent({ name: "KanbanCard" }).vm.$emit("assign", card, "assignee");
        await flushPromises();
        expect(wrapper.find(".assign").exists()).toBe(false);
        wrapper.unmount();
    }, 30000);

    it("keeps add, drag, column rename and assign for a role that edits the table", async () => {
        const wrapper = await mountBoard(editor);

        expect(wrapper.text()).toContain("Add task");
        expect(wrapper.findAllComponents({ name: "draggable" })[1].vm.$attrs.disabled).toBe(false);

        await wrapper.find("h2.column-title").trigger("dblclick");
        expect(wrapper.find(".title-container input").exists()).toBe(true);

        wrapper.findComponent({ name: "KanbanCard" }).vm.$emit("assign", card, "assignee");
        await flushPromises();
        expect(wrapper.find(".assign").exists()).toBe(true);
        wrapper.unmount();
    }, 30000);
});
