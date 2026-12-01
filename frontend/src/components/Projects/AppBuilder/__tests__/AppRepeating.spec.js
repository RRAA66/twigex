// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { t } from "@/i18n/index.js";
import AppRepeatingSection from "@/components/Projects/AppBuilder/AppRepeatingSection.vue";
import AppRepeatingTable from "@/components/Projects/AppBuilder/AppRepeatingTable.vue";

const section = {
    id: "lines",
    section_type: "repeating",
    fields: [
        {
            header_name: "item",
            label: "Item",
            field_type: "text",
            visible: true,
            required: true,
            column_width: 220,
        },
        { header_name: "qty", label: "Qty", field_type: "number", visible: true },
        {
            header_name: "note",
            label: "Note",
            field_type: "text",
            visible: true,
            table_column: false,
        },
        {
            header_name: "total",
            label: "Total",
            field_type: "calculations",
            visible: true,
        },
        { header_name: "hidden", label: "Hidden", field_type: "text", visible: false },
    ],
};

const rows = [
    { item: "Pen", qty: "2", note: "", total: "4", hidden: "" },
    { item: "", qty: "1", note: "", total: "1.5", hidden: "" },
];

function mountTable(props = {}) {
    return mount(AppRepeatingTable, {
        props: { section, rows, accentColor: "#123456", ...props },
        attachTo: document.body,
    });
}

