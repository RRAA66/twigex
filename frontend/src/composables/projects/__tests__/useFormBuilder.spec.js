// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { useFormBuilder } from "@/composables/projects/useFormBuilder";
import formService from "@/services/formService";
import workspaceService from "@/services/workspaceService";
import { useSettingsStore } from "@/store/settings";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("@/services/formService", () => ({
    default: { getForm: vi.fn(), createForm: vi.fn(), updateForm: vi.fn() },
}));
vi.mock("@/services/workspaceService", () => ({
    default: { getWorkspaceNav: vi.fn() },
}));

const nav = {
    tables: [{ id: "t1", headers: [{ id: "h-name", name: "name" }] }],
};

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

async function mountBuilder(path) {
    const pinia = createPinia();

    setActivePinia(pinia);
    useSettingsStore().setLicense({ forms: true });

    const Stub = { template: "<div />" };
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/form/:tid", name: "form-view-create", component: Stub },
            { path: "/p/:id/form/:tid/view/:fid", name: "form-view", component: Stub },
        ],
    });

    await router.push(path);
    await router.isReady();

    let builder;
    const Harness = defineComponent({
        setup() {
            builder = useFormBuilder();

            return () => null;
        },
    });

    mount(Harness, { global: { plugins: [pinia, router] } });
    await flushPromises();

    return { builder, router };
}

