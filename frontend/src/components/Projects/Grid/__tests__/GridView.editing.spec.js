// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridView from "@/components/Projects/Grid/GridView.vue";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import { useAlertStore } from "@/store/alerts";

vi.mock("@/services/workspaceService", () => {
    const pending = () => new Promise(() => {});
    const updateTask = vi.fn();

    return {
        default: new Proxy({}, { get: (_, key) => (key === "updateTask" ? updateTask : pending) }),
    };
});

async function mountGrid(headers, row, permissions = [], props = {}) {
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
            ...props,
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("GridView", () => {
    it("puts the cell back when the server refuses the value", async () => {
        workspaceService.updateTask.mockRejectedValue({
            response: {
                status: 403,
                data: {
                    id: "workspace.field_not_editable",
                    error: "You cannot change this field.",
                },
            },
        });

        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "before" });

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");

        const input = w.find("[data-id='r1'] [data-column-index='1'] input");

        await input.setValue("refused");
        await input.trigger("keyup.enter");
        await flushPromises();

        expect(workspaceService.updateTask).toHaveBeenCalled();
        expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(false);
        expect(w.find("[data-id='r1'] [data-column-index='1']").text()).toContain("before");
        w.unmount();
    });

    it("puts the cell back and says why when the document is closed", async () => {
        workspaceService.updateTask.mockRejectedValue({
            response: {
                status: 409,
                data: {
                    id: "workspace.document_closed",
                    error: "This document is submitted or cancelled.",
                },
            },
        });

        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "qty", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", qty: "12" });
        const showError = vi.spyOn(useAlertStore(), "showError");

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");

        const input = w.find("[data-id='r1'] [data-column-index='1'] input");

        await input.setValue("13");
        await input.trigger("keyup.enter");
        await flushPromises();

        expect(showError).toHaveBeenCalledWith("This document is submitted or cancelled.");
        expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(false);
        expect(w.find("[data-id='r1'] [data-column-index='1']").text()).toContain("12");
        w.unmount();
    });

    it("keeps a refused value in its editor so Enter can try again", async () => {
        workspaceService.updateTask.mockReset();
        workspaceService.updateTask
            .mockRejectedValueOnce({
                response: {
                    status: 400,
                    data: {
                        id: "workspace.task_url_invalid",
                        error: "A website field takes a web address, such as https://example.com.",
                    },
                },
            })
            .mockResolvedValueOnce({ data: { notes: "https://example.com" } });

        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "before" });
        const showError = vi.spyOn(useAlertStore(), "showError");

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");

        const input = w.find("[data-id='r1'] [data-column-index='1'] input");

        await input.setValue("javascript:alert(1)");
        await input.trigger("keyup.enter");
        await flushPromises();

        expect(showError).toHaveBeenCalledWith(
            "A website field takes a web address, such as https://example.com.",
        );
        expect(input.element.isConnected).toBe(true);
        expect(input.element.value).toBe("javascript:alert(1)");

        await input.setValue("https://example.com");
        await input.trigger("keyup.enter");
        await flushPromises();

        expect(workspaceService.updateTask).toHaveBeenCalledTimes(2);
        expect(workspaceService.updateTask.mock.calls[1][0].value).toBe("https://example.com");
        expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(false);
        w.unmount();
    });

    it("closes a refused editor with Esc and shows the old value", async () => {
        workspaceService.updateTask.mockReset();
        workspaceService.updateTask.mockRejectedValue({
            response: { status: 400, data: { id: "request.invalid", error: "Invalid." } },
        });

        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "before" });

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");

        const input = w.find("[data-id='r1'] [data-column-index='1'] input");

        await input.setValue("bad");
        await input.trigger("keyup.enter");
        await flushPromises();
        await input.trigger("keyup.esc");
        await flushPromises();

        expect(workspaceService.updateTask).toHaveBeenCalledTimes(1);
        expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(false);
        expect(w.find("[data-id='r1'] [data-column-index='1']").text()).toContain("before");
        w.unmount();
    });

    it("opens no editor on a field the role may only read", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text", read_only: true },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "kept" });
        const cell = w.find("[data-id='r1'] [data-column-index='1'] .clickable-area");

        await cell.trigger("click");

        expect(w.find("[data-id='r1'] [data-column-index='1'] input").exists()).toBe(false);
        expect(cell.classes()).toContain("cursor-not-allowed");
        w.unmount();
    });

    it("says why a field the role may only read opens no editor when it is clicked", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text", read_only: true },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "kept" });

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");
        await flushPromises();

        expect(document.body.querySelector("[role='alert']")?.textContent.trim()).toBe(
            "Read-only for your role",
        );
        w.unmount();
    });

    it("locks a date a rule keeps, and says nothing about permission when it is clicked", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "due_date", header_type: "DECIMAL", header_usage: "date", read_only: true },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", due_date: "2026-12-15" });
        const showError = vi.spyOn(useAlertStore(), "showError");
        const cell = w.find("[data-id='r1'] [data-column-index='1']");

        expect(cell.find("svg.text-red-400").exists()).toBe(true);
        await cell.find("button").trigger("click");
        await flushPromises();

        expect(showError).not.toHaveBeenCalled();
        expect(document.body.querySelector("[role='alert']")?.textContent.trim()).toBe(
            "Read-only for your role",
        );
        w.unmount();
    });

    it("shows one lock on a kept date of a row an app locked", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "due_date", header_type: "DECIMAL", header_usage: "date", read_only: true },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, {
            id: "r1",
            name: "A",
            due_date: "2026-12-15",
            locked_fields: ["due_date"],
        });

        expect(w.findAll("[data-id='r1'] [data-column-index='1'] svg.text-red-400")).toHaveLength(
            1,
        );
        w.unmount();
    });

    it("offers adding and deleting rows only to a role that may", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const row = { id: "r1", name: "A", notes: "x" };

        const viewer = await mountGrid(headers, row, ["view_grid"]);

        expect(viewer.find("[title='Add subtask']").exists()).toBe(false);
        expect(viewer.find("[aria-label='Add task']").exists()).toBe(false);
        expect(viewer.find("[data-id='r1'] .ml-2 svg").exists()).toBe(false);
        viewer.unmount();

        const editor = await mountGrid(headers, row, ["view_grid", "create_task", "delete_task"]);

        expect(editor.find("[title='Add subtask']").exists()).toBe(true);
        expect(editor.find("[aria-label='Add task']").exists()).toBe(true);
        expect(editor.find("[data-id='r1'] .ml-2 svg").exists()).toBe(true);
        editor.unmount();
    });

    it("shows the locks a status move put on the row at once", async () => {
        workspaceService.updateTask.mockResolvedValue({
            data: { notes: "after", locked_fields: ["notes", "amount"] },
        });

        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
            { name: "amount", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "before", amount: "5" });
        const lockedCell = () => w.find("[data-id='r1'] [data-column-index='2'] svg.text-red-400");

        expect(lockedCell().exists()).toBe(false);

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");

        const input = w.find("[data-id='r1'] [data-column-index='1'] input");

        await input.setValue("after");
        await input.trigger("keyup.enter");
        await flushPromises();

        expect(lockedCell().exists()).toBe(true);
        w.unmount();
    });

    it("shows the locks a status move made in the status dialog put on the row", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
            {
                name: "status",
                header_type: "VARCHAR",
                header_usage: "status",
                linked_id: "st",
                single_select: true,
            },
        ].map((h) => ({ linked_id: "", ...h, display_name: h.name, visible: true }));
        const row = { id: "r1", name: "A", notes: "x", status: null };
        const w = await mountGrid(headers, row, [], {
            dialogTableId: "t1",
            "onUpdate:tableData": (rows) => w.setProps({ tableData: rows }),
        });
        const lockedCell = () => w.find("[data-id='r1'] [data-column-index='1'] svg.text-red-400");

        expect(lockedCell().exists()).toBe(false);

        await w.find("[data-id='r1'] [data-column-index='2'] .clickable-area").trigger("click");
        await flushPromises();
        w.findComponent({ name: "LinkedTableDialog" }).vm.$emit("saved", {
            taskId: "r1",
            field: "status",
            value: { id: "done", name: "Done" },
            lockedFields: ["notes"],
        });
        await flushPromises();

        expect(lockedCell().exists()).toBe(true);
        w.unmount();
    });

    it("keeps the editor and the typed value when the save fails for another reason", async () => {
        workspaceService.updateTask.mockRejectedValue({
            response: { status: 500, data: { id: "workspace.task_update_failed" } },
        });

        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "before" });

        await w.find("[data-id='r1'] [data-column-index='1'] .clickable-area").trigger("click");

        const input = w.find("[data-id='r1'] [data-column-index='1'] input");

        await input.setValue("typed");
        await input.trigger("keyup.enter");
        await flushPromises();

        const still = w.find("[data-id='r1'] [data-column-index='1'] input");

        expect(still.exists()).toBe(true);
        expect(still.element.value).toBe("typed");
        w.unmount();
    });

    it("says why a date cell does not open without the right to edit", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "due", header_type: "DATE", header_usage: "date" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", due: "" }, ["view_grid"]);
        const showError = vi.spyOn(useAlertStore(), "showError");

        await w.find("[data-id='r1'] [data-column-index='1'] button").trigger("click");

        expect(showError).toHaveBeenCalledWith("You don't have permission to edit fields");
        w.unmount();
    });

    it("shows the pointer over every text cell, as before", async () => {
        const headers = [
            { name: "name", header_type: "TEXT", header_usage: "text" },
            { name: "notes", header_type: "TEXT", header_usage: "text" },
        ].map((h) => ({ ...h, linked_id: "", display_name: h.name, visible: true }));
        const w = await mountGrid(headers, { id: "r1", name: "A", notes: "x" });

        expect(
            w.find("[data-id='r1'] [data-column-index='1'] span[title='x']").classes(),
        ).toContain("cursor-pointer");
        w.unmount();
    });
});
