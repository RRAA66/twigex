// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import RoleFieldAccess from "@/components/Projects/Members/RoleFieldAccess.vue";
import workspaceService from "@/services/workspaceService";
import { t } from "@/i18n/index.js";

vi.mock("@/services/workspaceService", () => ({
    default: { getTableFieldsForRoleEditor: vi.fn() },
}));

function buttonLabelled(w, key) {
    return w.findAll("button").find((b) => b.text().includes(t.value(key)));
}

describe("RoleFieldAccess", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setActivePinia(createPinia());
    });

    it("keeps a table's limits when its fields fail to load", async () => {
        workspaceService.getTableFieldsForRoleEditor.mockRejectedValue(new Error("offline"));

        const w = mount(RoleFieldAccess, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Invoices" }],
                modelValue: [{ table_id: "t1", field_name: "total", access: "hidden" }],
            },
        });

        await flushPromises();

        await buttonLabelled(w, "projects.create_role.row_rules.edit").trigger("click");
        await flushPromises();
        await buttonLabelled(w, "projects.create_role.row_rules.done")?.trigger("click");

        expect(w.emitted("update:modelValue")).toBeUndefined();
    });

    it("drops limits on fields the table no longer has", async () => {
        workspaceService.getTableFieldsForRoleEditor.mockResolvedValue({
            data: [{ name: "total", display_name: "Total" }],
        });

        const w = mount(RoleFieldAccess, {
            props: {
                workspaceId: "ws",
                tables: [{ id: "t1", name: "Invoices" }],
                modelValue: [
                    { table_id: "t1", field_name: "total", access: "hidden" },
                    { table_id: "t1", field_name: "deleted", access: "read_only" },
                    { table_id: "gone", field_name: "x", access: "hidden" },
                ],
            },
        });

        await flushPromises();

        expect(w.emitted("update:modelValue").at(-1)).toEqual([
            [{ table_id: "t1", field_name: "total", access: "hidden" }],
        ]);
    });

    it("names each field's access control after the field", async () => {
        workspaceService.getTableFieldsForRoleEditor.mockResolvedValue({
            data: [{ name: "total", display_name: "Total" }],
        });

        const w = mount(RoleFieldAccess, {
            props: { workspaceId: "ws", tables: [{ id: "t1", name: "Invoices" }], modelValue: [] },
        });

        await buttonLabelled(w, "projects.create_role.field_access.add").trigger("click");
        await flushPromises();

        expect(w.findAll("select")[1].attributes("aria-label")).toBe("Total");
    });
});
