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
    fields: [
        { headerId: "name", name: "name", label: "Name", visible: true },
        { headerId: "code", name: "code", label: "Code", visible: true, fieldType: "text" },
    ],
};

function mountCard(props = {}) {
    setActivePinia(createPinia());

    return mount(AppSectionCard, {
        props: {
            section: invoices,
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

    it("sends section settings as patches", () => {
        const section = { ...invoices };
        const w = mountCard({ section });

        w.findAllComponents(BaseSelect)[0].vm.$emit("update:modelValue", "2");

        expect(w.emitted("updateSection")).toEqual([["s1", { permLevel: 2 }]]);
        expect(section.permLevel).toBeUndefined();
    });

    it("passes a field's patch up with the section and field name", () => {
        const w = mountCard();

        w.findAllComponents(AppFieldRow)[1].vm.$emit("update", { label: "Ref" });

        expect(w.emitted("updateField")).toEqual([["s1", "code", { label: "Ref" }]]);
    });
});