describe("AppRepeatingTable", () => {
    beforeEach(() => setActivePinia(createPinia()));

    it("draws the table columns with their widths and the other fields below each row", () => {
        const w = mountTable();
        const headers = w.findAll("thead th").map((th) => th.text().replace(/\s+/g, " "));

        expect(headers).toEqual(["Item *", "Qty", "Total", "Row actions"]);
        expect(w.find("th[data-column-name='item']").attributes("style")).toContain("width: 220px");
        expect(w.findAll("td[data-column-name='item']")[1].attributes("style")).toBe(
            "width: 220px;",
        );
        expect(w.findAll("label").filter((l) => l.text() === "Note")).toHaveLength(2);
        expect(w.text()).not.toContain("Hidden");
        w.unmount();
    });

    // So a typed price such as 1249,00 and an item's name fit their cells,
    // and a product with three amounts fits the app's card.
    it("gives a column without a set width room for its kind of value", () => {
        const w = mountTable({
            section: {
                ...section,
                fields: [
                    { header_name: "name", label: "Item", field_type: "text", visible: true },
                    { header_name: "price", label: "Price", field_type: "decimal", visible: true },
                    ...section.fields,
                ],
            },
        });
        const style = (name) => w.find(`td[data-column-name='${name}']`).attributes("style");

        expect(style("name")).toBe("width: 180px;");
        expect(style("price")).toBe("width: 100px;");
        expect(style("qty")).toBe("width: 80px;");
        expect(style("item")).toBe("width: 220px;");
        // The last column takes the room left over.
        expect(style("total")).toBe("min-width: 100px;");
        w.unmount();
    });

    it("reads a select field by its option's name in a row's field rule", () => {
        const w = mountTable({
            section: {
                ...section,
                fields: [
                    {
                        header_name: "kind",
                        label: "Kind",
                        field_type: "single select",
                        linked_id: "kind-options",
                        single_select: true,
                        visible: true,
                    },
                    {
                        header_name: "reason",
                        label: "Reason",
                        field_type: "text",
                        visible: true,
                        visibility_rule: {
                            trigger_field: "kind",
                            operator: "equals",
                            value: "Other",
                        },
                    },
                ],
            },
            rows: [
                { kind: { id: "k-1", name: "Other" }, reason: "" },
                { kind: { id: "k-2", name: "Normal" }, reason: "" },
            ],
        });
        const reasonInputs = w
            .findAll("td[data-column-name='reason']")
            .map((td) => td.find("input").exists());

        expect(reasonInputs).toEqual([true, false]);
        w.unmount();
    });

    it("heads a built-in column with its label in the user's language", () => {
        const w = mountTable({
            section: {
                ...section,
                fields: [
                    {
                        header_name: "due_date",
                        label: "due_date",
                        field_type: "date",
                        visible: true,
                    },
                    ...section.fields,
                ],
            },
        });

        expect(w.find("th[data-column-name='due_date']").text()).toBe(
            t.value("projects.grid_view.due_date"),
        );
        expect(w.find("th[data-column-name='qty']").text()).toBe("Qty");
        w.unmount();
    });

    it("shows a row's error on its own cell", () => {
        const w = mountTable({ errors: { "lines.1.item": "This field is required" } });
        const cells = w.findAll("td[data-column-name='item'] input");

        expect(cells[0].attributes("aria-invalid")).toBeUndefined();
        expect(cells[1].attributes("aria-invalid")).toBe("true");
        w.unmount();
    });

    // A wide table scrolls sideways, but a row's remove button stays in view.
    it("keeps the row actions pinned to the table's right edge", () => {
        const w = mountTable();

        expect(w.find("thead th:last-child").classes()).toContain("sticky");
        expect(
            w.find("button[aria-label='Remove row 1']").element.closest("td").className,
        ).toContain("sticky");
        w.unmount();
    });

    it("adds and removes rows, and sums the calculated column", async () => {
        const w = mountTable();

        await w.find("button[aria-label='Remove row 2']").trigger("click");
        await w
            .findAll("button")
            .find((b) => b.text() === "Add row")
            .trigger("click");

        expect(w.emitted("remove")).toEqual([[1]]);
        expect(w.emitted("add")).toHaveLength(1);
        expect(w.find("dt").text()).toBe("Total");
        expect(w.find("dd").text()).toBe("5.50");
        w.unmount();
    });

    it("passes a typed value up with its row", async () => {
        const w = mountTable();

        await w.findAll("td[data-column-name='qty'] input")[1].setValue("7");

        expect(w.emitted("update")[0][0]).toBe(1);
        expect(w.emitted("update")[0][1].header_name).toBe("qty");
        expect(w.emitted("update")[0][2]).toBe("7");
        w.unmount();
    });

    it("lets the preview widen a column from the keyboard", async () => {
        const w = mountTable({ resizable: true });
        const handle = w.find("button[aria-label='Resize column Item']");

        await handle.trigger("keydown", { key: "ArrowRight" });
        await handle.trigger("keydown", { key: "ArrowLeft" });

        expect(w.emitted("resize")).toEqual([
            ["item", 230],
            ["item", 210],
        ]);
        w.unmount();
    });

    it("lays the columns out at their widths, scrolling when wider than the card", () => {
        const w = mountTable();

        expect(w.find("table").classes()).toContain("table-fixed");
        // Item 220 + Qty 80 + Total 100 + the row actions' 36.
        expect(w.find("table").attributes("style")).toBe("width: 436px;");
        w.unmount();
    });

    it("keeps a column narrowed by dragging below its content's width", async () => {
        vi.stubGlobal("requestAnimationFrame", (fn) => fn());
        const w = mountTable({ resizable: true });
        const handle = w.find("button[aria-label='Resize column Item']");

        await handle.trigger("mousedown", { clientX: 300 });
        window.dispatchEvent(new MouseEvent("mousemove", { clientX: 180 }));
        await w.vm.$nextTick();

        expect(w.find("th[data-column-name='item']").attributes("style")).toBe("width: 100px;");

        window.dispatchEvent(new MouseEvent("mouseup"));

        expect(w.emitted("resize")).toEqual([["item", 100]]);
        vi.unstubAllGlobals();
        w.unmount();
    });

    it("has no resize handles on the public page", () => {
        const w = mountTable();

        expect(w.find("button[aria-label^='Resize column']").exists()).toBe(false);
        w.unmount();
    });
});

describe("AppRepeatingSection", () => {
    beforeEach(() => setActivePinia(createPinia()));

    it("draws every row's fields and removes any row but the first", async () => {
        const w = mount(AppRepeatingSection, {
            props: { section, rows, accentColor: "#123456" },
            attachTo: document.body,
        });

        expect(w.findAll("label").filter((l) => l.text().startsWith("Item"))).toHaveLength(2);
        expect(w.findAll("button[aria-label^='Remove row']")).toHaveLength(1);

        await w.find("button[aria-label='Remove row 2']").trigger("click");
        await w
            .findAll("button")
            .find((b) => b.text() === "Add row")
            .trigger("click");

        expect(w.emitted("remove")).toEqual([[1]]);
        expect(w.emitted("add")).toHaveLength(1);
        expect(w.find("dt").text()).toBe("Total");
        expect(w.find("dd").text()).toBe("5.50");
        w.unmount();
    });
});
