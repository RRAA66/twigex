// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { reactive } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { t } from "@/i18n/index.js";
import AppListSection from "@/components/Projects/AppBuilder/AppListSection.vue";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({
    default: { getPublicAppListSection: vi.fn() },
}));

const columns = [
    { key: "name", label: "Name" },
    { key: "status", label: "Status" },
];

function page(names, { total = names.length, page = 1 } = {}) {
    return {
        data: {
            columns,
            rows: names.map((name) => ({
                id: `id-${name}`,
                name,
                status: { name: "Open", color: "#0f0" },
            })),
            total,
            page,
            limit: 15,
        },
    };
}

function deferred() {
    let resolve;
    const promise = new Promise((r) => (resolve = r));

    return { promise, resolve };
}

async function mountList(props = {}) {
    setActivePinia(createPinia());
    const w = mount(AppListSection, {
        props: { token: "tok", sectionId: "s1", ...props },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

describe("AppListSection", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        vi.useFakeTimers();
    });

    afterEach(() => vi.useRealTimers());

    it("loads the first page and shows each row with its cells", async () => {
        appService.getPublicAppListSection.mockResolvedValue(page(["Pen", "Ink"], { total: 40 }));
        const w = await mountList();

        expect(appService.getPublicAppListSection).toHaveBeenCalledWith("tok", "s1", 1, 15, "");
        expect(w.findAll("tbody tr")).toHaveLength(2);
        expect(w.find("tbody span[style]").text()).toBe("Open");
        expect(w.find("input[aria-label='Pen']").exists()).toBe(true);
        expect(w.text()).toContain("Load more (38 more)");
        w.unmount();
    });

    it("heads a built-in column with its label in the user's language", async () => {
        const res = page(["Pen"]);

        res.data.columns = [
            { key: "start_date", label: "start_date" },
            { key: "qty", label: "Quantity" },
        ];
        appService.getPublicAppListSection.mockResolvedValue(res);
        const w = await mountList();

        const headers = w.findAll("thead th").map((th) => th.text());

        expect(headers.slice(1)).toEqual([t.value("projects.grid_view.start_date"), "Quantity"]);
        w.unmount();
    });

    it("offers no search when the list does not show the name it matches", async () => {
        const res = page(["Pen"]);

        res.data.columns = [{ key: "status", label: "Status" }];
        appService.getPublicAppListSection.mockResolvedValue(res);
        const w = await mountList();

        expect(w.find("input[type='search']").exists()).toBe(false);
        w.unmount();
    });

    it("says so when the table has no rows", async () => {
        appService.getPublicAppListSection.mockResolvedValue(page([]));
        const w = await mountList();

        expect(w.text()).toContain("No records yet");
        w.unmount();
    });

    it("toggles a row from the row or its checkbox, unless read-only", async () => {
        appService.getPublicAppListSection.mockResolvedValue(page(["Pen"]));
        const w = await mountList({ selected: new Set(["id-Pen"]) });

        expect(w.find("input[type='checkbox']").element.checked).toBe(true);
        expect(w.text()).toContain("1 selected");
        expect(t.value("projects.app_builder.list_selected_count", { count: 3 })).toBe(
            "3 selected",
        );

        await w.find("tbody tr").trigger("click");
        await w.find("input[type='checkbox']").trigger("click");

        expect(w.emitted("toggle")).toEqual([["id-Pen"], ["id-Pen"]]);

        await w.setProps({ disabled: true });
        await w.find("tbody tr").trigger("click");

        expect(w.emitted("toggle")).toHaveLength(2);
        w.unmount();
    });

    it("appends the next page", async () => {
        appService.getPublicAppListSection
            .mockResolvedValueOnce(page(["Pen"], { total: 2 }))
            .mockResolvedValueOnce(page(["Ink"], { total: 2, page: 2 }));
        const w = await mountList();

        await w
            .findAll("button")
            .find((b) => b.text().startsWith("Load more"))
            .trigger("click");
        await flushPromises();

        expect(appService.getPublicAppListSection).toHaveBeenLastCalledWith("tok", "s1", 2, 15, "");
        expect(w.findAll("tbody tr").map((r) => r.text())).toEqual(["PenOpen", "InkOpen"]);
        expect(w.text()).not.toContain("Load more");
        w.unmount();
    });

    it("searches on the server and keeps the last search's rows", async () => {
        appService.getPublicAppListSection.mockResolvedValueOnce(page(["Pen", "Ink"]));
        const w = await mountList();
        const slow = deferred();

        appService.getPublicAppListSection
            .mockReturnValueOnce(slow.promise)
            .mockResolvedValueOnce(page(["Ink"]));

        await w.find("input[type='search']").setValue("p");
        vi.advanceTimersByTime(300);
        await w.find("input[type='search']").setValue("ink");
        vi.advanceTimersByTime(300);
        await flushPromises();
        slow.resolve(page(["Pen"]));
        await flushPromises();

        expect(appService.getPublicAppListSection).toHaveBeenLastCalledWith(
            "tok",
            "s1",
            1,
            15,
            "ink",
        );
        expect(w.findAll("tbody tr").map((r) => r.text())).toEqual(["InkOpen"]);
        w.unmount();
    });

    it("keeps the search box when nothing matches", async () => {
        appService.getPublicAppListSection
            .mockResolvedValueOnce(page(["Pen"]))
            .mockResolvedValueOnce(page([]));
        const w = await mountList();

        await w.find("input[type='search']").setValue("zzz");
        vi.advanceTimersByTime(300);
        await flushPromises();

        expect(w.find("input[type='search']").exists()).toBe(true);
        expect(w.text()).toContain("No results found");
        w.unmount();
    });

    it("keeps ticked rows in sight at the top when a search or page change hides them", async () => {
        const selected = reactive(new Set());

        appService.getPublicAppListSection
            .mockResolvedValueOnce(page(["Pen", "Ink"]))
            .mockResolvedValueOnce(page(["Customer 5", "Customer 50"]))
            .mockResolvedValueOnce(page(["Pen", "Ink"]));

        const w = await mountList({
            selected,
            onToggle: (id) => (selected.has(id) ? selected.delete(id) : selected.add(id)),
        });
        const rows = () => w.findAll("tbody tr").map((r) => r.text());
        const search = w.find("input[type='search']");

        await search.setValue("Customer 5");
        vi.advanceTimersByTime(300);
        await flushPromises();
        await w.find("input[aria-label='Customer 5']").trigger("click");
        await w.find("input[aria-label='Customer 50']").trigger("click");

        await search.setValue("");
        vi.advanceTimersByTime(300);
        await flushPromises();

        expect(rows()).toEqual(["Customer 5Open", "Customer 50Open", "PenOpen", "InkOpen"]);
        expect(w.find("input[aria-label='Customer 5']").element.checked).toBe(true);

        await w.find("input[aria-label='Customer 5']").trigger("click");

        expect(selected.has("id-Customer 5")).toBe(false);
        expect(rows()).toEqual(["Customer 50Open", "PenOpen", "InkOpen"]);
        w.unmount();
    });
});
