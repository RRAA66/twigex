// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridView from "@/components/Projects/Grid/GridView.vue";
import DatePickerPopover from "@/components/Projects/Menu/DatePickerPopover.vue";
import RenameDialog from "@/components/Projects/Menu/RenameDialog.vue";
import { useUserStore } from "@/store/user";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

const table = vi.hoisted(() => ({ headers: [], rows: [] }));

vi.mock("@/services/workspaceService", () => {
    const calls = {
        getWorkspaceTables: () =>
            Promise.resolve({
                data: [{ id: "t1", headers: table.headers, options: [{ id: "v1" }], views: [] }],
            }),
        getFilteredTableData: (req) => {
            if (req.footer_only) return Promise.resolve({ data: { totals: {} } });
            if (req.count_only) return Promise.resolve({ data: { total: 1, root_total: 1 } });

            return Promise.resolve({ data: { data_base: table.rows, headers: table.headers } });
        },
    };

    return {
        default: new Proxy(calls, {
            get: (target, key) => target[key] || (() => Promise.resolve({ data: [] })),
        }),
    };
});

let w = null;

afterEach(() => {
    w?.unmount();
    w = null;
    document.body.innerHTML = "";
});

async function mountGrid(headers, row, permissions = ["update_task", "delete_task"]) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
    useWorkspaceRolesStore().setUser({ permissions });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/p/:id/grid/:tid/view/:fid?",
                name: "grid-view",
                component: { template: "<div/>" },
            },
        ],
    });

    table.headers = headers.map((h) => ({
        linked_id: "",
        display_name: h.name,
        visible: true,
        ...h,
    }));
    table.rows = [row];

    await router.push("/p/w1/grid/t1/view/v1");
    await router.isReady();

    w = mount(GridView, {
        props: { isDialog: false, tableHeaders: [], tableData: [], columnWidths: [] },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await vi.waitFor(() => expect(w.find("[data-id='r1']").exists()).toBe(true), {
        timeout: 5000,
    });

    return w;
}

const cellAt = (colIndex) => w.find(`[data-id='r1'] [data-column-index='${colIndex}']`);

const menuItem = (label) =>
    [...document.body.querySelectorAll(".popover a")].find((a) => a.textContent.trim() === label);

async function rightClickEdit(colIndex) {
    await cellAt(colIndex).trigger("contextmenu");
    await flushPromises();

    const edit = menuItem("Edit");

    edit.click();
    await flushPromises();

    return edit;
}

const name = { name: "name", header_type: "VARCHAR", header_usage: "text" };

describe("GridView cell menu", () => {
    it("edits the right-clicked text cell in place, not the task's name", async () => {
        const headers = [name, { name: "description", header_type: "TEXT", header_usage: "text" }];

        await mountGrid(headers, { id: "r1", name: "A", description: "Long words" });
        await rightClickEdit(1);

        const input = cellAt(1).find("input, textarea");

        expect(input.exists()).toBe(true);
        expect(input.element.value).toBe("Long words");
        expect(w.findComponent(RenameDialog).props("open")).toBe(false);
    });

    it("renames the task in its cell from the name cell's Edit", async () => {
        await mountGrid([name], { id: "r1", name: "A" });
        await rightClickEdit(0);

        expect(cellAt(0).find("input").exists()).toBe(true);
        expect(w.findComponent(RenameDialog).props("open")).toBe(false);
    });

    it("opens a date cell's picker", async () => {
        const headers = [name, { name: "when", header_type: "DATE", header_usage: "date" }];

        await mountGrid(headers, { id: "r1", name: "A", when: null });
        await rightClickEdit(1);

        await vi.waitFor(() => {
            expect(w.findComponent(DatePickerPopover).props("visible")).toBe(true);
        });
    });

    it("asks Edit anyway before a locked cell's editor opens", async () => {
        const headers = [name, { name: "notes", header_type: "TEXT", header_usage: "text" }];

        await mountGrid(headers, { id: "r1", name: "A", notes: "x", locked_fields: ["notes"] }, [
            "update_task",
            "edit_locked_fields",
        ]);
        await rightClickEdit(1);

        const editAnyway = [...document.body.querySelectorAll("button")].find(
            (b) => b.textContent.trim() === "Edit anyway",
        );

        expect(editAnyway).toBeDefined();
        expect(cellAt(1).find("input").exists()).toBe(false);
    });

    it.each([
        [
            "a created date",
            { name: "created_at", header_type: "DECIMAL", header_usage: "default_date" },
        ],
        ["the ID", { name: "id", header_type: "VARCHAR", header_usage: "text" }],
        [
            "a lookup",
            {
                name: "look",
                header_type: "DECIMAL",
                header_usage: "calculations",
                formula: { type: "op", name: "LOOKUP", args: [] },
            },
        ],
    ])("offers no Edit on %s, and says why", async (_, header) => {
        await mountGrid([name, header], { [header.name]: "1", id: "r1", name: "A" });
        await cellAt(1).trigger("contextmenu");
        await flushPromises();

        const edit = menuItem("Edit");

        expect(edit.className).toContain("cursor-not-allowed");
        expect(edit.getAttribute("title")).toBe(
            "This field is filled in by the app and can't be edited.",
        );

        edit.click();
        await flushPromises();

        expect(w.findComponent(RenameDialog).props("open")).toBe(false);
        expect(cellAt(1).find("input").exists()).toBe(false);
    });
});
