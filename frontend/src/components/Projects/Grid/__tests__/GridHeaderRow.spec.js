// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridHeaderRow from "@/components/Projects/Grid/GridHeaderRow.vue";
import workspaceService from "@/services/workspaceService";

vi.mock("@/services/workspaceService", () => ({ default: { updateDisplayName: vi.fn() } }));

async function mountHeaders(props) {
    const pinia = createPinia();

    setActivePinia(pinia);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/projects/:id/grid/:tid/view/:fid", component: { template: "<div/>" } }],
    });

    await router.push("/projects/w1/grid/t1/view/view-of-another-table");
    await router.isReady();

    return mount(GridHeaderRow, {
        props: {
            headers: [
                { name: "name", visible: true },
                { name: "due_date", display_name: "Due date", visible: true },
                { name: "amount", display_name: "Amount", visible: true },
            ],
            columnWidths: [200, 120, 120],
            isDataLoaded: true,
            ...props,
        },
        global: { plugins: [pinia, router] },
    });
}

const readOnlyMarks = (wrapper) =>
    wrapper.findAll("[data-column-index]").map((col) => col.find("[data-read-only]").exists());

describe("GridHeaderRow", () => {
    it("marks the columns the user's role may only read", async () => {
        const wrapper = await mountHeaders({ readOnlyFields: new Set(["due_date"]) });

        expect(readOnlyMarks(wrapper)).toEqual([false, true, false]);
        expect(wrapper.find("[data-read-only]").attributes("aria-label")).toBe(
            "Read-only for your role",
        );
    });

    it("marks nothing when every field may be edited", async () => {
        const wrapper = await mountHeaders({});

        expect(readOnlyMarks(wrapper)).toEqual([false, false, false]);
    });

    it("shows the name the view gave a default column, not its translation", async () => {
        const wrapper = await mountHeaders({
            headers: [
                { name: "name", display_name: "Top-up", view_label: "Top-up", visible: true },
                { name: "due_date", display_name: "Due date", visible: true },
                { name: "amount", display_name: "Amount", visible: true },
            ],
        });
        const texts = wrapper.findAll(".header-cell").map((c) => c.text());

        expect(texts[0]).toContain("Top-up");
        expect(texts[1]).toContain("Due Date");
    });

    it("renames a column in the view the grid shows, not the one the address names", async () => {
        workspaceService.updateDisplayName.mockResolvedValue({ data: {} });
        const wrapper = await mountHeaders({
            canEditFields: true,
            tableId: "t1",
            viewId: "shown-view",
        });

        await wrapper.findAll(".header-cell")[2].trigger("dblclick");
        const input = wrapper.find(".header-cell input");

        await input.setValue("Due on");
        await input.trigger("keyup.enter");
        await flushPromises();

        expect(workspaceService.updateDisplayName).toHaveBeenCalledWith(
            expect.objectContaining({
                table_id: "t1",
                view_id: "shown-view",
                header_name: "amount",
                display_name: "Due on",
            }),
        );
    });

    it("keeps the old name when the rename is cancelled with Esc", async () => {
        workspaceService.updateDisplayName.mockClear();
        const wrapper = await mountHeaders({ canEditFields: true, tableId: "t1" });

        await wrapper.findAll(".header-cell")[2].trigger("dblclick");
        const input = wrapper.find(".header-cell input");

        await input.setValue("Typed");
        input.trigger("keyup.esc");
        input.element.dispatchEvent(new Event("blur"));
        await flushPromises();

        expect(workspaceService.updateDisplayName).not.toHaveBeenCalled();
        expect(wrapper.emitted("update-header")).toBeUndefined();
        expect(wrapper.find(".header-cell input").exists()).toBe(false);
        expect(wrapper.findAll(".header-cell")[2].text()).toContain("Amount");
    });

    it("focuses the rename input after the double-click", async () => {
        const wrapper = await mountHeaders({ canEditFields: true, tableId: "t1" });

        wrapper.element.ownerDocument.body.appendChild(wrapper.element);
        await wrapper.findAll(".header-cell")[2].trigger("dblclick");
        await flushPromises();

        expect(document.activeElement).toBe(wrapper.find(".header-cell input").element);

        wrapper.unmount();
    });
});
