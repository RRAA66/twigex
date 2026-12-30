// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import RoleStatusMoves from "@/components/Projects/Members/RoleStatusMoves.vue";
import workspaceService from "@/services/workspaceService";
import { t } from "@/i18n/index.js";

vi.mock("@/services/workspaceService", () => ({
    default: { getTableStatusesForRoleEditor: vi.fn() },
}));

function buttonLabelled(w, key) {
    return w.findAll("button").find((b) => b.text().includes(t.value(key)));
}

async function openEditor(statuses) {
    workspaceService.getTableStatusesForRoleEditor.mockResolvedValue({ data: statuses });

    const w = mount(RoleStatusMoves, {
        props: { workspaceId: "ws", tables: [{ id: "t1", name: "Orders" }], modelValue: [] },
    });

    await buttonLabelled(w, "projects.create_role.status_moves.add").trigger("click");
    await flushPromises();
    await buttonLabelled(w, "projects.create_role.status_moves.add_move").trigger("click");

    return w;
}

describe("RoleStatusMoves", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setActivePinia(createPinia());
    });

    it("names a table by its shown name, its name, or else its id", async () => {
        workspaceService.getTableStatusesForRoleEditor.mockResolvedValue({ data: [] });

        const w = mount(RoleStatusMoves, {
            props: {
                workspaceId: "ws",
                tables: [
                    {
                        id: "t1",
                        name: "Clients",
                        display_name: { String: "Customers", Valid: true },
                    },
                    { id: "t2", name: "Orders", display_name: { String: "", Valid: false } },
                ],
                modelValue: [
                    { table_id: "t1", from_status: "", to_status: "a", locks_row: false },
                    { table_id: "t2", from_status: "", to_status: "b", locks_row: false },
                    { table_id: "gone", from_status: "", to_status: "c", locks_row: false },
                ],
            },
        });

        await flushPromises();

        const shown = w.findAll("span.font-medium.text-gray-900").map((s) => s.text());

        expect(shown).toEqual(["Customers", "Orders", "gone"]);
    });

    it("keeps a new move, which starts out going to the first status", async () => {
        const w = await openEditor([
            { id: "draft", name: "Draft" },
            { id: "sent", name: "Sent" },
        ]);

        await buttonLabelled(w, "projects.create_role.row_rules.done").trigger("click");

        expect(w.emitted("update:modelValue")).toEqual([
            [[{ table_id: "t1", from_status: "", to_status: "draft", locks_row: false }]],
        ]);
    });

    it("names the move's controls", async () => {
        const w = await openEditor([{ id: "draft", name: "Draft" }]);
        const [, from, to] = w.findAll("select");

        expect(from.attributes("aria-label")).toBe("From status");
        expect(to.attributes("aria-label")).toBe("To status");
    });

    it("says why a move that goes nowhere cannot be kept, instead of dropping it", async () => {
        const w = await openEditor([{ id: "draft", name: "Draft" }]);

        await w.findAll("select")[1].setValue("draft");
        await buttonLabelled(w, "projects.create_role.row_rules.done").trigger("click");

        expect(w.emitted("update:modelValue")).toBeUndefined();
        expect(w.find("[role='alert']").exists()).toBe(true);
    });
});
