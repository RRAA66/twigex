// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { ref } from "vue";
import { NEW_APP_ID, appDraft, useAppBuilder } from "@/composables/projects/useAppBuilder";
import appService from "@/services/appService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";

vi.mock("@/services/appService", () => ({
    default: {
        getWorkspaceApp: vi.fn(),
        getAllTablesForUser: vi.fn().mockResolvedValue({ data: [] }),
        updateWorkspaceApp: vi.fn(),
        createWorkspaceApp: vi.fn(),
        getAppSessions: vi.fn(),
        getTableRules: vi.fn(),
    },
}));
vi.mock("@/services/workspaceService", () => ({
    default: { searchWorkspaceMembers: vi.fn().mockResolvedValue({ data: [] }) },
}));

function deferred() {
    let resolve;
    const promise = new Promise((r) => {
        resolve = r;
    });

    return { promise, resolve };
}

function app(id, name) {
    return { id, name, sections: [] };
}

function setup(appId = "a1") {
    const id = ref(appId);
    const builder = useAppBuilder(ref("ws"), id);

    return { id, builder };
}

describe("useAppBuilder", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setActivePinia(createPinia());
    });

    it("keeps the app the route moved to when an earlier load answers late", async () => {
        const first = deferred();
        const second = deferred();

        appService.getWorkspaceApp.mockReturnValueOnce(first.promise);
        appService.getWorkspaceApp.mockReturnValueOnce(second.promise);

        const { id, builder } = setup();

        id.value = "a2";
        await flushPromises();

        second.resolve({ data: app("a2", "Second") });
        await flushPromises();
        first.resolve({ data: app("a1", "First") });
        await flushPromises();

        expect(builder.currentApp.value.name).toBe("Second");
        expect(builder.status.value).toBe("ready");
    });

    it("ignores a late failure of an earlier load", async () => {
        const first = deferred();

        appService.getWorkspaceApp.mockReturnValueOnce(
            first.promise.then(() => Promise.reject({})),
        );
        appService.getWorkspaceApp.mockResolvedValueOnce({ data: app("a2", "Second") });

        const { id, builder } = setup();

        id.value = "a2";
        await flushPromises();
        first.resolve();
        await flushPromises();

        expect(builder.status.value).toBe("ready");
        expect(useAlertStore().show).toBeFalsy();
    });

    it.each([
        [403, "forbidden"],
        [404, "not_found"],
        [500, "failed"],
    ])("turns a %i into the %s state", async (code, status) => {
        appService.getWorkspaceApp.mockRejectedValue({ response: { status: code } });
        appService.getAppSessions.mockRejectedValue({ response: { status: 403 } });

        const { builder } = setup();

        await flushPromises();

        expect(builder.status.value).toBe(status);
        expect(Boolean(useAlertStore().show)).toBe(status === "failed");
    });

    it("opens only the submissions when the app is refused but its submissions are not", async () => {
        appService.getWorkspaceApp.mockRejectedValue({ response: { status: 403 } });
        appService.getAppSessions.mockResolvedValue({ data: { sessions: [], total: 0 } });

        const { builder } = setup();

        await flushPromises();

        expect(builder.status.value).toBe("submissions_only");
        expect(appService.getAppSessions).toHaveBeenCalledWith("ws", "a1", { limit: 1 });
    });

    it("does not save before the app has loaded", async () => {
        appService.getWorkspaceApp.mockReturnValue(new Promise(() => {}));

        const { builder } = setup();

        await builder.saveApp();

        expect(appService.updateWorkspaceApp).not.toHaveBeenCalled();
    });

    it("does not save a section that has no Name and no name rule, and says which", async () => {
        const saved = {
            id: "a1",
            name: "App",
            sections: [{ id: "s1", table_id: "t1", table_display_name: "Orders", fields: [] }],
        };

        appService.getWorkspaceApp.mockResolvedValue({ data: saved });

        const { builder } = setup();

        await flushPromises();
        await builder.saveApp();

        expect(appService.updateWorkspaceApp).not.toHaveBeenCalled();
        expect(builder.nameFillErrors.s1).toBe(true);
        expect(useAlertStore().message).toContain("Orders");
    });

    it("keeps a section's own workspace when the app is saved again", async () => {
        const saved = {
            id: "a1",
            name: "App",
            sections: [
                {
                    id: "s1",
                    table_id: "t1",
                    workspace_id: "other",
                    fields: [{ header_name: "name", visible: true }],
                },
            ],
        };

        appService.getWorkspaceApp.mockResolvedValue({ data: saved });
        appService.updateWorkspaceApp.mockResolvedValue({ data: saved });

        const { builder } = setup();

        await flushPromises();
        await builder.saveApp();

        const payload = appService.updateWorkspaceApp.mock.calls[0][2];

        expect(payload.sections[0].workspace_id).toBe("other");
    });

    it("saves sections without an access level", async () => {
        const saved = {
            id: "a1",
            name: "App",
            sections: [
                {
                    id: "s1",
                    table_id: "t1",
                    perm_level: 2,
                    fields: [{ header_name: "name", visible: true }],
                },
            ],
        };

        appService.getWorkspaceApp.mockResolvedValue({ data: saved });
        appService.updateWorkspaceApp.mockResolvedValue({ data: saved });

        const { builder } = setup();

        await flushPromises();
        await builder.saveApp();

        const payload = appService.updateWorkspaceApp.mock.calls[0][2];

        expect(payload.sections[0]).not.toHaveProperty("perm_level");
    });

    it("keeps a section's own title, and falls back to its table's name when emptied", async () => {
        const saved = {
            id: "a1",
            name: "App",
            sections: [
                {
                    id: "s1",
                    table_id: "t1",
                    name: "Invoice",
                    table_display_name: "Sales invoices",
                    fields: [{ header_name: "name", visible: true }],
                },
                {
                    id: "s2",
                    table_id: "t2",
                    name: "Items",
                    table_display_name: "Invoice items",
                    fields: [{ header_name: "name", visible: true }],
                },
            ],
        };

        appService.getWorkspaceApp.mockResolvedValue({ data: saved });
        appService.updateWorkspaceApp.mockResolvedValue({ data: saved });

        const { builder } = setup();

        await flushPromises();
        expect(builder.currentApp.value.sections[0].title).toBe("Invoice");
        expect(builder.currentApp.value.sections[0].tableName).toBe("Sales invoices");

        builder.currentApp.value.sections[1].title = "  ";
        await builder.saveApp();

        const payload = appService.updateWorkspaceApp.mock.calls[0][2];

        expect(payload.sections.map((s) => s.name)).toEqual(["Invoice", "Invoice items"]);
    });

    it("keeps the table field's name of each loaded field", async () => {
        appService.getWorkspaceApp.mockResolvedValue({
            data: {
                id: "a1",
                name: "App",
                sections: [
                    {
                        id: "s1",
                        table_id: "t1",
                        fields: [{ header_name: "ca9c7", label: "", display_name: "Notes" }],
                    },
                ],
            },
        });

        const { builder } = setup();

        await flushPromises();

        expect(builder.currentApp.value.sections[0].fields[0].displayName).toBe("Notes");
    });

    it("keeps an edit made while the save was on its way", async () => {
        const saving = deferred();
        const loaded = {
            id: "a1",
            name: "App",
            sections: [
                {
                    id: "s1",
                    table_id: "t1",
                    fields: [{ header_name: "qty", label: "Qty", visible: true }],
                },
            ],
        };

        appService.getWorkspaceApp.mockResolvedValue({ data: loaded });
        appService.updateWorkspaceApp.mockReturnValue(saving.promise);

        const { builder } = setup();

        await flushPromises();
        const pending = builder.saveApp();

        builder.updateApp({ name: "Renamed" });
        builder.updateField("s1", "qty", { label: "Quantity" });
        saving.resolve({ data: loaded });
        await pending;

        expect(builder.currentApp.value.name).toBe("Renamed");
        expect(builder.currentApp.value.sections[0].fields[0].label).toBe("Quantity");
        expect(builder.isDirty.value).toBe(true);
    });

    it("counts the app as changed only after an edit, until it is saved", async () => {
        const loaded = { id: "a1", name: "App", sections: [] };

        appService.getWorkspaceApp.mockResolvedValue({ data: loaded });
        appService.updateWorkspaceApp.mockResolvedValue({
            data: { ...loaded, name: "Renamed" },
        });

        const { builder } = setup();

        await flushPromises();
        expect(builder.isDirty.value).toBe(false);

        builder.updateApp({ name: "Renamed" });
        expect(builder.isDirty.value).toBe(true);

        await builder.saveApp();
        expect(builder.isDirty.value).toBe(false);
    });

    it("creates a new app only when it is first saved, and only once", async () => {
        appService.createWorkspaceApp.mockResolvedValue({ data: app("a9", "Untitled app") });
        appService.updateWorkspaceApp.mockResolvedValue({ data: app("a9", "Orders") });

        const { builder } = setup(NEW_APP_ID);

        await flushPromises();
        expect(appService.getWorkspaceApp).not.toHaveBeenCalled();
        expect(builder.status.value).toBe("ready");
        expect(builder.isDirty.value).toBe(false);
        expect(appService.createWorkspaceApp).not.toHaveBeenCalled();

        builder.updateApp({ name: "Orders" });
        await builder.saveApp();
        await builder.saveApp();

        expect(appService.createWorkspaceApp).toHaveBeenCalledTimes(1);
        expect(appService.createWorkspaceApp.mock.calls[0][1].name).toBe("Orders");
        expect(appService.updateWorkspaceApp).toHaveBeenCalledWith("ws", "a9", expect.any(Object));
        expect(builder.currentApp.value.id).toBe("a9");
    });

    it("asks before changing a section type when another section has submissions", async () => {
        appService.getWorkspaceApp.mockResolvedValue({
            data: {
                id: "a1",
                name: "App",
                sections: [
                    { id: "s1", table_id: "t1", has_submissions: true, fields: [] },
                    { id: "s2", table_id: "t2", fields: [] },
                ],
            },
        });

        const { builder } = setup();

        await flushPromises();
        builder.changeSectionType("s2", "repeating");

        expect(builder.typeChangeConfirm.show).toBe(true);
        expect(builder.currentApp.value.sections[1].sectionType).toBe("form");
    });

    it("keeps a table's calculation columns as fields", async () => {
        appService.getWorkspaceApp.mockResolvedValue({ data: app("a1", "App") });
        appService.getAllTablesForUser.mockResolvedValueOnce({
            data: [
                {
                    id: "t1",
                    name: "lines",
                    headers: [
                        { name: "qty", header_usage: "number" },
                        {
                            name: "total",
                            header_usage: "calculations",
                            formula: { name: "SUM", args: [] },
                        },
                    ],
                    options: [{ id: "v1", name: "Kanban", order: "not json" }],
                },
            ],
        });

        const { builder } = setup();

        await flushPromises();

        const [table] = builder.availableTables.value;

        expect(table.headers.map((h) => h.name)).toEqual(["qty", "total"]);
        expect(table.views[0].order).toEqual([]);

        builder.addSection(table);

        expect(builder.currentApp.value.sections[0].fields[1]).toMatchObject({
            name: "total",
            fieldType: "calculations",
            formula: { name: "SUM", args: [] },
            required: false,
        });
    });

    it("starts a section from its table's rules: a name by rule, lines as repeating", async () => {
        appService.getWorkspaceApp.mockResolvedValue({ data: app("a1", "App") });
        appService.getAllTablesForUser.mockResolvedValue({
            data: [
                { id: "inv", name: "Invoices", headers: [{ name: "name" }] },
                { id: "lines", name: "Lines", headers: [{ name: "name" }] },
            ],
        });
        appService.getTableRules.mockImplementation((_ws, tableId) =>
            Promise.resolve({
                data:
                    tableId === "inv"
                        ? { rules: { rules: { name_from: { field: "number" } } } }
                        : { rules: { lines_of_table_id: "inv", rules: {} } },
            }),
        );

        const { builder } = setup();

        await flushPromises();
        builder.availableTables.value.forEach((t) => builder.addSection(t));
        await flushPromises();

        const [inv, lines] = builder.currentApp.value.sections;

        expect(inv.fields[0].required).toBe(false);
        expect(inv.nameFillField).toBe("number");
        expect(inv.sectionType).toBe("form");
        expect(lines.sectionType).toBe("repeating");
    });

    it("drops the tables and members of a workspace it has left", async () => {
        const tables = deferred();

        appService.getWorkspaceApp.mockResolvedValue({ data: app("a1", "App") });
        appService.getAllTablesForUser.mockReturnValueOnce(tables.promise);
        appService.getAllTablesForUser.mockResolvedValueOnce({ data: [] });

        const workspaceId = ref("ws");
        const builder = useAppBuilder(workspaceId, ref("a1"));

        workspaceId.value = "ws2";
        await flushPromises();
        tables.resolve({ data: [{ id: "t1", name: "old", headers: [] }] });
        await flushPromises();

        expect(builder.availableTables.value).toEqual([]);
    });

    it("keeps the preview members of the workspace it moved to", async () => {
        const members = deferred();

        appService.getWorkspaceApp.mockResolvedValue({ data: app("a1", "App") });
        workspaceService.searchWorkspaceMembers.mockReturnValueOnce(members.promise);
        workspaceService.searchWorkspaceMembers.mockResolvedValueOnce({ data: [{ id: "u2" }] });

        const workspaceId = ref("ws");
        const builder = useAppBuilder(workspaceId, ref("a1"));

        workspaceId.value = "ws2";
        await flushPromises();
        members.resolve({ data: [{ id: "u1" }] });
        await flushPromises();

        expect(builder.previewMembers.value).toEqual([{ id: "u2" }]);
    });

    it("names a table with an empty display name by its name", async () => {
        appService.getWorkspaceApp.mockResolvedValue({ data: app("a1", "App") });
        appService.getAllTablesForUser.mockResolvedValueOnce({
            data: [
                { id: "t1", name: "Ads", display_name: { String: "", Valid: true }, headers: [] },
                { id: "t2", name: "ads_t2", display_name: { String: "Customers", Valid: true } },
                { id: "t3", name: "Notes", display_name: { String: "", Valid: false } },
            ],
        });

        const { builder } = setup();

        await flushPromises();

        expect(builder.availableTables.value.map((t) => t.displayName)).toEqual([
            "Ads",
            "Customers",
            "Notes",
        ]);
    });

    it("offers the preview's master link only the tables the app page offers", async () => {
        appService.getWorkspaceApp.mockResolvedValue({ data: app("a1", "App") });
        appService.getAllTablesForUser.mockResolvedValueOnce({
            data: [
                { id: "t1", name: "Ads", display_name: { String: "Ads", Valid: true } },
                {
                    id: "t2",
                    name: "link_t2",
                    display_name: { String: "", Valid: true },
                    linked: true,
                },
                { id: "t3", name: "Status", single_select: true },
                { id: "t4", name: "Subtasks", parent_table_id: "t1" },
            ],
        });

        const { builder } = setup();

        await flushPromises();

        const draft = appDraft(builder.currentApp.value, "ws", [], builder.availableTables.value);

        expect(draft.link_tables).toEqual([{ id: "t1", name: "Ads", display_name: "Ads" }]);
    });
});

