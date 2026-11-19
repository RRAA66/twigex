// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import AppList from "@/components/Projects/AppBuilder/AppList.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/appService", () => ({
    default: {
        getWorkspaceApps: vi.fn(),
        deleteWorkspaceApp: vi.fn(),
        createWorkspaceApp: vi.fn(),
    },
}));

async function mountList(permissions = ["delete_app"]) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/app-builder/:appId?", name: "app-builder", component: AppList }],
    });

    await router.push("/p/ws/app-builder");

    const w = mount(AppList, {
        props: { workspaceId: "ws" },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("AppList", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.stubGlobal(
            "ResizeObserver",
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            },
        );
        appService.getWorkspaceApps.mockResolvedValue({ data: [{ id: "a1", name: "Orders" }] });
        appService.deleteWorkspaceApp.mockResolvedValue({});
    });

    it("asks before deleting an app, and says its submissions go too", async () => {
        const w = await mountList();

        await w.find('button[aria-label="Delete Orders"]').trigger("click");
        await flushPromises();

        expect(appService.deleteWorkspaceApp).not.toHaveBeenCalled();

        const dialog = w.findComponent(ConfirmDialog);

        expect(dialog.props("open")).toBe(true);
        expect(dialog.props("message")).toContain("Orders");
        expect(dialog.props("message")).toContain("submissions");

        dialog.vm.$emit("confirm");
        await flushPromises();

        expect(appService.deleteWorkspaceApp).toHaveBeenCalledWith("ws", "a1");
        expect(w.text()).not.toContain("Orders");
        w.unmount();
    });

    it("keeps the app when the question is dismissed", async () => {
        const w = await mountList();

        await w.find('button[aria-label="Delete Orders"]').trigger("click");
        w.findComponent(ConfirmDialog).vm.$emit("close");
        await flushPromises();

        expect(appService.deleteWorkspaceApp).not.toHaveBeenCalled();
        expect(w.text()).toContain("Orders");
        w.unmount();
    });

    it("says plainly when the member may not see the workspace's apps", async () => {
        appService.getWorkspaceApps.mockRejectedValue({
            response: { status: 403, data: { error: "You do not have permission" } },
        });

        const w = await mountList([]);

        expect(w.text()).toContain("You do not have access to the apps of this workspace.");
        expect(w.text()).not.toContain("No apps yet");
        expect(useAlertStore().show).toBeFalsy();
        w.unmount();
    });
});
