// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import DocumentStateBar from "@/components/Projects/Task/DocumentStateBar.vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { useSettingsStore } from "@/store/settings";

vi.mock("@/services/appService", () => ({
    default: { getDocumentState: vi.fn(), moveDocument: vi.fn() },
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
        await w.find("[data-test=document-submit]").trigger("click");
        w.findComponent(ConfirmDialog).vm.$emit("confirm");
        await flushPromises();

        expect(appService.moveDocument).toHaveBeenCalledWith("w1", "t-inv", "p1", "submit");
        expect(w.emitted("update:closed").at(-1)).toEqual([true]);
        expect(w.find("[data-test=document-submit]").exists()).toBe(false);
        expect(w.find("[data-test=document-cancel]").exists()).toBe(true);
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
});
