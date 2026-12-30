// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppSectionFieldInput from "@/components/Projects/AppBuilder/AppSectionFieldInput.vue";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({
    default: { getPublicLinkedItems: vi.fn(), uploadPublicAppFiles: vi.fn() },
}));

const client = {
    name: "client",
    label: "Client",
    fieldType: "link",
    linkedId: "rel-client",
    parentTableId: "t-clients",
    singleSelect: true,
};

let w;

function mountInput(props) {
    w = mount(AppSectionFieldInput, { props: { token: "tok", ...props }, attachTo: document.body });

    return w;
}

describe("AppSectionFieldInput", () => {
    beforeEach(() => {
        setActivePinia(createPinia());
        vi.clearAllMocks();
    });

    afterEach(() => w?.unmount());

    it("lists a link kept to one row from its table through the app link", async () => {
        appService.getPublicLinkedItems.mockResolvedValue({
            data: { items: [{ id: "c1", name: "Nordic Retail" }], total: 1 },
        });
        mountInput({ field: client });

        await w.find("input[role='combobox']").trigger("click");
        await flushPromises();

        expect(appService.getPublicLinkedItems).toHaveBeenCalledWith(
            "tok",
            "t-clients",
            undefined,
            1,
            50,
        );
        expect(document.body.textContent).toContain("Nordic Retail");
        expect(w.find("input[role='combobox']").attributes("aria-multiselectable")).toBeUndefined();
    });

    it("offers only the statuses the role lets a new row start in", async () => {
        appService.getPublicLinkedItems.mockResolvedValue({
            data: {
                items: [
                    { id: "st-draft", name: "Draft" },
                    { id: "st-done", name: "Done" },
                ],
                total: 2,
            },
        });
        mountInput({
            field: {
                header_name: "status",
                label: "Status",
                field_type: "status",
                linked_id: "t-status",
                single_select: true,
                allowed_options: ["st-draft"],
            },
        });

        await w.find("input[role='combobox']").trigger("click");
        await flushPromises();

        expect(document.body.textContent).toContain("Draft");
        expect(document.body.textContent).not.toContain("Done");
    });

    it("labels a block field with its own label", () => {
        mountInput({ field: { header_name: "notes", label: "Notes", field_type: "text" } });

        const input = w.find("input");

        expect(document.querySelector(`label[for='${input.element.id}']`).textContent).toContain(
            "Notes",
        );
    });

    it("shows an auto-number in a cell as read-only text", () => {
        mountInput({
            field: { header_name: "number", label: "No.", field_type: "text" },
            autoNumberText: "INV-0001",
            cell: true,
        });

        expect(w.find("[aria-readonly='true']").text()).toBe("INV-0001");
        expect(w.find("input").exists()).toBe(false);
    });

    it("shows a calculation's value worked out by the app", () => {
        mountInput({
            field: { header_name: "total", label: "Total", field_type: "calculations" },
            modelValue: "42.5",
        });

        expect(w.find("[aria-readonly='true']").text()).toBe("42.5");
    });

    it("names a cell's input by the field and ties its error to it", async () => {
        mountInput({
            field: { header_name: "qty", label: "Qty", field_type: "number", required: true },
            cell: true,
            error: "Required",
        });

        const input = w.find("input[type='number']");

        expect(input.attributes("aria-label")).toBe("Qty");
        expect(input.attributes("aria-invalid")).toBe("true");
        expect(document.getElementById(input.attributes("aria-describedby")).textContent).toBe(
            "Required",
        );

        await input.setValue("3");

        expect(w.emitted("update:modelValue")).toEqual([["3"]]);
    });

    it("refuses a decimal typed into a whole-number cell, as the form fields do", async () => {
        mountInput({
            field: { header_name: "qty", label: "Qty", field_type: "number" },
            cell: true,
            modelValue: "2",
        });

        const input = w.find("input[type='number']");

        Object.defineProperty(input.element, "validity", {
            value: { badInput: true },
            configurable: true,
        });
        await input.setValue("");

        expect(w.emitted("update:modelValue")).toBeUndefined();

        Object.defineProperty(input.element, "validity", {
            value: { badInput: false },
            configurable: true,
        });
        await input.setValue("2.5");

        expect(w.emitted("update:modelValue")).toBeUndefined();
        expect(input.element.value).toBe("2");
        expect(w.text()).toContain("Whole numbers only");

        await input.setValue("3");

        expect(w.emitted("update:modelValue")).toEqual([["3"]]);
        expect(w.text()).not.toContain("Whole numbers only");
    });

    it("uploads a file field's files through the app link when picked", async () => {
        const uploaded = { id: "f1", name: "a.pdf" };

        appService.uploadPublicAppFiles.mockResolvedValue({ data: [uploaded] });
        mountInput({
            field: { header_name: "docs", label: "Docs", field_type: "file" },
            uploads: true,
        });

        const input = w.find("input[type='file']");
        const file = new File(["x"], "a.pdf");

        Object.defineProperty(input.element, "files", { value: [file] });
        await input.trigger("change");
        await flushPromises();

        expect(appService.uploadPublicAppFiles).toHaveBeenCalledWith("tok", [file]);
        expect(w.emitted("update:modelValue")).toEqual([[[uploaded]]]);
    });

    it("shows a field the role may only read, without letting it change", () => {
        const price = {
            header_name: "price",
            label: "Price",
            field_type: "decimal",
            read_only: true,
        };

        mountInput({ field: price, modelValue: "12.5", cell: true });

        expect(w.find("input").exists()).toBe(false);
        expect(w.find("[aria-readonly='true']").text()).toBe("12.50");
    });

    it("rounds a calculation as the grid shows it", () => {
        const ratio = { header_name: "ratio", label: "Ratio", field_type: "calculations" };

        mountInput({ field: ratio, modelValue: "0.03333333333333333", cell: true });

        expect(w.find("[aria-readonly='true']").text()).toBe("0.03");
    });

    it("shows an Advanced calculation with two decimals, as the grid does", () => {
        const lineTotal = {
            header_name: "line_total",
            label: "Line total",
            field_type: "calculations",
            formula: { type: "expression", source: "[qty] * [price]" },
        };

        mountInput({ field: lineTotal, modelValue: "617.5", cell: true });

        expect(w.find("[aria-readonly='true']").text()).toBe("617.50");
    });

    it("shows a numeric rollup with two decimals, a count whole", () => {
        const rollupOf = (op) => ({
            header_name: "total",
            label: "Total",
            field_type: "calculations",
            formula: {
                type: "rollup",
                name: "ROLLUP",
                args: [
                    { type: "table", value: "t" },
                    { type: "link", value: "l" },
                    { type: "source", value: "s" },
                    { type: "op", value: op },
                ],
            },
        });

        mountInput({ field: rollupOf("SUM"), modelValue: "13.5", cell: true });
        expect(w.find("[aria-readonly='true']").text()).toBe("13.50");

        mountInput({ field: rollupOf("COUNT"), modelValue: "3", cell: true });
        expect(w.find("[aria-readonly='true']").text()).toBe("3");
    });

    it("shows a Simple calculation of decimal fields with their two decimals", () => {
        const lineNet = {
            header_name: "line_net",
            label: "Line net",
            field_type: "calculations",
            formula: { name: "PRODUCT", args: [] },
            decimals: 2,
        };

        mountInput({ field: lineNet, modelValue: "3.5", cell: true });

        expect(w.find("[aria-readonly='true']").text()).toBe("3.50");
    });

    it("shows a date kept by a rule as the date pickers show theirs", () => {
        const due = {
            header_name: "due_date",
            label: "Due Date",
            field_type: "default_date",
            read_only: true,
        };

        mountInput({ field: due, modelValue: "2026-12-17" });

        expect(w.text()).toContain("17.12.2026");
        expect(w.text()).not.toContain("2026-12-17");
    });

    it("shows and takes a decimal with a point, as its amount beside it shows one", async () => {
        const rate = { header_name: "rate", label: "Rate", field_type: "decimal" };

        mountInput({ field: rate, modelValue: "1249.99", cell: true });
        const input = w.find("input");

        expect(input.attributes("type")).toBe("text");
        expect(input.element.value).toBe("1249.99");

        await input.setValue("9,95");
        expect(w.emitted("update:modelValue").at(-1)).toEqual(["9.95"]);
        expect(input.element.value).toBe("9.95");

        await input.setValue("9.9x");
        expect(w.emitted("update:modelValue")).toHaveLength(1);
    });
});