describe("appDraft", () => {
    it("gives the preview the app as the public page loads it", () => {
        const builderApp = {
            name: "Invoice",
            accentColor: "#ff0000",
            sections: [
                {
                    id: "s1",
                    tableName: "Lines",
                    sectionType: "repeating",
                    tableId: "t1",
                    displayMode: "table",
                    autoNumberEnabled: false,
                    autoNumberField: "number",
                    fields: [
                        {
                            name: "qty",
                            label: "Qty",
                            visible: true,
                            columnWidth: "right",
                            fieldType: "number",
                            tableColumn: false,
                            columnWidthPx: 120,
                            visibilityRule: { triggerField: "item", operator: "is_not_empty" },
                        },
                    ],
                },
            ],
        };

        const draft = appDraft(
            builderApp,
            "w1",
            [{ id: "u1" }],
            [{ id: "t2", name: "tasks_t2", displayName: "Products" }],
        );

        expect(draft).toMatchObject({
            name: "Invoice",
            accent_color: "#ff0000",
            workspace_id: "w1",
            members: [{ user_info: { id: "u1" } }],
            link_tables: [{ id: "t2", name: "tasks_t2", display_name: "Products" }],
        });
        expect(draft.sections[0]).toMatchObject({
            unsaved: true,
            name: "Lines",
            section_type: "repeating",
            display_mode: "table",
            auto_number_field: "",
        });
        expect(draft.sections[0].fields[0]).toMatchObject({
            header_name: "qty",
            column_position: 2,
            field_type: "number",
            table_column: false,
            column_width: 120,
            visibility_rule: { trigger_field: "item", operator: "is_not_empty", value: "" },
        });
    });

    it("heads each preview section with the title the builder gave it", () => {
        const draft = appDraft(
            {
                name: "A",
                sections: [
                    { id: "s1", tableName: "Sales invoices", title: "Invoice", fields: [] },
                    { id: "s2", tableName: "Invoice items", title: "", fields: [] },
                ],
            },
            "w1",
            [],
            [],
        );

        expect(draft.sections.map((s) => s.name)).toEqual(["Invoice", "Invoice items"]);
    });

    it("marks only the sections the server has as saved", () => {
        const draft = appDraft(
            {
                name: "A",
                sections: [
                    { id: "s1", fields: [] },
                    { id: "s2", fields: [] },
                ],
            },
            "w1",
            [],
            [],
            ["s1"],
        );

        expect(draft.sections.map((s) => s.unsaved)).toEqual([false, true]);
    });
});
