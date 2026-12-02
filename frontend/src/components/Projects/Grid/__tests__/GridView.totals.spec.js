// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridView from "@/components/Projects/Grid/GridView.vue";

vi.mock("@/services/workspaceService", () => {
    const pending = () => new Promise(() => {});

    return { default: new Proxy({}, { get: () => pending }) };
});

async function mountGrid(fields, tableData) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const pinia = createPinia();

    setActivePinia(pinia);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: "/p/:id/grid/:tid", name: "grid-view", component: { template: "<div/>" } },
        ],
    });

    await router.push("/p/ws/grid/t1");

    const headers = [
        { name: "id", header_type: "VARCHAR", header_usage: "text" },
        { name: "name", header_type: "TEXT", header_usage: "text" },
        ...fields,
    ].map((h) => ({ ...h, linked_id: "", display_name: h.display_name || h.name, visible: true }));

    const w = mount(GridView, {
        props: {
            isDialog: true,
            tableHeaders: headers,
            tableData,
            columnWidths: headers.map(() => 200),
        },
        global: { plugins: [pinia, router] },
        attachTo: document.body,
    });

    await flushPromises();

    return w;
}

const footerCells = (w) =>
    w.findAll(".new-task-row-sticky .grid-item-text").map((c) => c.text().trim());

const qty = { name: "qty", header_type: "DECIMAL", header_usage: "number" };
const price = { name: "price", header_type: "DECIMAL", header_usage: "decimal" };
const net = {
    name: "net",
    header_type: "TEXT",
    header_usage: "calculations",
    formula: {
        name: "PRODUCT",
        args: [
            { type: "field", value: "qty" },
            { type: "field", value: "price" },
        ],
    },
};

describe("GridView column totals", () => {
    it("totals a decimal column with two decimals, and leaves a whole number column without one", async () => {
        const w = await mountGrid(
            [qty, price],
            [
                { id: "r1", name: "A", qty: "2", price: "3.50" },
                { id: "r2", name: "B", qty: "5", price: "0.25" },
                { id: "r3", name: "C", qty: "1", price: "" },
            ],
        );

        expect(footerCells(w).slice(2)).toEqual(["", "3.75"]);
        w.unmount();
    });

    it("shows an amount worked out from a decimal field, and its total, with two decimals", async () => {
        const prices = { ...net, name: "prices", formula: { name: "SUM", args: net.formula.args } };
        const w = await mountGrid(
            [qty, price, net, prices],
            [
                { id: "r1", name: "A", qty: "1", price: "3.50" },
                { id: "r2", name: "B", qty: "3", price: "45.00" },
            ],
        );
        const cells = (id) =>
            w.findAll(`[data-id='${id}'] .grid-item-text`).map((c) => c.text().trim());

        expect(cells("r1").slice(4)).toEqual(["3.50", "4.50"]);
        expect(cells("r2").slice(4)).toEqual(["135.00", "48.00"]);
        expect(footerCells(w).slice(4)).toEqual(["138.50", "52.50"]);
        w.unmount();
    });

    it("keeps up to two decimals for an amount that reads no decimal field", async () => {
        const count = { ...net, formula: { name: "SUM", args: net.formula.args.slice(0, 1) } };
        const w = await mountGrid(
            [qty, count],
            [
                { id: "r1", name: "A", qty: "2" },
                { id: "r2", name: "B", qty: "5.5" },
            ],
        );
        const row = w.findAll("[data-id='r2'] .grid-item-text").map((c) => c.text().trim());

        expect(row[3]).toBe("5.5");
        expect(footerCells(w).slice(2)).toEqual(["", "7.5"]);
        w.unmount();
    });

    it("gives a percentage column no total", async () => {
        const vat = {
            name: "c81b1c55",
            display_name: "VAT %",
            header_type: "DECIMAL",
            header_usage: "decimal",
        };
        const w = await mountGrid(
            [price, vat],
            [
                { id: "r1", name: "A", price: "3.50", c81b1c55: "21.00" },
                { id: "r2", name: "B", price: "1.00", c81b1c55: "21.00" },
            ],
        );

        expect(footerCells(w).slice(2)).toEqual(["4.50", ""]);
        w.unmount();
    });
});
