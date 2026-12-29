// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import DocumentStateBar from "@/components/Projects/Task/DocumentStateBar.vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import workspaceService from "@/services/workspaceService";
import { useSettingsStore } from "@/store/settings";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/appService", () => ({
    default: { getDocumentState: vi.fn(), moveDocument: vi.fn(), amendDocument: vi.fn() },
}));

vi.mock("@/services/workspaceService", () => ({
    default: { getItemForTableByID: vi.fn() },
}));

let deliver = () => {};

vi.mock("@/js/websocket", () => ({
    onProjectChange: (listener) => {
        deliver = listener;

        return () => {};
    },
}));

async function mountBar(state, { appBuilder = true, canEdit = true } = {}) {
    setActivePinia(createPinia());
    useSettingsStore().setConfig({
        FeatureFlags: { AppBuilder: appBuilder },
        EnterpriseModule: true,
    });
    useSettingsStore().setLicense({ workspace_roles: true });
    appService.getDocumentState.mockResolvedValue({ data: state });

    const w = mount(DocumentStateBar, {
        props: { workspaceId: "w1", tableId: "t-inv", taskId: "p1", canEdit },
        global: { stubs: { ConfirmDialog: true } },
    });

    await flushPromises();

    return w;
}

describe("DocumentStateBar", () => {
    beforeEach(() => vi.clearAllMocks());

    it("submits a draft once confirmed and closes the row", async () => {
        const w = await mountBar({ kind: "document", state: "draft" });

        expect(w.emitted("update:closed").at(-1)).toEqual([false]);
        expect(w.find("[data-test=document-cancel]").exists()).toBe(false);

        appService.moveDocument.mockResolvedValue({
            data: { kind: "document", state: "submitted" },
        });
        vi.spyOn(useWorkspaceStore(), "bumpGridReloadToken");
        await w.find("[data-test=document-submit]").trigger("click");
        w.findComponent(ConfirmDialog).vm.$emit("confirm");
        await flushPromises();

        expect(appService.moveDocument).toHaveBeenCalledWith("w1", "t-inv", "p1", "submit");
        expect(useWorkspaceStore().bumpGridReloadToken).toHaveBeenCalled();
        expect(w.emitted("update:closed").at(-1)).toEqual([true]);
        expect(w.find("[data-test=document-submit]").exists()).toBe(false);
        expect(w.find("[data-test=document-cancel]").exists()).toBe(true);
    });

    it("amends a cancelled document once confirmed, and then shows where the copy is", async () => {
        const w = await mountBar({ kind: "document", state: "cancelled" });

        appService.amendDocument.mockResolvedValue({ data: { id: "p2", name: "INV-1-1" } });
        appService.getDocumentState.mockResolvedValue({
            data: {
                kind: "document",
                state: "cancelled",
                amended_by: [{ id: "p2", name: "INV-1-1" }],
            },
        });
        await w.find("[data-test=document-amend]").trigger("click");
        w.findComponent(ConfirmDialog).vm.$emit("confirm");
        await flushPromises();

        expect(appService.amendDocument).toHaveBeenCalledWith("w1", "t-inv", "p1");
        expect(useWorkspaceStore().gridReloadToken).toBe(1);
        expect(w.text()).toContain("Amended as INV-1-1");
        expect(w.find("[data-test=document-amend]").exists()).toBe(false);
    });

    it("offers no Amend on a document that already has an amended copy, and joins the sentences", async () => {
        const w = await mountBar({
            kind: "document",
            state: "cancelled",
            amended_by: [{ id: "p2", name: "INV-1-1" }],
        });

        expect(w.find("[data-test=document-amend]").exists()).toBe(false);
        expect(w.text()).toContain("can no longer be changed. Amended as INV-1-1");
    });

    it("offers Amend only on a cancelled document, and shows a copy's origin", async () => {
        let w = await mountBar({ kind: "document", state: "submitted" });

        expect(w.find("[data-test=document-amend]").exists()).toBe(false);

        w = await mountBar({
            kind: "document",
            state: "draft",
            amended_from: { id: "p0", name: "INV-1" },
        });
        expect(w.find("[data-test=document-amend]").exists()).toBe(false);
        expect(w.text()).toContain("Amended from INV-1");

        w = await mountBar({ kind: "document", state: "cancelled" }, { canEdit: false });
        expect(w.find("[data-test=document-amend]").exists()).toBe(false);
    });

    it("opens the other document when its name is clicked", async () => {
        const w = await mountBar({
            kind: "document",
            state: "draft",
            amended_from: { id: "p0", name: "INV-1" },
        });

        workspaceService.getItemForTableByID.mockResolvedValue({
            data: { item: { id: "p0", name: "INV-1" } },
        });
        await w.find("[data-test=document-open]").trigger("click");
        await flushPromises();

        expect(workspaceService.getItemForTableByID).toHaveBeenCalledWith({
            workspace_id: "w1",
            table_id: "t-inv",
            task_id: "p0",
        });
        expect(useWorkspaceStore().getSelectedItem.id).toBe("p0");
    });

    it("names the way out of the cancel confirm Keep document, and leaves Submit's as Cancel", async () => {
        const w = await mountBar({ kind: "document", state: "submitted" });

        await w.find("[data-test=document-cancel]").trigger("click");

        const dialog = w.findComponent(ConfirmDialog);

        expect(dialog.props("confirmLabel")).toBe("Cancel document");
        expect(dialog.props("cancelLabel")).toBe("Keep document");

        dialog.vm.$emit("close");
        await flushPromises();

        expect(appService.moveDocument).not.toHaveBeenCalled();

        const draft = await mountBar({ kind: "document", state: "draft" });

        await draft.find("[data-test=document-submit]").trigger("click");
        expect(draft.findComponent(ConfirmDialog).props("cancelLabel")).toBe("");
    });

    it("offers no move to whoever may not edit the row", async () => {
        const w = await mountBar({ kind: "document", state: "draft" }, { canEdit: false });

        expect(w.find("[data-test=document-state]").exists()).toBe(true);
        expect(w.find("[data-test=document-submit]").exists()).toBe(false);
    });

    it("shows a line of a submitted document as closed, and of a draft not at all", async () => {
        let w = await mountBar({ kind: "line", state: "submitted", parent_id: "p1" });

        expect(w.text()).toContain("submitted document");
        expect(w.emitted("update:closed").at(-1)).toEqual([true]);

        w = await mountBar({ kind: "line", state: "draft", parent_id: "p1" });
        expect(w.find("[data-test=document-state]").exists()).toBe(false);
    });

    it("asks nothing while App Builder is off", async () => {
        const w = await mountBar({ kind: "document", state: "draft" }, { appBuilder: false });

        expect(appService.getDocumentState).not.toHaveBeenCalled();
        expect(w.find("[data-test=document-state]").exists()).toBe(false);
    });

    it("shows a refused move and reads the state again", async () => {
        const w = await mountBar({ kind: "document", state: "draft" });
        const alerts = useAlertStore();
        const showError = vi.spyOn(alerts, "showError");

        appService.moveDocument.mockRejectedValue({
            response: { data: { message: "This document is submitted or cancelled" } },
        });
        appService.getDocumentState.mockResolvedValue({
            data: { kind: "document", state: "submitted" },
        });
        await w.find("[data-test=document-submit]").trigger("click");
        w.findComponent(ConfirmDialog).vm.$emit("confirm");
        await flushPromises();

        expect(showError).toHaveBeenCalled();
        expect(w.emitted("update:closed").at(-1)).toEqual([true]);
    });
    it("follows a move made on another screen, for the document and for its lines", async () => {
        const w = await mountBar({ kind: "document", state: "draft" });

        appService.getDocumentState.mockResolvedValue({
            data: { kind: "document", state: "submitted" },
        });
        deliver({ type: "task_updated", table_id: "t-other", task: { id: "p1" } });
        deliver({ type: "task_updated", table_id: "t-inv", task: { id: "p9" } });
        await flushPromises();

        expect(appService.getDocumentState).toHaveBeenCalledTimes(1);

        deliver({ type: "task_updated", table_id: "t-inv", task: { id: "p1" } });
        await flushPromises();

        expect(w.find("[data-test=document-cancel]").exists()).toBe(true);
        expect(w.emitted("update:closed").at(-1)).toEqual([true]);

        const line = await mountBar({ kind: "line", state: "draft", parent_id: "d1" });

        expect(line.find("[data-test=document-state]").exists()).toBe(false);

        appService.getDocumentState.mockResolvedValue({
            data: { kind: "line", state: "submitted", parent_id: "d1" },
        });
        deliver({ type: "task_updated", table_id: "t-docs", row: { id: "d1" } });
        await flushPromises();

        expect(line.find("[data-test=document-state]").exists()).toBe(true);
    });
});
