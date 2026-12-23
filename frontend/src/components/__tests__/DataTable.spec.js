// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import DataTable from "@/components/DataTable.vue";

const columns = [
    { key: "name", label: "Name", sortable: true },
    { key: "size", label: "Size" },
];

const items = [
    { id: "a", name: "Beta", size: 2 },
    { id: "b", name: "Alpha", size: 1 },
];

describe("DataTable", () => {
    it("draws a row per item with a cell per column", () => {
        const w = mount(DataTable, { props: { columns, items } });

        expect(w.findAll("thead th").map((th) => th.text())).toEqual(["Name", "Size"]);
        expect(w.findAll("tbody tr").map((tr) => tr.text())).toEqual(["Beta2", "Alpha1"]);
    });

    it("sorts on the client by a sortable column", async () => {
        const w = mount(DataTable, { props: { columns, items } });

        await w.find("thead button").trigger("click");

        expect(w.findAll("tbody tr").map((tr) => tr.text())).toEqual(["Alpha1", "Beta2"]);
        expect(w.find("thead th").attributes("aria-sort")).toBe("ascending");
    });

    it("tells a server-paged parent which page was picked", async () => {
        const w = mount(DataTable, {
            props: { columns, items, totalItems: 45, currentPage: 1, itemsPerPage: 20 },
        });

        expect(w.findAll("tbody tr")).toHaveLength(2);

        const next = w.findAll("nav button, nav a").find((b) => b.text().trim() === "2");

        await next.trigger("click");

        expect(w.emitted("update:currentPage")).toEqual([[2]]);
    });

    it("emits the clicked row only when clickable", async () => {
        const plain = mount(DataTable, { props: { columns, items } });

        await plain.find("tbody tr").trigger("click");
        expect(plain.emitted("row-click")).toBeUndefined();

        const clickable = mount(DataTable, { props: { columns, items, clickable: true } });

        await clickable.find("tbody tr").trigger("click");
        expect(clickable.emitted("row-click")).toEqual([[items[0]]]);
    });

    it("shows the empty slot when there are no items", () => {
        const w = mount(DataTable, {
            props: { columns, items: [] },
            slots: { empty: "Nothing yet" },
        });

        expect(w.find("tbody td").attributes("colspan")).toBe("2");
        expect(w.text()).toContain("Nothing yet");
    });

    it("adds no toggle column without an expanded slot", () => {
        const w = mount(DataTable, { props: { columns, items, expandedKey: "a" } });

        expect(w.findAll("thead th")).toHaveLength(2);
        expect(w.find("button[aria-expanded]").exists()).toBe(false);
        expect(w.findAll("tbody tr")).toHaveLength(2);
    });

    describe("with an expanded slot", () => {
        function mountExpandable(expandedKey = null) {
            return mount(DataTable, {
                props: { columns, items, expandedKey },
                slots: {
                    expanded: `<template #expanded="{ item }">More on {{ item.name }}</template>`,
                },
            });
        }

        it("gives every row a toggle that names the part it opens", () => {
            const w = mountExpandable("b");
            const toggles = w.findAll("button[aria-expanded]");

            expect(w.findAll("thead th")).toHaveLength(3);
            expect(toggles.map((b) => b.attributes("aria-expanded"))).toEqual(["false", "true"]);
            expect(toggles[1].attributes("aria-label")).toBe("Details");

            const detail = w.find(`[id="${toggles[1].attributes("aria-controls")}"]`);

            expect(detail.text()).toBe("More on Alpha");
            expect(detail.find("td").attributes("colspan")).toBe("3");
        });

        it("asks to open a row, or to close the open one, without a row click", async () => {
            const w = mount(DataTable, {
                props: { columns, items, expandedKey: "b", clickable: true },
                slots: { expanded: "<p>More</p>" },
            });
            const toggles = w.findAll("button[aria-expanded]");

            await toggles[0].trigger("click");
            await toggles[1].trigger("click");

            expect(w.emitted("update:expandedKey")).toEqual([["a"], [null]]);
            expect(w.emitted("row-click")).toBeUndefined();
        });
    });
});