describe("useFormBuilder", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        workspaceService.getWorkspaceNav.mockResolvedValue({ data: nav });
    });

    it("offers a new form's master links the tables the grid offers", async () => {
        workspaceService.getWorkspaceNav.mockResolvedValue({
            data: {
                tables: [
                    ...nav.tables,
                    { id: "t2", name: "tbl_2", display_name: { String: "Clients", Valid: true } },
                    { id: "opts", name: "tbl_opts", single_select: true },
                    { id: "link", name: "tbl_link", parent_table_id: "t2" },
                ],
            },
        });
        const { builder } = await mountBuilder("/p/w1/form/t1");

        expect(builder.formData.value.link_tables).toEqual([
            { id: "t2", name: "tbl_2", display_name: "Clients" },
        ]);
    });

    it("keeps the server's master-link tables for a saved form", async () => {
        formService.getForm.mockResolvedValue({
            data: { id: "f1", name: "Intake", fields: [], link_tables: [{ id: "t9", name: "x" }] },
        });
        const { builder } = await mountBuilder("/p/w1/form/t1/view/f1");

        expect(builder.formData.value.link_tables).toEqual([{ id: "t9", name: "x" }]);
    });

    it("opens the created form's own route", async () => {
        formService.createForm.mockResolvedValue({ data: { id: "f9", name: "Intake" } });
        const { builder, router } = await mountBuilder("/p/w1/form/t1");

        expect(await builder.createForm("Intake")).toBe(true);
        await flushPromises();

        expect(formService.createForm).toHaveBeenCalledWith(
            "w1",
            "t1",
            expect.objectContaining({ id: "", name: "Intake" }),
            [expect.objectContaining({ header_name: "name", sort_order: 0 })],
        );
        expect(router.currentRoute.value.name).toBe("form-view");
        expect(router.currentRoute.value.params.fid).toBe("f9");
        expect(formService.getForm).not.toHaveBeenCalled();
    });

    it("renames the form's tab after an update", async () => {
        formService.getForm.mockResolvedValue({ data: { id: "f1", name: "Old", fields: [] } });
        formService.updateForm.mockResolvedValue({ data: { id: "f1", name: "New" } });
        const { builder } = await mountBuilder("/p/w1/form/t1/view/f1");
        const workspaceStore = useWorkspaceStore();

        workspaceStore.setViewTypes([
            { id: "f1", name: "Old" },
            { id: "g1", name: "Grid" },
        ]);

        await builder.updateForm();

        expect(formService.updateForm).toHaveBeenCalledWith(
            "w1",
            "t1",
            "f1",
            expect.objectContaining({ id: "f1" }),
            expect.any(Array),
        );
        expect(workspaceStore.getViewTypes.map((v) => v.name)).toEqual(["New", "Grid"]);
        expect(builder.formData.value.name).toBe("New");
    });

    it("reloads the form when its tab is renamed and nothing is unsaved", async () => {
        formService.getForm
            .mockResolvedValueOnce({ data: { id: "f1", name: "Old", fields: [] } })
            .mockResolvedValueOnce({ data: { id: "f1", name: "Renamed", fields: [] } });
        const { builder } = await mountBuilder("/p/w1/form/t1/view/f1");
        const workspaceStore = useWorkspaceStore();

        workspaceStore.setViewTypes([{ id: "f1", name: "Old" }]);
        await flushPromises();
        workspaceStore.setViewTypes([{ id: "f1", name: "Renamed" }]);
        await flushPromises();

        expect(formService.getForm).toHaveBeenCalledTimes(2);
        expect(builder.formData.value.name).toBe("Renamed");
    });

    it("keeps unsaved changes when the form's tab is renamed", async () => {
        formService.getForm.mockResolvedValue({ data: { id: "f1", name: "Old", fields: [] } });
        const { builder } = await mountBuilder("/p/w1/form/t1/view/f1");
        const workspaceStore = useWorkspaceStore();

        workspaceStore.setViewTypes([{ id: "f1", name: "Old" }]);
        await flushPromises();
        builder.updateSettings({ title: "Signup" });
        workspaceStore.setViewTypes([{ id: "f1", name: "Renamed" }]);
        await flushPromises();

        expect(formService.getForm).toHaveBeenCalledTimes(1);
        expect(builder.formData.value.title).toBe("Signup");
    });

    it("keeps the form of the latest route when an earlier load answers last", async () => {
        const first = deferred();
        const second = deferred();

        formService.getForm.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
        const { builder, router } = await mountBuilder("/p/w1/form/t1/view/f1");

        await router.push("/p/w1/form/t1/view/f2");
        await flushPromises();

        second.resolve({ data: { id: "f2", name: "Second", fields: [] } });
        await flushPromises();
        first.resolve({ data: { id: "f1", name: "First", fields: [] } });
        await flushPromises();

        expect(builder.formData.value).toMatchObject({ id: "f2", name: "Second" });
        expect(builder.status.value).toBe("ready");
    });

    it("keeps the newly opened form when an earlier update answers after the switch", async () => {
        const saved = deferred();

        formService.getForm
            .mockResolvedValueOnce({ data: { id: "f1", name: "First", fields: [] } })
            .mockResolvedValueOnce({ data: { id: "f2", name: "Second", fields: [] } });
        formService.updateForm.mockReturnValue(saved.promise);
        const { builder, router } = await mountBuilder("/p/w1/form/t1/view/f1");

        const update = builder.updateForm();

        await router.push("/p/w1/form/t1/view/f2");
        await flushPromises();
        saved.resolve({ data: { id: "f1", name: "First" } });
        await update;

        expect(builder.formData.value).toMatchObject({ id: "f2", name: "Second" });
    });

    it("stays on the opened form when a create answers after the switch", async () => {
        const created = deferred();

        formService.getForm.mockResolvedValue({ data: { id: "f2", name: "Second", fields: [] } });
        formService.createForm.mockReturnValue(created.promise);
        const { builder, router } = await mountBuilder("/p/w1/form/t1");

        const create = builder.createForm("Intake");

        await router.push("/p/w1/form/t1/view/f2");
        await flushPromises();
        created.resolve({ data: { id: "f9", name: "Intake" } });
        await create;
        await flushPromises();

        expect(router.currentRoute.value.params.fid).toBe("f2");
        expect(builder.formData.value).toMatchObject({ id: "f2", name: "Second" });
    });

    it("reloads when the table changes under the same form route", async () => {
        formService.getForm.mockResolvedValue({ data: { id: "f1", name: "Intake", fields: [] } });
        const { router } = await mountBuilder("/p/w1/form/t1/view/f1");

        await router.push("/p/w1/form/t2/view/f1");
        await flushPromises();

        expect(formService.getForm).toHaveBeenLastCalledWith("w1", "t2", "f1");
    });

    it("changes a field and the order without touching the old objects", async () => {
        const { builder } = await mountBuilder("/p/w1/form/t1");
        const before = builder.formFields.value;

        builder.updateField("name", { label: "Title" });
        builder.updateSettings({ title: "Signup" });

        expect(builder.formFields.value[0].label).toBe("Title");
        expect(before[0].label).not.toBe("Title");
        expect(builder.formData.value.title).toBe("Signup");

        builder.reorderFields([]);

        expect(builder.formFields.value).toEqual([]);
    });

    it("flags an incomplete condition and sends nothing until it is finished", async () => {
        formService.getForm.mockResolvedValue({ data: { id: "f1", name: "Intake", fields: [] } });
        formService.updateForm.mockResolvedValue({ data: { id: "f1", name: "Intake" } });
        const { builder } = await mountBuilder("/p/w1/form/t1/view/f1");

        builder.updateField("name", {
            visibility_rule: { trigger_field: "", operator: "equals", value: "" },
        });

        expect(builder.incompleteFields.value).toEqual([]);

        await builder.updateForm();

        expect(formService.updateForm).not.toHaveBeenCalled();
        expect(builder.incompleteFields.value).toEqual(["name"]);
        expect(await builder.createForm("Copy")).toBe(false);
        expect(formService.createForm).not.toHaveBeenCalled();

        builder.updateField("name", { visibility_rule: null });

        expect(builder.incompleteFields.value).toEqual([]);

        await builder.updateForm();

        expect(formService.updateForm).toHaveBeenCalledTimes(1);
    });
});
