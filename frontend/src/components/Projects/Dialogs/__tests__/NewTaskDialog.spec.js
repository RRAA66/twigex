// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import NewTaskDialog from "@/components/Projects/Dialogs/NewTaskDialog.vue";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy(
        { createNewTask: vi.fn(() => Promise.resolve({ data: { id: "new" } })) },
        {
            get: (target, name) =>
                name in target ? target[name] : () => Promise.resolve({ data: {} }),
        },
    ),
}));

async function openDialog(namedByRule) {
    const pinia = createPinia();

    setActivePinia(pinia);
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");
    const store = useWorkspaceStore();

    store.setTableHeaders([{ name: "name", named_by_rule: namedByRule }]);
    const w = mount(NewTaskDialog, {
        global: {
            plugins: [pinia, router],
            stubs: {
                FormDialog: {
                    props: ["confirmDisabled"],
                    emits: ["confirm"],
                    template:
                        '<div><button data-create :disabled="confirmDisabled" @click="$emit(\'confirm\')" /><slot /></div>',
                },
            },
        },
    });

    store.openNewTaskDialog({});
    await flushPromises();

    return w;
}

describe("NewTaskDialog", () => {
    it("creates a task without a name where the table's rule names it", async () => {
        const w = await openDialog(true);

        expect(w.find("[data-create]").attributes("disabled")).toBeUndefined();
        await w.find("[data-create]").trigger("click");
        await flushPromises();

        expect(workspaceService.createNewTask).toHaveBeenCalledWith(
            expect.objectContaining({ table_id: "t1", name: "" }),
        );
    });

    it("needs a name where no rule names the task", async () => {
        const w = await openDialog(false);

        expect(w.find("[data-create]").attributes("disabled")).toBeDefined();
    });
});
