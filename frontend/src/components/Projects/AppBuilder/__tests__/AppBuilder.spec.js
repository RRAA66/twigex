// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { h } from "vue";
import { createMemoryHistory, createRouter, RouterView } from "vue-router";
import AppBuilder from "@/components/Projects/AppBuilder/AppBuilder.vue";
import AppSectionCard from "@/components/Projects/AppBuilder/AppSectionCard.vue";
import AppShareDialog from "@/components/Projects/AppBuilder/AppShareDialog.vue";
import AppBuilderView from "@/views/Projects/AppBuilderView.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import FormDialog from "@/components/FormDialog.vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/appService", () => ({
    default: {
        getWorkspaceApp: vi.fn(),
        getAllTablesForUser: vi.fn(),
        getTableFieldsForApp: vi.fn(),
        updateWorkspaceApp: vi.fn(),
        createWorkspaceApp: vi.fn(),
        getAppSessions: vi.fn(),
        getPublicAppListSection: vi.fn(),
    },
}));
vi.mock("@/services/workspaceService", () => ({
    default: { searchWorkspaceMembers: vi.fn().mockResolvedValue({ data: [] }) },
}));

const savedApp = {
    id: "a1",
    name: "Invoices",
    description: "",
    public_token: "tok",
    sections: [
        {
            id: "s1",
            table_id: "t1",
            name: "Lines",
            section_type: "form",
            fields: [{ header_name: "name", label: "Name", visible: true }],
        },
    ],
};

async function mountBuilder({
    permissions = ["update_app"],
    path = "/p/ws/app-builder/a1",
    appId = "a1",
} = {}) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/app-builder/:appId?", name: "app-builder", component: AppBuilder },
            { path: "/app/:token", name: "public-app", component: AppBuilder },
        ],
    });

    await router.push(path);

    const w = mount(AppBuilder, {
        props: { workspaceId: "ws", appId },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return Object.assign(w, { router });
}

async function mountRoutedBuilder() {
    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions: ["update_app"] });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/app-builder/:appId?", name: "app-builder", component: AppBuilderView },
            { path: "/elsewhere", name: "elsewhere", component: { render: () => null } },
        ],
    });

    await router.push("/p/ws/app-builder/a1");

    const w = mount(
        { render: () => h(RouterView) },
        {
            global: { plugins: [pinia, router] },
            attachTo: document.body,
        },
    );

    await flushPromises();

    return { w, router };
}

function typeDialog(w) {
    return w.findAllComponents(FormDialog).find((d) => d.props("title") === "Change section type?");
}

function button(w, label) {
    return w.findAll("button").find((b) => b.text() === label);
}

function nameDialog(w) {
    return w.findAllComponents(FormDialog).find((d) => d.props("title") === "New app");
}

function nameInput() {
    return document.body.querySelector("input[aria-label='App name']");
}

async function nameTheApp(w, name) {
    const input = nameInput();

    input.value = name;
    input.dispatchEvent(new Event("input"));
    await flushPromises();
    nameDialog(w).vm.$emit("confirm");
    await flushPromises();
}

