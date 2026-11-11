// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { computed, ref } from "vue";
import { appDraft, useAppBuilder } from "@/composables/projects/useAppBuilder";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";

vi.mock("@/services/appService", () => ({
    default: {
        getWorkspaceApp: vi.fn(),
        getAllTablesForUser: vi.fn().mockResolvedValue({ data: [] }),
        updateWorkspaceApp: vi.fn(),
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
    const builder = useAppBuilder(
        ref("ws"),
        id,
        computed(() => 0),
    );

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

        const { builder } = setup();

        await flushPromises();

        expect(builder.status.value).toBe(status);
        expect(Boolean(useAlertStore().show)).toBe(status === "failed");
    });

    it("does not save before the app has loaded", async () => {
        appService.getWorkspaceApp.mockReturnValue(new Promise(() => {}));

        const { builder } = setup();

        await builder.saveApp();

        expect(appService.updateWorkspaceApp).not.toHaveBeenCalled();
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
});
