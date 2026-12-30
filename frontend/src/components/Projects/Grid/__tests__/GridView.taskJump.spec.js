// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { it, expect, vi, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useUserStore } from "@/store/user";
import workspaceService from "@/services/workspaceService";

const rowsOf = (page) =>
    Array.from({ length: 100 }, (_, i) => {
        const n = (page - 1) * 100 + i + 1;

        return { id: `task-${n}`, name: `Task ${n}`, parent_task_id: null };
    });

vi.mock("@/services/workspaceService", () => {
    const calls = {
        getWorkspaceTables: vi.fn(() =>
            Promise.resolve({
                data: [
                    {
                        id: "t1",
                        headers: [{ name: "name", header_type: "VARCHAR", header_usage: "name" }],
                        options: [{ id: "v1" }],
                        views: [],
                    },
                ],
            }),
        ),
        getFilteredTableData: vi.fn((req) =>
            Promise.resolve({ data: { data_base: rowsOf(req.filters.page), total: 200 } }),
        ),
        getTaskPage: vi.fn(() => Promise.resolve({ data: { page: 2 } })),
        getItemForTableByID: vi.fn((req) =>
            Promise.resolve({ data: { item: { id: req.task_id, name: "Task 150" }, headers: [] } }),
        ),
    };

    return {
        default: new Proxy(calls, {
            get: (target, name) => target[name] || (() => Promise.resolve({ data: [] })),
        }),
    };
});
globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

const highlighted = vi.fn();

Element.prototype.scrollIntoView = highlighted;

afterEach(() => vi.restoreAllMocks());

// mountGrid opens the grid and waits for its first page, so a task
// link that follows finds the grid loaded.
async function mountGrid(errors) {
    const keep = (...args) => errors.push(args.map(String).join(" "));

    vi.spyOn(console, "error").mockImplementation(keep);
    vi.spyOn(console, "warn").mockImplementation(keep);

    const pinia = createPinia();

    setActivePinia(pinia);
    useUserStore().setUser({ id: "u1", name: "Test", lastname: "User", username: "test" });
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

    await router.push("/p/w1/grid/t1/view/v1");
    await router.isReady();
    const GridView = (await import("@/components/Projects/Grid/GridView.vue")).default;
    const w = mount(GridView, {
        props: { isDialog: false, tableHeaders: [], tableData: [], columnWidths: [] },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await vi.waitFor(() => expect(workspaceService.getFilteredTableData).toHaveBeenCalled(), {
        timeout: 5000,
    });
    await flushPromises();
    await new Promise((resolve) => setTimeout(resolve, 50));
    await flushPromises();

    return { w, router };
}

const pagesRead = () =>
    workspaceService.getFilteredTableData.mock.calls.map(([req]) => req.filters.page);

const initErrors = (errors) => errors.filter((e) => /initialization|is not a function/.test(e));

it("opens the page and the panel of a task on another page that a link names", async () => {
    const errors = [];
    const { w, router } = await mountGrid(errors);

    workspaceService.getFilteredTableData.mockClear();
    highlighted.mockClear();
    await router.push("/p/w1/grid/t1/view/v1?task=task-150");

    await vi.waitFor(() => expect(pagesRead()).toContain(2), { timeout: 5000 });
    await vi.waitFor(() => expect(highlighted).toHaveBeenCalled(), { timeout: 5000 });
    await flushPromises();
    w.unmount();

    expect(workspaceService.getTaskPage).toHaveBeenCalledWith(
        expect.objectContaining({ task_id: "task-150" }),
    );
    expect(workspaceService.getItemForTableByID).toHaveBeenCalledWith(
        expect.objectContaining({ task_id: "task-150" }),
    );
    expect(initErrors(errors)).toEqual([]);
}, 30000);

it("opens the panel of a task on the page shown without reading another", async () => {
    const errors = [];
    const { w, router } = await mountGrid(errors);

    workspaceService.getFilteredTableData.mockClear();
    workspaceService.getTaskPage.mockClear();
    highlighted.mockClear();
    await router.push("/p/w1/grid/t1/view/v1?task=task-50");

    await vi.waitFor(
        () =>
            expect(workspaceService.getItemForTableByID).toHaveBeenCalledWith(
                expect.objectContaining({ task_id: "task-50" }),
            ),
        { timeout: 5000 },
    );
    await flushPromises();
    w.unmount();

    await vi.waitFor(() => expect(highlighted).toHaveBeenCalled(), { timeout: 5000 });
    expect(pagesRead()).not.toContain(2);
    expect(initErrors(errors)).toEqual([]);
}, 30000);

it("opens the panel of a task link on the grid's table, so its edits name the table", async () => {
    const errors = [];
    const { w, router } = await mountGrid(errors);
    const { useWorkspaceStore } = await import("@/store/workspaces");

    useWorkspaceStore().setTableID(null);
    await router.push("/p/w1/grid/t1/view/v1?task=task-60");

    await vi.waitFor(
        () =>
            expect(workspaceService.getItemForTableByID).toHaveBeenCalledWith(
                expect.objectContaining({ task_id: "task-60" }),
            ),
        { timeout: 5000 },
    );
    await flushPromises();
    w.unmount();

    expect(useWorkspaceStore().getTableID).toBe("t1");
}, 30000);

const serverHeaders = [
    { name: "name", display_name: "Name" },
    { name: "start_date", display_name: "Start date" },
    { name: "due_date", display_name: "Due date" },
];
const gridHeaders = [
    { name: "name", display_name: "Name", visible: true },
    { name: "start_date", display_name: "Start Date", visible: false },
    { name: "due_date", display_name: "Due Date", visible: true },
];

async function openLinkedPanel(router, taskId) {
    workspaceService.getItemForTableByID.mockImplementationOnce((req) =>
        Promise.resolve({
            data: { item: { id: req.task_id, name: "Task" }, headers: serverHeaders },
        }),
    );
    await router.push(`/p/w1/grid/t1/view/v1?task=${taskId}`);
    await vi.waitFor(
        () =>
            expect(workspaceService.getItemForTableByID).toHaveBeenCalledWith(
                expect.objectContaining({ task_id: taskId }),
            ),
        { timeout: 5000 },
    );
    await flushPromises();
}

const panelLabels = (store) => store.getFullViewHeaders.map((h) => h.display_name);

it("labels the panel a task link opens as a click on the row does", async () => {
    const errors = [];
    const { w, router } = await mountGrid(errors);
    const { useWorkspaceStore } = await import("@/store/workspaces");
    const store = useWorkspaceStore();

    store.setTableHeaders(gridHeaders);
    await openLinkedPanel(router, "task-61");

    expect(panelLabels(store)).toEqual(["Name", "Start Date", "Due Date"]);
    w.unmount();
}, 30000);

it("labels the panel a task link opens once the grid's columns arrive after it", async () => {
    const errors = [];
    const { w, router } = await mountGrid(errors);
    const { useWorkspaceStore } = await import("@/store/workspaces");
    const store = useWorkspaceStore();

    store.setTableHeaders([]);
    await openLinkedPanel(router, "task-62");
    store.setTableHeaders(gridHeaders);
    await flushPromises();

    expect(panelLabels(store)).toEqual(["Name", "Start Date", "Due Date"]);
    w.unmount();
}, 30000);
