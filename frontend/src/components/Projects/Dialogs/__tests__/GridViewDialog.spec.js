// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import GridViewDialog from "@/components/Projects/Dialogs/GridViewDialog.vue";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy(
        { updateTableLink: vi.fn() },
        {
            get: (target, name) => (name in target ? target[name] : () => new Promise(() => {})),
        },
    ),
}));

const locked = Object.assign(new Error("locked"), {
    response: { data: { id: "workspace.field_locked" } },
});

async function mountDialog(props = {}, tablePermissions = []) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({
        permissions: ["view_grid"],
        per_table_mode: true,
        table_permissions: tablePermissions,
    });
    useWorkspaceStore().setTableID("source");

    const Stub = { template: "<div />" };
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/grid/:tid", name: "grid-view", component: Stub }],
    });

    await router.push("/p/ws/grid/source");

    const w = mount(GridViewDialog, {
        props: {
            isOpen: false,
            workspaceId: "ws",
            tableId: "target",
            field: "client",
            editItemLink: { id: "row1" },
            linkedID: "junction",
            currentLinkedIDs: [],
            ...props,
        },
        global: { plugins: [pinia, router], stubs: { GridView: true } },
        attachTo: document.body,
    });

    await w.setProps({ isOpen: true });
    await flushPromises();

    return w;
}

function save() {
    [...document.body.querySelectorAll("button")]
        .find((b) => b.textContent.trim() === "Save")
        .click();
}

const overrideOf = (call) => workspaceService.updateTableLink.mock.calls[call][0].override;

describe("GridViewDialog", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        document.body.innerHTML = "";
        vi.stubGlobal(
            "ResizeObserver",
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            },
        );
    });

    it("asks a role that may edit the source table's locked fields, then retries", async () => {
        workspaceService.updateTableLink
            .mockRejectedValueOnce(locked)
            .mockResolvedValueOnce({ data: {} });

        const w = await mountDialog({}, [{ table_id: "source", action: "edit_locked_fields" }]);

        save();
        await flushPromises();

        const confirm = w.findComponent(ConfirmDialog);

        expect(overrideOf(0)).toBe(false);
        expect(confirm.props("open")).toBe(true);

        confirm.vm.$emit("confirm");
        await flushPromises();

        expect(overrideOf(1)).toBe(true);
        w.unmount();
    });

    it("does not offer the override for a lock grant on the linked table", async () => {
        workspaceService.updateTableLink.mockRejectedValueOnce(locked);

        const w = await mountDialog({}, [{ table_id: "target", action: "edit_locked_fields" }]);

        save();
        await flushPromises();

        expect(w.findComponent(ConfirmDialog).props("open")).toBe(false);
        w.unmount();
    });

    it("sends an override confirmed before the dialog opened without asking again", async () => {
        workspaceService.updateTableLink.mockResolvedValueOnce({ data: {} });

        const w = await mountDialog({ lockOverride: true }, [
            { table_id: "source", action: "edit_locked_fields" },
        ]);

        save();
        await flushPromises();

        expect(workspaceService.updateTableLink).toHaveBeenCalledTimes(1);
        expect(overrideOf(0)).toBe(true);
        expect(w.findComponent(ConfirmDialog).props("open")).toBe(false);
        w.unmount();
    });

    it("passes on the locks a single-select save put on the row", async () => {
        workspaceService.updateTableLink.mockResolvedValueOnce({
            data: { id: "won", name: "Won", locked_fields: ["notes"] },
        });

        const w = await mountDialog({ field: "stage", singleSelect: true });

        save();
        await flushPromises();

        expect(w.emitted("saved")[0][0]).toMatchObject({
            taskId: "row1",
            field: "stage",
            lockedFields: ["notes"],
        });
        w.unmount();
    });
});
