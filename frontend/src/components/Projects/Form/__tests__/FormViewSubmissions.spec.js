// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import "moment-timezone";
import FormViewSubmissions from "@/components/Projects/Form/FormViewSubmissions.vue";
import formService from "@/services/formService";
import workspaceService from "@/services/workspaceService";
import { onProjectChange } from "@/js/websocket";

const openTask = vi.fn();

vi.mock("@/services/formService", () => ({
    default: { getSubmissions: vi.fn() },
}));
vi.mock("@/services/workspaceService", () => ({
    default: { getWorkspaceTables: vi.fn() },
}));
vi.mock("@/composables/projects/useOpenTask", () => ({
    useOpenTask: () => ({ openTask }),
}));
vi.mock("@/js/websocket", () => ({
    onProjectChange: vi.fn(() => () => {}),
}));

const fields = [
    { header_name: "name", label: "Title", field_type: "text", visible: true },
    {
        header_name: "status",
        label: "Status",
        field_type: "status",
        linked_id: "opts",
        single_select: true,
        visible: true,
    },
    { header_name: "notes", label: "Notes", field_type: "text", visible: false },
];

function submission(id, row) {
    return { id, task_id: `task-${id}`, submitted_by: "u1", submitted_at: 1700000000, row };
}

function respond(items, total = items.length) {
    formService.getSubmissions.mockResolvedValue({ data: { items, total } });
}

async function mountList(shown = fields) {
    const w = mount(FormViewSubmissions, {
        props: { workspaceId: "w1", tableId: "t1", formId: "f1", fields: shown },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("FormViewSubmissions", () => {
    let w;

    beforeEach(() => {
        setActivePinia(createPinia());
        vi.clearAllMocks();
    });

    afterEach(() => {
        w?.unmount();
        vi.useRealTimers();
    });

    it("shows a column for each field on the form", async () => {
        respond([
            submission("1", {
                name: "Repair the roof",
                status: { id: "o1", name: "Open", color: "#16a34a" },
                notes: "secret",
            }),
        ]);
        w = await mountList();

        const headers = w.findAll("th").map((th) => th.text());

        expect(headers).toEqual(expect.arrayContaining(["Title", "Status"]));
        expect(headers).not.toContain("Notes");
        expect(w.text()).toContain("Repair the roof");
        expect(w.text()).toContain("Open");
        expect(w.text()).not.toContain("secret");
    });

    it("names the table a master link points to", async () => {
        workspaceService.getWorkspaceTables.mockResolvedValue({
            data: [{ id: "t9", name: "clients", display_name: { Valid: true, String: "Clients" } }],
        });
        respond([submission("1", { which: "t9" })]);
        w = await mountList([
            { header_name: "which", label: "Which", field_type: "master link", visible: true },
        ]);

        expect(workspaceService.getWorkspaceTables).toHaveBeenCalledWith("w1", "nav");
        expect(w.text()).toContain("Clients");
    });

    it("loads no table names without a master link", async () => {
        respond([]);
        w = await mountList();

        expect(workspaceService.getWorkspaceTables).not.toHaveBeenCalled();
    });

    it("opens the row a submission made", async () => {
        respond([submission("1", { name: "Repair the roof" })]);
        w = await mountList();

        await w.find("tbody tr").trigger("click");

        expect(openTask).toHaveBeenCalledWith({
            workspaceId: "w1",
            tableId: "t1",
            taskId: "task-1",
        });
    });

    it("says when a row is gone and does not open it", async () => {
        respond([submission("1", undefined)]);
        w = await mountList();

        expect(w.text()).toContain("Row deleted or not visible to you");

        await w.find("tbody tr").trigger("click");

        expect(openTask).not.toHaveBeenCalled();
    });

    it("loads another page when one is picked", async () => {
        respond(
            Array.from({ length: 50 }, (_, i) => submission(String(i), { name: `Row ${i}` })),
            60,
        );
        w = await mountList();

        w.findComponent({ name: "DataTable" }).vm.$emit("update:currentPage", 2);
        await flushPromises();

        expect(formService.getSubmissions).toHaveBeenLastCalledWith("w1", "t1", "f1", 2);
    });

    it("keeps the page picked last when an earlier load answers after it", async () => {
        respond([submission("1", { name: "First" })], 60);
        w = await mountList();

        let answerSecond;
        const second = new Promise((resolve) => (answerSecond = resolve));

        formService.getSubmissions.mockReturnValueOnce(second).mockResolvedValueOnce({
            data: { items: [submission("3", { name: "Third" })], total: 60 },
        });

        const table = w.findComponent({ name: "DataTable" });

        table.vm.$emit("update:currentPage", 2);
        table.vm.$emit("update:currentPage", 3);
        await flushPromises();

        answerSecond({ data: { items: [submission("2", { name: "Second" })], total: 60 } });
        await flushPromises();

        expect(w.text()).toContain("Third");
        expect(w.text()).not.toContain("Second");
        expect(table.props("loading")).toBe(false);
    });

    it("reloads when a row of its table changes", async () => {
        vi.useFakeTimers();
        respond([]);
        w = await mountList();

        const listener = onProjectChange.mock.calls[0][0];

        listener({ type: "task_created", table_id: "other" });
        listener({ type: "task_created", table_id: "t1" });
        await vi.runAllTimersAsync();

        expect(formService.getSubmissions).toHaveBeenCalledTimes(2);
    });
});
