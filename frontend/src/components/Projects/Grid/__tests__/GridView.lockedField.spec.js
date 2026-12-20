// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridView from "@/components/Projects/Grid/GridView.vue";
import DatePickerPopover from "@/components/Projects/Menu/DatePickerPopover.vue";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";

vi.mock("@/services/workspaceService", () => ({
    default: new Proxy({}, { get: () => () => new Promise(() => {}) }),
}));

async function mountGrid(headers, row, permissions = []) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);
    useWorkspaceRolesStore().setUser({ permissions });

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");

    const w = mount(GridView, {
        props: {
            isDialog: true,
            tableHeaders: headers,
            tableData: [row],
            columnWidths: headers.map(() => 200),
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("GridView", () => {
    it("says why a locked cell is locked, to the pointer and to a screen reader", async () => {
        const headers = ["name", "notes"].map((name) => ({
            name,
            display_name: name,
            header_type: "TEXT",
            header_usage: "text",
            visible: true,
        }));
        const w = await mountGrid(headers, {
            id: "r1",
            name: "A",
            notes: "x",
            locked_fields: ["notes"],
        });
        const hint = w.find("[title='This field is locked']");

        expect(hint.exists()).toBe(true);
        expect(hint.find(".sr-only").text()).toBe("This field is locked");
        // The sr-only text is absolute: without a positioned parent it widens the page behind the grid.
        expect(hint.classes()).toContain("relative");
        w.unmount();
    });

    it("keeps a locked name where the other names start, its lock beside the add button", async () => {
        const headers = ["name", "notes"].map((name) => ({
            name,
            display_name: name,
            header_type: "VARCHAR",
            header_usage: "text",
            linked_id: "",
            visible: true,
        }));
        const w = await mountGrid(headers, {
            id: "r1",
            name: "A",
            notes: "x",
            locked_fields: ["name"],
        });
        const cell = w.find("[data-id='r1'] [data-column-index='0'] .clickable-area");
        const lock = cell.find("[title='This field is locked']");
        const text = cell.find("span[title='A']");

        expect(lock.exists()).toBe(true);
        expect(cell.element.firstElementChild.contains(lock.element)).toBe(true);
        expect(
            text.element.compareDocumentPosition(lock.element) & Node.DOCUMENT_POSITION_FOLLOWING,
        ).toBeTruthy();
        w.unmount();
    });

    it("lets a click on an unlocked checkbox reach the page, as before", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "done", header_type: "TINYINT", header_usage: "checkbox" },
        ].map((h) => ({ ...h, display_name: h.name, visible: true }));
        const row = { id: "r1", name: "A", done: 0, locked_fields: [] };
        const w = await mountGrid(headers, row, ["update_task"]);
        const heard = vi.fn();

        document.addEventListener("click", heard);
        await w.find("[data-id='r1'] input[type=checkbox]").trigger("click");
        document.removeEventListener("click", heard);

        expect(heard).toHaveBeenCalled();
        w.unmount();
    });

    it("opens the date picker at a locked date's cell once an edit of it is confirmed", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "when", header_type: "DATE", header_usage: "date", linked_id: "" },
        ].map((h) => ({ ...h, display_name: h.name, visible: true }));
        const row = { id: "r1", name: "A", when: null, locked_fields: ["when"] };
        const w = await mountGrid(headers, row, ["update_task", "edit_locked_fields"]);
        const cell = w.find("[data-id='r1'] button[title='Pick a date']");

        await cell.trigger("click");
        await flushPromises();

        const editAnyway = [...document.body.querySelectorAll("button")].find(
            (b) => b.textContent.trim() === "Edit anyway",
        );

        editAnyway.click();
        await vi.waitFor(() => {
            expect(w.findComponent(DatePickerPopover).props("visible")).toBe(true);
        });

        expect(w.findComponent(DatePickerPopover).props("anchor")).toBe(cell.element);
        w.unmount();
    });

    const editAnywayButton = () =>
        [...document.body.querySelectorAll("button")].find(
            (b) => b.textContent.trim() === "Edit anyway",
        );

    it.each([
        ["a person field", "owner", "assignee"],
        ["the assignee", "assignee", "default_assignee"],
    ])("asks before %s on a locked row opens its dialog", async (_, name, usage) => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name, header_type: "VARCHAR", header_usage: usage, linked_id: "" },
        ].map((h) => ({ ...h, display_name: h.name, visible: true }));
        const row = { id: "r1", name: "A", [name]: "", locked_fields: [name] };
        const w = await mountGrid(headers, row, ["update_task", "edit_locked_fields"]);

        await w.find("[data-id='r1'] [data-column-index='1'] button").trigger("click");
        await flushPromises();

        expect(editAnywayButton()).toBeDefined();
        w.unmount();
    });

    it("refuses a member's add-files button on a locked file field before any file is chosen", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "doc", header_type: "FILE", header_usage: "file", linked_id: "" },
        ].map((h) => ({ ...h, display_name: h.name, visible: true }));
        const row = {
            id: "r1",
            name: "A",
            doc: [{ id: "f1", name: "a.txt" }],
            locked_fields: ["doc"],
        };
        const w = await mountGrid(headers, row, ["update_task"]);
        const chooser = vi.spyOn(HTMLInputElement.prototype, "click");

        await w.find("[data-id='r1'] button[title='Add more files']").trigger("click");
        await flushPromises();

        expect(chooser).not.toHaveBeenCalled();
        expect(document.body.textContent).toContain(
            "This field is locked and can't be edited here.",
        );
        chooser.mockRestore();
        w.unmount();
    });

    it("asks before a locked website opens its input from the edit button", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "site", header_type: "TEXT", header_usage: "url", linked_id: "" },
        ].map((h) => ({ ...h, display_name: h.name, visible: true }));
        const row = { id: "r1", name: "A", site: "https://a.example", locked_fields: ["site"] };
        const w = await mountGrid(headers, row, ["update_task", "edit_locked_fields"]);

        await w.find("[data-id='r1'] button[title='Edit URL']").trigger("pointerdown");
        await flushPromises();

        expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(false);

        editAnywayButton().click();
        await vi.waitFor(() => {
            expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(true);
        });
        w.unmount();
    });
});
