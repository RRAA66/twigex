// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppSectionCard from "@/components/Projects/AppBuilder/AppSectionCard.vue";
import AppFieldRow from "@/components/Projects/AppBuilder/AppFieldRow.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import draggable from "vuedraggable";

const invoices = {
    id: "s1",
    tableId: "t1",
    tableName: "Invoices",
    sectionType: "form",
    autoNumberEnabled: false,
    fields: [
        { headerId: "name", name: "name", label: "Name", visible: true },
        { headerId: "code", name: "code", label: "Code", visible: true, fieldType: "text" },
    ],
};
const lines = {
    id: "s2",
    tableId: "t2",
    tableName: "Lines",
    sectionType: "repeating",
    fields: [],
};

function mountCard(props = {}) {
    setActivePinia(createPinia());

    return mount(AppSectionCard, {
        props: {
            section: invoices,
            sections: [invoices, lines],
            workspaceId: "ws",
            canMoveUp: true,
            canMoveDown: false,
            ...props,
        },
    });
}

function iconButton(w, label) {
    return w.find(`button[aria-label='${label}']`);
}

describe("AppSectionCard", () => {
    // Without the fallback the browser's own drag drops a quickly dragged
    // field one place off.
    it("drags fields with the mouse rather than the browser's drag and drop", () => {
        const w = mountCard();

        expect(w.findComponent(draggable).vm.$attrs["force-fallback"]).toBe(true);
    });

    it("names its access and type selects", () => {
        const w = mountCard();
        const [perm, type] = w.findAllComponents(BaseSelect);

        expect(perm.props("label")).toBe("Access level");
        expect(type.props("label")).toBe("Section type");
    });

    it("moves and removes through labelled buttons", async () => {
        const w = mountCard();

        expect(iconButton(w, "Move section down").attributes("disabled")).toBeDefined();

        await iconButton(w, "Move section up").trigger("click");
        await iconButton(w, "Remove section").trigger("click");

        expect(w.emitted("move")).toEqual([["s1", -1]]);
        expect(w.emitted("remove")).toEqual([["s1"]]);
    });

    it("renames the section through its title, showing the table it reads", async () => {
        const w = mountCard({ section: { ...invoices, title: "Invoice" } });
        const title = w.find("input[aria-label='Section title']");

        expect(title.element.value).toBe("Invoice");
        expect(w.text()).toContain("Invoices");

        await title.setValue("Bill");

        expect(w.emitted("updateSection")).toEqual([["s1", { title: "Bill" }]]);
    });

    it("keeps a section with submissions", () => {
        const w = mountCard({ section: { ...invoices, hasSubmissions: true } });
        const typeSelect = w.findAllComponents(BaseSelect)[1];

        expect(iconButton(w, "Remove section").exists()).toBe(false);
        expect(w.text()).toContain("This section has submissions and cannot be removed.");
        expect(typeSelect.props("disabled")).toBe(true);
    });

    it("asks for a type change instead of making it", () => {
        const w = mountCard();

        w.findAllComponents(BaseSelect)[1].vm.$emit("update:modelValue", "list");

        expect(w.emitted("changeType")).toEqual([["s1", "list"]]);
        expect(w.emitted("updateSection")).toBeUndefined();
    });

    it("sends section settings as patches", async () => {
        const section = { ...invoices };
        const w = mountCard({ section });

        w.findAllComponents(BaseSelect)[0].vm.$emit("update:modelValue", "2");
        await w.find("input[type='checkbox']").setValue(true);

        expect(w.emitted("updateSection")).toEqual([
            ["s1", { permLevel: 2 }],
            ["s1", { autoNumberEnabled: true }],
        ]);
        expect(section.permLevel).toBeUndefined();
    });

    it("passes a field's patch up with the section and field name", () => {
        const w = mountCard();

        w.findAllComponents(AppFieldRow)[1].vm.$emit("update", { label: "Ref" });

        expect(w.emitted("updateField")).toEqual([["s1", "code", { label: "Ref" }]]);
    });

    it("offers a repeating section's calculations to total up", async () => {
        const w = mountCard({
            calcFieldsByTable: {
                t2: [
                    { name: "line_total", display_name: "Line total", field_type: "calculations" },
                ],
            },
        });

        expect(w.findAllComponents(AppFieldRow)[1].props("aggOptions")).toContainEqual({
            value: "s2::line_total",
            label: "Lines → Line total",
        });
    });

    it("opens the field a failed save points at", async () => {
        const w = mountCard();

        await w.setProps({ expandField: "name" });

        const [nameRow, codeRow] = w.findAllComponents(AppFieldRow);

        expect(nameRow.find("button[aria-expanded]").attributes("aria-expanded")).toBe("true");
        expect(codeRow.find("button[aria-expanded]").attributes("aria-expanded")).toBe("false");
    });
});
