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
    it("warns before saving when the section shows no Name and no rule names the rows", () => {
        const hidden = { ...invoices, fields: [{ ...invoices.fields[0], visible: false }] };

        expect(mountCard().text()).not.toContain("The Name field is required in our tables");
        expect(mountCard({ section: hidden }).text()).toContain(
            "The Name field is required in our tables",
        );
        expect(mountCard({ section: { ...hidden, nameFillField: "code" } }).text()).not.toContain(
            "The Name field is required in our tables",
        );
    });

    // Without the fallback the browser's own drag drops a quickly dragged
    // field one place off.
    it("drags fields with the mouse rather than the browser's drag and drop", () => {
        const w = mountCard();

        expect(w.findComponent(draggable).vm.$attrs["force-fallback"]).toBe(true);
    });

    it("names its type select and offers no access level", () => {
        const w = mountCard();
        const labels = w.findAllComponents(BaseSelect).map((s) => s.props("label"));

        expect(labels[0]).toBe("Section type");
        expect(labels).not.toContain("Access level");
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
        const typeSelect = w.findAllComponents(BaseSelect)[0];

        expect(iconButton(w, "Remove section").exists()).toBe(false);
        expect(w.text()).toContain("This section has submissions and cannot be removed.");
        expect(typeSelect.props("disabled")).toBe(true);
    });

    it("asks for a type change instead of making it", () => {
        const w = mountCard();

        w.findAllComponents(BaseSelect)[0].vm.$emit("update:modelValue", "list");

        expect(w.emitted("changeType")).toEqual([["s1", "list"]]);
        expect(w.emitted("updateSection")).toBeUndefined();
    });

    it("sends section settings as patches", async () => {
        const section = { ...invoices };
        const w = mountCard({ section });

        await w.find("input[aria-label='Section title']").setValue("Bill");

        expect(w.emitted("updateSection")).toEqual([["s1", { title: "Bill" }]]);
        expect(section.title).toBe(invoices.title);
    });

    it("shows the table's numbering without a way to change it here", () => {
        const section = {
            ...invoices,
            autoNumberEnabled: true,
            autoNumberField: "code",
            autoNumberPrefix: "INV-",
            autoNumberPadding: 4,
        };
        const w = mountCard({ section });

        expect(w.text()).toContain("Code");
        expect(w.text()).toContain("INV-0001");
        expect(w.text()).toContain("Lines and rules");
        expect(w.find("input[type='checkbox']").exists()).toBe(false);
    });

    it("passes a field's patch up with the section and field name", () => {
        const w = mountCard();

        w.findAllComponents(AppFieldRow)[1].vm.$emit("update", { label: "Ref" });

        expect(w.emitted("updateField")).toEqual([["s1", "code", { label: "Ref" }]]);
    });

    it("opens the field a failed save points at", async () => {
        const w = mountCard();

        await w.setProps({ expandField: "name" });

        const [nameRow, codeRow] = w.findAllComponents(AppFieldRow);

        expect(nameRow.find("button[aria-expanded]").attributes("aria-expanded")).toBe("true");
        expect(codeRow.find("button[aria-expanded]").attributes("aria-expanded")).toBe("false");
    });
});
