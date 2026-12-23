// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import FieldEditorPopover from "@/components/Projects/Grid/FieldEditorPopover.vue";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { useSettingsStore } from "@/store/settings";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getWorkspaceNav: vi.fn(),
        setFieldSingleLink: vi.fn(),
        updateFieldFormula: vi.fn(),
        updateDisplayName: vi.fn(),
        createNewField: vi.fn(),
    },
}));

const target = { id: "t2", name: "clients", single_select: false, parent_table_id: "" };
const junction = { id: "j1", name: "j", single_select: false, parent_table_id: "t2" };
const linkField = {
    name: "client",
    display_name: "Client",
    header_usage: "link",
    linked_id: "j1",
    single_link: false,
};
const qty = { name: "qty", display_name: "Qty", header_usage: "number" };

async function mountPopover({ appBuilder = true } = {}) {
    const pinia = createPinia();

    setActivePinia(pinia);

    const settingsStore = useSettingsStore();

    settingsStore.setConfig({ FeatureFlags: { AppBuilder: appBuilder }, EnterpriseModule: true });
    settingsStore.setLicense({ workspace_roles: true });

    const Stub = { template: "<div />" };
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/p/:id/grid/:tid", name: "grid-view", component: Stub }],
    });

    await router.push("/p/ws/grid/t1");

    return mount(FieldEditorPopover, {
        props: { tableId: "t1", tableHeaders: [qty, linkField], canManageFields: true },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });
}

async function edit(w, field) {
    await w.vm.edit(field, document.body);
    await flushPromises();
}

function bodyButton(label) {
    return [...document.body.querySelectorAll("button")].find(
        (b) => b.textContent.trim() === label,
    );
}

function singleLinkBox() {
    const label = [...document.body.querySelectorAll("label")].find(
        (l) => l.textContent.trim() === "Only allow one linked record",
    );

    return label && document.getElementById(label.getAttribute("for"));
}

describe("FieldEditorPopover", () => {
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
        document.body.innerHTML = "";
        workspaceService.getWorkspaceNav.mockResolvedValue({
            data: { tables: [target, junction], children: [] },
        });
    });

    it("does not offer one-record links while App Builder is off", async () => {
        const w = await mountPopover({ appBuilder: false });

        await edit(w, linkField);
        expect(singleLinkBox()).toBeFalsy();
        bodyButton("Save").click();
        await flushPromises();

        expect(workspaceService.setFieldSingleLink).not.toHaveBeenCalled();
        w.unmount();
    });

    it("asks before cutting links down to one, then sends the forced change", async () => {
        workspaceService.setFieldSingleLink
            .mockResolvedValueOnce({ data: { needs_confirmation: true, affected_rows: 3 } })
            .mockResolvedValueOnce({ data: {} });

        const w = await mountPopover();

        await edit(w, linkField);
        singleLinkBox().click();
        await flushPromises();
        bodyButton("Save").click();
        await flushPromises();

        const dialog = w.findComponent(ConfirmDialog);

        expect(workspaceService.setFieldSingleLink).toHaveBeenCalledWith(
            "ws",
            "t1",
            "client",
            true,
            false,
        );
        expect(dialog.props("open")).toBe(true);
        expect(dialog.props("message")).toContain("3 rows already link");

        dialog.vm.$emit("confirm");
        await flushPromises();

        expect(workspaceService.setFieldSingleLink).toHaveBeenLastCalledWith(
            "ws",
            "t1",
            "client",
            true,
            true,
        );
        expect(w.emitted("update-header")).toEqual([["client", { single_link: true }]]);
        w.unmount();
    });

    it("leaves the field as it was when the cut is cancelled", async () => {
        workspaceService.setFieldSingleLink.mockResolvedValueOnce({
            data: { needs_confirmation: true, affected_rows: 1 },
        });

        const w = await mountPopover();

        await edit(w, linkField);
        singleLinkBox().click();
        await flushPromises();
        bodyButton("Save").click();
        await flushPromises();
        w.findComponent(ConfirmDialog).vm.$emit("close");
        await flushPromises();

        expect(singleLinkBox().checked).toBe(false);
        expect(workspaceService.setFieldSingleLink).toHaveBeenCalledTimes(1);
        expect(w.emitted("update-header")).toBeUndefined();
        w.unmount();
    });

    it("starts the next field without the last one's single-link choice", async () => {
        const w = await mountPopover();

        await edit(w, { ...linkField, single_link: true });
        expect(singleLinkBox().checked).toBe(true);

        bodyButton("Cancel").click();
        await flushPromises();
        await edit(w, { ...linkField, name: "other", single_link: false });

        expect(singleLinkBox().checked).toBe(false);
        w.unmount();
    });

    it("stays open when an option of a select inside it is clicked", async () => {
        const w = await mountPopover();

        await edit(w, { ...qty, header_usage: "calculations", formula: { name: "SUM", args: [] } });

        const listbox = document.createElement("ul");
        const option = document.createElement("li");

        listbox.setAttribute("role", "listbox");
        listbox.appendChild(option);
        document.body.appendChild(listbox);
        option.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
        await flushPromises();

        expect(bodyButton("Save")).toBeTruthy();

        document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
        await flushPromises();

        expect(bodyButton("Save")).toBeFalsy();
        w.unmount();
    });

    it("refuses to save an advanced formula that does not parse", async () => {
        const w = await mountPopover();
        const showError = vi.spyOn(useAlertStore(), "showError");

        await edit(w, {
            name: "total",
            display_name: "Total",
            header_usage: "calculations",
            formula: { type: "expression", source: "[Qty] *" },
        });
        bodyButton("Save").click();
        await flushPromises();

        expect(workspaceService.updateFieldFormula).not.toHaveBeenCalled();
        expect(showError).toHaveBeenCalled();
        w.unmount();
    });

    it("gives a calculation field room for its three tab names and lets them wrap", async () => {
        const w = await mountPopover();

        await edit(w, {
            name: "total",
            display_name: "Total",
            header_usage: "calculations",
            formula: { name: "SUM", args: [] },
        });

        const panel = document.body.querySelector("div.z-\\[60\\]");
        const tabs = document.body.querySelector("[aria-pressed]").parentElement;

        expect(panel.style.maxWidth).toContain("100vw");
        expect(tabs.className).toContain("flex-wrap");
        expect(tabs.querySelector("button").className).not.toContain("truncate");
        w.unmount();
    });

    it("keeps the narrow popover for other field types", async () => {
        const w = await mountPopover();

        await edit(w, qty);

        expect(document.body.querySelector("div.z-\\[60\\]").style.maxWidth).toBe("250px");
        w.unmount();
    });

    it("does not create a field without a name", async () => {
        const w = await mountPopover();
        const showError = vi.spyOn(useAlertStore(), "showError");

        await w.vm.toggle({ currentTarget: document.body });
        await flushPromises();
        bodyButton("Create").click();
        await flushPromises();

        expect(workspaceService.createNewField).not.toHaveBeenCalled();
        expect(showError).toHaveBeenCalledWith("Type a name for the field.");
        w.unmount();
    });
});