describe("AppBuilder", () => {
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
        appService.getWorkspaceApp.mockResolvedValue({ data: savedApp });
        appService.getAllTablesForUser.mockResolvedValue({ data: [] });
        appService.getTableFieldsForApp.mockResolvedValue({ data: [] });
        appService.getAppSessions.mockResolvedValue({ data: { sessions: [], total: 0 } });
    });

    it("opens on the build tab and marks the tab shown", async () => {
        const w = await mountBuilder();
        const tabs = w.findAll("nav button");

        expect(tabs.map((b) => b.text())).toEqual(["Build", "Preview", "Submissions", "Settings"]);
        expect(tabs[0].attributes("aria-current")).toBe("page");
        expect(w.find("input[aria-label='Section title']").element.value).toBe("Lines");

        await tabs[3].trigger("click");

        expect(tabs[3].attributes("aria-current")).toBe("page");
        expect(tabs[0].attributes("aria-current")).toBeUndefined();
        expect(w.find("textarea").exists()).toBe(true);
        w.unmount();
    });

    it("loads the submissions when their tab is opened", async () => {
        const w = await mountBuilder();

        expect(appService.getAppSessions).not.toHaveBeenCalled();

        await w.findAll("nav button")[2].trigger("click");
        await flushPromises();

        expect(appService.getAppSessions).toHaveBeenCalledWith("ws", "a1", expect.any(Object));
        w.unmount();
    });

    it("opens on the tab a link asks for", async () => {
        const w = await mountBuilder({ path: "/p/ws/app-builder/a1?tab=submissions" });

        await flushPromises();

        expect(w.findAll("nav button")[2].attributes("aria-current")).toBe("page");
        expect(appService.getAppSessions).toHaveBeenCalled();
        w.unmount();
    });

    it("creates a new app on its first save and moves to it", async () => {
        appService.createWorkspaceApp.mockResolvedValue({ data: { id: "a9" } });
        appService.updateWorkspaceApp.mockResolvedValue({ data: { ...savedApp, id: "a9" } });

        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        expect(appService.getWorkspaceApp).not.toHaveBeenCalled();

        await button(w, "Save").trigger("click");
        await flushPromises();
        await nameTheApp(w, "Orders app");

        expect(appService.createWorkspaceApp).toHaveBeenCalledTimes(1);
        expect(w.router.currentRoute.value.params.appId).toBe("a9");
        w.unmount();
    });

    it("asks for the name on the first save of a new app, with the current name selected", async () => {
        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        await button(w, "Save").trigger("click");
        await flushPromises();

        const input = nameInput();

        expect(nameDialog(w).props("open")).toBe(true);
        expect(input.value).toBe("Untitled app");
        expect(input.selectionStart).toBe(0);
        expect(input.selectionEnd).toBe("Untitled app".length);
        expect(appService.createWorkspaceApp).not.toHaveBeenCalled();
        w.unmount();
    });

    it("saves a new app with the name confirmed in the dialog", async () => {
        appService.createWorkspaceApp.mockResolvedValue({ data: { id: "a9" } });
        appService.updateWorkspaceApp.mockImplementation((_ws, id, payload) =>
            Promise.resolve({ data: { ...savedApp, ...payload, id } }),
        );

        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        await button(w, "Save").trigger("click");
        await flushPromises();
        await nameTheApp(w, "  Orders app ");

        expect(nameDialog(w).props("open")).toBe(false);
        expect(appService.createWorkspaceApp.mock.calls[0][1].name).toBe("Orders app");
        expect(appService.updateWorkspaceApp.mock.calls[0][2].name).toBe("Orders app");
        expect(w.find("span.truncate").text()).toBe("Orders app");
        w.unmount();
    });

    it("saves nothing when the name dialog is cancelled", async () => {
        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        await button(w, "Save").trigger("click");
        await flushPromises();
        nameDialog(w).vm.$emit("close");
        await flushPromises();

        expect(nameDialog(w).props("open")).toBe(false);
        expect(appService.createWorkspaceApp).not.toHaveBeenCalled();
        expect(appService.updateWorkspaceApp).not.toHaveBeenCalled();
        expect(w.router.currentRoute.value.params.appId).toBe("new");
        expect(w.find("span.truncate").text()).toBe("Untitled app");
        w.unmount();
    });

    it("refuses a blank name in the dialog", async () => {
        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        await button(w, "Save").trigger("click");
        await flushPromises();
        await nameTheApp(w, "   ");

        expect(nameDialog(w).props("open")).toBe(true);
        expect(nameDialog(w).props("confirmDisabled")).toBe(true);
        expect(document.body.textContent).toContain("Give the app a name.");
        expect(appService.createWorkspaceApp).not.toHaveBeenCalled();
        w.unmount();
    });

    it("does not ask for the name again on later saves", async () => {
        appService.createWorkspaceApp.mockResolvedValue({ data: { id: "a9" } });
        appService.updateWorkspaceApp.mockImplementation((_ws, id, payload) =>
            Promise.resolve({ data: { ...savedApp, ...payload, id } }),
        );

        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        await button(w, "Save").trigger("click");
        await flushPromises();
        await nameTheApp(w, "Orders app");
        await button(w, "Save").trigger("click");
        await flushPromises();

        expect(nameDialog(w).props("open")).toBe(false);
        expect(appService.createWorkspaceApp).toHaveBeenCalledTimes(1);
        expect(appService.updateWorkspaceApp).toHaveBeenCalledTimes(2);
        w.unmount();
    });

    it("keeps the name typed for a new app in its settings once saved", async () => {
        appService.createWorkspaceApp.mockResolvedValue({ data: { id: "a9" } });
        appService.updateWorkspaceApp.mockImplementation((_ws, id, payload) =>
            Promise.resolve({ data: { ...savedApp, ...payload, id } }),
        );

        const w = await mountBuilder({ path: "/p/ws/app-builder/new", appId: "new" });

        await button(w, "Settings").trigger("click");
        await w.find("input[placeholder]").setValue("Order entry");
        await button(w, "Save").trigger("click");
        await flushPromises();

        expect(nameInput().value).toBe("Order entry");

        nameDialog(w).vm.$emit("confirm");
        await flushPromises();

        expect(appService.createWorkspaceApp.mock.calls[0][1].name).toBe("Order entry");
        expect(appService.updateWorkspaceApp.mock.calls[0][2].name).toBe("Order entry");
        expect(w.text()).toContain("Order entry");
        expect(w.text()).not.toContain("Untitled app");
        w.unmount();
    });

    it("explains a missing permission instead of showing an error", async () => {
        appService.getWorkspaceApp.mockRejectedValue({ response: { status: 403 } });
        appService.getAppSessions.mockRejectedValue({ response: { status: 403 } });

        const w = await mountBuilder();

        expect(w.text()).toContain("You do not have access to this app.");
        expect(w.find("nav").exists()).toBe(false);
        expect(useAlertStore().show).toBeFalsy();
        w.unmount();
    });

    it("shows only the submissions of an app the user may not open but whose rows they see", async () => {
        appService.getWorkspaceApp.mockRejectedValue({ response: { status: 403 } });
        appService.getAppSessions.mockResolvedValue({
            data: { sessions: [{ id: "x1", submitted_at: 1 }], total: 1 },
        });

        const w = await mountBuilder({ path: "/p/ws/app-builder/a1?tab=build" });

        expect(w.text()).not.toContain("You do not have access to this app.");
        expect(w.findAll("nav button").map((b) => b.text())).toEqual(["Submissions"]);
        expect(w.text()).toContain("x1");
        expect(button(w, "Save")).toBeUndefined();
        w.unmount();
    });

    it("says when the app is gone", async () => {
        appService.getWorkspaceApp.mockRejectedValue({ response: { status: 404 } });

        const w = await mountBuilder();

        expect(w.text()).toContain("This app could not be found.");
        w.unmount();
    });

    it("offers to try again after a failed load", async () => {
        appService.getWorkspaceApp.mockRejectedValueOnce({ response: { status: 500 } });

        const w = await mountBuilder();

        await button(w, "Try again").trigger("click");
        await flushPromises();

        expect(appService.getWorkspaceApp).toHaveBeenCalledTimes(2);
        expect(w.find("nav").exists()).toBe(true);
        w.unmount();
    });

    it("hides Save from a member who may not change apps", async () => {
        const w = await mountBuilder({ permissions: [] });

        expect(button(w, "Save")).toBeUndefined();
        w.unmount();
    });

    it("shows the app read-only to a member who may not change apps", async () => {
        const w = await mountBuilder({ permissions: [] });

        expect(w.text()).toContain("You can look at this app but not change it.");
        expect(w.find("fieldset").attributes("disabled")).toBeDefined();
        expect(w.find("fieldset input[aria-label='Section title']").element.value).toBe("Lines");

        await w.findAll("nav button")[3].trigger("click");

        expect(w.find("textarea").element.matches(":disabled")).toBe(true);
        w.unmount();
    });

    it("saves the name typed in the settings tab", async () => {
        appService.updateWorkspaceApp.mockResolvedValue({ data: { ...savedApp, name: "Bills" } });

        const w = await mountBuilder();

        await w.findAll("nav button")[3].trigger("click");
        await w.find("input[type='text']").setValue("Bills");

        expect(w.find("span.truncate").text()).toBe("Bills");

        await button(w, "Save").trigger("click");
        await flushPromises();

        expect(appService.updateWorkspaceApp).toHaveBeenCalledWith(
            "ws",
            "a1",
            expect.objectContaining({
                name: "Bills",
                sections: [expect.objectContaining({ id: "s1", table_id: "t1" })],
            }),
        );
        w.unmount();
    });

    it("changes a section's type at once while the app has no submissions", async () => {
        const w = await mountBuilder();

        w.findComponent(AppSectionCard).vm.$emit("changeType", "s1", "list");
        await flushPromises();

        expect(typeDialog(w).props("open")).toBe(false);
        expect(w.findComponent(AppSectionCard).props("section").sectionType).toBe("list");
        w.unmount();
    });

    it("confirms a type change once the app has submissions", async () => {
        appService.getWorkspaceApp.mockResolvedValue({
            data: {
                ...savedApp,
                sections: [
                    ...savedApp.sections,
                    { id: "s2", table_id: "t2", name: "Notes", has_submissions: true, fields: [] },
                ],
            },
        });

        const w = await mountBuilder();

        w.findComponent(AppSectionCard).vm.$emit("changeType", "s1", "list");
        await flushPromises();

        const dialog = typeDialog(w);

        expect(dialog.props("open")).toBe(true);
        expect(dialog.props("destructive")).toBe(true);
        expect(w.findComponent(AppSectionCard).props("section").sectionType).toBe("form");

        dialog.vm.$emit("confirm");
        await flushPromises();

        expect(dialog.props("open")).toBe(false);
        expect(w.findComponent(AppSectionCard).props("section").sectionType).toBe("list");
        w.unmount();
    });

    it("shares the app's public link", async () => {
        const w = await mountBuilder();

        await button(w, "App link").trigger("click");

        const dialog = w.findComponent(AppShareDialog);

        expect(dialog.props("open")).toBe(true);
        expect(document.body.querySelector("input[readonly]").value).toBe(
            `${window.location.origin}/app/tok`,
        );
        w.unmount();
    });

    it("asks before leaving an app with unsaved changes", async () => {
        const { w, router } = await mountRoutedBuilder();

        await w.findAll("nav button")[3].trigger("click");
        await w.find("input[type='text']").setValue("Renamed");

        router.push("/elsewhere");
        await flushPromises();

        const dialog = w.findComponent(ConfirmDialog);

        expect(dialog.props("open")).toBe(true);
        expect(router.currentRoute.value.name).toBe("app-builder");

        dialog.vm.$emit("close");
        await flushPromises();
        expect(router.currentRoute.value.name).toBe("app-builder");

        router.push("/elsewhere");
        await flushPromises();
        w.findComponent(ConfirmDialog).vm.$emit("confirm");
        await flushPromises();
        expect(router.currentRoute.value.name).toBe("elsewhere");
        w.unmount();
    });

    it("leaves an unchanged app without asking, and starts afresh on the next app", async () => {
        const { w, router } = await mountRoutedBuilder();
        const first = w.findComponent(AppBuilder).vm;

        await router.push("/p/ws/app-builder/a2");
        await flushPromises();

        expect(w.findComponent(ConfirmDialog).props("open")).toBe(false);
        expect(w.findComponent(AppBuilder).vm).not.toBe(first);
        w.unmount();
    });

    it("warns the browser before a reload loses changes", async () => {
        const w = await mountBuilder();
        const unload = () => {
            const event = new Event("beforeunload", { cancelable: true });

            window.dispatchEvent(event);

            return event.defaultPrevented;
        };

        expect(unload()).toBe(false);

        await w.findAll("nav button")[3].trigger("click");
        await w.find("input[type='text']").setValue("Renamed");

        expect(unload()).toBe(true);
        w.unmount();
        expect(unload()).toBe(false);
    });
});
