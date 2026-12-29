// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import FormFieldInput from "@/components/Projects/Form/FormFieldInput.vue";

vi.mock("@/services/formService", () => ({
    default: { getPublicLinkedItems: vi.fn() },
}));

let w;

function mountField(field, props = {}) {
    setActivePinia(createPinia());
    w = mount(FormFieldInput, {
        props: { field: { header_name: "f", label: "Agree", ...field }, token: "tok", ...props },
        attachTo: document.body,
    });

    return w;
}

function labelFor(control) {
    return document.querySelector(`label[for='${control.id}']`)?.textContent.trim() ?? "";
}

describe("FormFieldInput", () => {
    afterEach(() => {
        w?.unmount();
    });

    it.each([
        ["text", "input"],
        ["checkbox", "input[type='checkbox']"],
        ["decimal", "input[type='number']"],
        ["number", "input[inputmode='numeric']"],
    ])("labels a %s field with its own label", (fieldType, selector) => {
        mountField({ field_type: fieldType });

        expect(labelFor(w.find(selector).element)).toContain("Agree");
    });

    it("picks one row for a single link and keeps the answer a list", async () => {
        const picker = mountField(
            { field_type: "link", linked_id: "j1", parent_table_id: "t-x", single_link: true },
            { modelValue: [{ id: "r1", name: "Amber" }] },
        ).findComponent({ name: "FormLinkedPicker" });

        expect(picker.props("multiple")).toBe(false);
        expect(picker.props("modelValue")).toEqual({ id: "r1", name: "Amber" });

        picker.vm.$emit("update:modelValue", { id: "r2", name: "Zenith" });
        picker.vm.$emit("update:modelValue", null);
        await nextTick();

        expect(w.emitted("update:modelValue")).toEqual([[[{ id: "r2", name: "Zenith" }]], [[]]]);
    });

    it("picks many rows for a link that holds a list", () => {
        const picker = mountField({
            field_type: "link",
            linked_id: "j1",
            parent_table_id: "t-x",
        }).findComponent({ name: "FormLinkedPicker" });

        expect(picker.props("multiple")).toBe(true);
    });

    it("labels a colour field with its own label", () => {
        mountField({ header_name: "color" });

        expect(labelFor(w.find("input[type='color']").element)).toContain("Agree");
    });

    it.each([
        ["link", { linked_id: "t-x" }],
        ["single-select", { linked_id: "t-x", single_select: true }],
        ["person", { field_type: "assignee" }],
    ])("names a %s field's search box by its label", (_, field) => {
        mountField(field);

        const labelledBy = w.find("input[role='combobox']").attributes("aria-labelledby");

        expect(document.getElementById(labelledBy)?.textContent).toContain("Agree");
    });

    it("labels a date field's button", () => {
        mountField({ field_type: "date" });

        expect(labelFor(w.find("button").element)).toContain("Agree");
    });

    it("shows a calculation worked out from the answers, and follows them", async () => {
        const field = {
            field_type: "calculations",
            formula: {
                name: "SUM",
                args: [
                    { type: "field", value: "a" },
                    { type: "field", value: "b" },
                ],
            },
        };

        mountField(field, { answers: { a: "2", b: "3" } });

        expect(w.find("[aria-readonly='true']").text()).toBe("5");

        await w.setProps({ answers: { a: "2", b: "10" } });

        expect(w.find("[aria-readonly='true']").text()).toBe("12");
        expect(w.find("input").exists()).toBe(false);
    });

    it("shows a calculation empty until every field it reads is answered", async () => {
        const field = {
            field_type: "calculations",
            formula: {
                name: "PRODUCT",
                args: [
                    { type: "field", value: "net" },
                    { type: "field", value: "rate" },
                ],
            },
        };

        mountField(field, { answers: { rate: 0.21 } });

        expect(w.find("[aria-readonly='true']").text()).toBe("–");

        await w.setProps({ answers: { net: 100, rate: 0.21 } });

        expect(w.find("[aria-readonly='true']").text()).toBe("21");
    });

    it("shows a read-only field's default instead of an input", () => {
        mountField({
            linked_id: "t-s",
            single_select: true,
            read_only: true,
            default_value: "o1",
            default_items: [{ id: "o1", name: "Open", color: "#16a34a" }],
        });

        const box = w.find("[aria-readonly='true']");

        expect(box.text()).toBe("Open");
        expect(document.getElementById(box.attributes("aria-labelledby")).textContent).toContain(
            "Agree",
        );
        expect(w.find("input").exists()).toBe(false);
    });

    it("marks no required read-only field as one to fill in", () => {
        mountField({ field_type: "text", required: true, read_only: true, default_value: "A" });

        const label = document.getElementById(
            w.find("[aria-readonly='true']").attributes("aria-labelledby"),
        );

        expect(label.textContent).not.toContain("*");
    });

    it("labels a master link field's list button and marks it invalid", async () => {
        mountField({ field_type: "master link", required: true }, { error: "Required" });
        await nextTick();

        const button = w.find("button");
        const labels = button
            .attributes("aria-labelledby")
            .split(" ")
            .map((id) => document.getElementById(id)?.textContent.trim());

        expect(labels).toContain("Agree *");
        expect(button.attributes("aria-invalid")).toBe("true");
        expect(w.text()).toContain("Required");
    });

    it.each([
        ["text", { field_type: "text" }, "input"],
        ["checkbox", { field_type: "checkbox" }, "input"],
        ["link", { linked_id: "t-x" }, "input[role='combobox']"],
    ])("ties a %s field's error and description to it", (_, field, selector) => {
        mountField({ ...field, required: true, description: "Why" }, { error: "Required" });

        const input = w.find(selector);
        const describedBy = input.attributes("aria-describedby").split(" ");

        expect(describedBy.map((id) => document.getElementById(id).textContent.trim())).toEqual([
            "Why",
            "Required",
        ]);
        expect(input.attributes("aria-invalid")).toBe("true");
        expect(input.attributes("aria-required")).toBe("true");
    });

    it("labels a file field's button and ties its error and description to it", () => {
        setActivePinia(createPinia());
        mountField(
            { field_type: "file", required: true, description: "Why" },
            { error: "Required" },
        );

        const button = w.find("button");
        const describedBy = button.attributes("aria-describedby").split(" ");

        expect(labelFor(button.element)).toContain("Agree");
        expect(describedBy.map((id) => document.getElementById(id).textContent.trim())).toEqual([
            "Why",
            "Required",
        ]);
        expect(button.attributes("aria-invalid")).toBe("true");
    });

    it("leaves a valid optional field unmarked", () => {
        mountField({ field_type: "text" });

        const input = w.find("input");

        expect(input.attributes("aria-describedby")).toBeUndefined();
        expect(input.attributes("aria-invalid")).toBeUndefined();
        expect(input.attributes("aria-required")).toBeUndefined();
    });

    it("caps the name at what its column holds and leaves other text uncapped", () => {
        mountField({ header_name: "name", field_type: "text" });
        expect(w.find("input").attributes("maxlength")).toBe("255");
        w.unmount();

        mountField({ field_type: "text" });
        expect(w.find("input").attributes("maxlength")).toBeUndefined();
    });

    it("shows a value worked out by the caller in place of an input", () => {
        mountField({ field_type: "text" }, { readOnlyText: "INV-0001" });

        expect(w.find("[aria-readonly='true']").text()).toBe("INV-0001");
        expect(w.find("input").exists()).toBe(false);
    });

    it("keeps a hidden label for screen readers", () => {
        mountField({ field_type: "text" }, { hideLabel: true });

        const label = document.querySelector(`label[for='${w.find("input").element.id}']`);

        expect(label.textContent).toContain("Agree");
        expect(label.classList).toContain("sr-only");
    });

    it("uploads a file field's files through the given uploader", async () => {
        const uploader = vi.fn().mockResolvedValue([{ id: "f1", name: "a.pdf" }]);

        mountField({ field_type: "file" }, { token: "", uploader });

        const input = w.find("input[type='file']");

        Object.defineProperty(input.element, "files", { value: [new File(["x"], "a.pdf")] });
        await input.trigger("change");
        await flushPromises();

        expect(uploader).toHaveBeenCalled();
        expect(w.emitted("update:modelValue")).toEqual([[[{ id: "f1", name: "a.pdf" }]]]);
    });

    it("lists a person field from the given members", async () => {
        mountField(
            { field_type: "assignee" },
            { members: [{ id: "u1", name: "Ann", lastname: "Lee" }] },
        );

        await w.find("input[role='combobox']").trigger("click");
        await flushPromises();

        expect(document.body.textContent).toContain("Ann Lee");
    });

    it("shows the error on a date field", () => {
        mountField({ field_type: "date" }, { error: "Required" });

        expect(w.find("button").attributes("aria-invalid")).toBe("true");
        expect(w.text()).toContain("Required");
    });

    it("shows an unset colour as not chosen and sends no colour", () => {
        mountField({ header_name: "color" });

        expect(w.text()).toContain("No color chosen");
        expect(w.emitted("update:modelValue")).toBeUndefined();
    });

    it.each(["12.", "1,5", "1.5", "1e3", "3.25", " 1 200x", "12-"])(
        "refuses %s in a whole number field, keeps the value and says why",
        async (typed) => {
            mountField({ field_type: "number" }, { modelValue: "12" });

            const input = w.find("input");

            await input.setValue(typed);

            expect(w.emitted("update:modelValue")).toBeUndefined();
            expect(input.element.value).toBe("12");
            expect(w.text()).toContain("Whole numbers only");
            expect(input.attributes("aria-invalid")).toBe("true");
        },
    );

    it("clears the whole number message on the next valid input", async () => {
        mountField(
            { field_type: "number" },
            {
                modelValue: "1",
                "onUpdate:modelValue": (value) => w.setProps({ modelValue: value }),
            },
        );

        const input = w.find("input");

        await input.setValue("1.");
        await input.setValue("-15");

        expect(w.emitted("update:modelValue")).toEqual([["-15"]]);
        expect(input.element.value).toBe("-15");
        expect(w.text()).not.toContain("Whole numbers only");
    });

    it("names a field with no label of its own after its table field, translated", () => {
        mountField({ header_name: "due_date", label: "", field_type: "default_date" });

        expect(labelFor(w.find("button").element)).toContain("Due Date");

        w.unmount();
        mountField({
            header_name: "budget",
            label: "",
            display_name: "Cost",
            field_type: "decimal",
        });

        expect(labelFor(w.find("input").element)).toContain("Cost");
    });

    it("clears a chosen colour", async () => {
        mountField({ header_name: "color" }, { modelValue: "#ff0000" });

        await w.find("button").trigger("click");

        expect(w.emitted("update:modelValue")).toEqual([[""]]);
    });
});
