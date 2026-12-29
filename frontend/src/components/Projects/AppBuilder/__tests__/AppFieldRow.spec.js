// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppFieldRow from "@/components/Projects/AppBuilder/AppFieldRow.vue";
import BaseSelect from "@/components/BaseSelect.vue";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTableStatusTypes: vi.fn().mockResolvedValue({ data: { options: [] } }),
        searchWorkspaceMembers: vi.fn().mockResolvedValue({ data: [] }),
    },
}));

const client = {
    headerId: "client",
    name: "client",
    label: "Client",
    fieldType: "linked",
    linkedId: "t-clients",
    visible: true,
    columnWidth: "full",
};
const city = {
    headerId: "city",
    name: "city",
    label: "City",
    fieldType: "text",
    visible: true,
    columnWidth: "left",
    fetchFromField: "",
};
const name = { headerId: "name", name: "name", label: "Name", visible: false };

function section(overrides = {}) {
    return {
        id: "s1",
        tableId: "t1",
        tableName: "Invoices",
        sectionType: "form",
        aggregationRules: [],
        fields: [name, client, city],
        ...overrides,
    };
}

function mountRow(field, { sec = section(), props = {} } = {}) {
    setActivePinia(createPinia());

    return mount(AppFieldRow, {
        props: {
            field,
            section: sec,
            sections: [sec],
            workspaceId: "ws",
            ...props,
        },
    });
}

async function expand(w) {
    await w.find("button[aria-expanded]").trigger("click");
}

describe("AppFieldRow", () => {
    beforeEach(() => vi.clearAllMocks());

    it("opens its settings from the name button", async () => {
        const w = mountRow(city);
        const toggle = w.find("button[aria-expanded]");

        expect(toggle.attributes("aria-expanded")).toBe("false");
        expect(w.find(`#${toggle.attributes("aria-controls")}`).exists()).toBe(false);

        await toggle.trigger("click");

        expect(toggle.attributes("aria-expanded")).toBe("true");
        expect(w.find(`#${toggle.attributes("aria-controls")}`).exists()).toBe(true);
    });

    it("sends a patch when shown or hidden, leaving the field alone", async () => {
        const field = { ...city };
        const w = mountRow(field);

        await w.find("[role='switch']").trigger("click");

        expect(w.emitted("update")).toEqual([[{ visible: false }]]);
        expect(field.visible).toBe(true);
    });

    it("sends a patch for the label and the required box", async () => {
        const w = mountRow(city);

        await expand(w);
        await w.find("input[type='text']").setValue("Town");
        await w.find("input[type='checkbox']").setValue(true);

        expect(w.emitted("update")).toEqual([[{ label: "Town" }], [{ required: true }]]);
    });

    it("names a field with an empty label after its table field, not its column id", async () => {
        const w = mountRow({ ...city, name: "ca9c7", label: "", displayName: "Notes" });

        expect(w.find("button[aria-expanded]").text()).toContain("Notes");
        expect(w.text()).not.toContain("ca9c7");

        await expand(w);

        expect(w.find("input[type='text']").attributes("placeholder")).toBe("Notes");
    });

    it("opens itself when asked to show a problem", async () => {
        const w = mountRow(name, { props: { expand: false } });

        await w.setProps({ expand: true });

        expect(w.find("button[aria-expanded]").attributes("aria-expanded")).toBe("true");
    });

    it("asks a hidden name for a rule to fill it", () => {
        const w = mountRow(name, { props: { expand: true, nameFillError: true } });

        expect(w.find("[role='alert']").text()).toContain("Name from field");
        expect(
            w.findAllComponents(BaseSelect).some((s) => s.props("label") === "Auto-fill from"),
        ).toBe(false);
    });

    it("shows the table's name rule instead of asking", () => {
        const sec = section({ nameFillSectionId: "s1", nameFillField: "city" });
        const w = mountRow(name, { sec, props: { expand: true, nameFillError: true } });

        expect(w.find("[role='alert']").exists()).toBe(false);
        expect(w.text()).toContain("Filled from City.");
        expect(w.text()).toContain("Lines and rules");
    });

    it("shows the table's total, fetch and numbering without a way to change them", async () => {
        const lines = {
            id: "s2",
            sectionType: "repeating",
            fields: [{ name: "amount", label: "Amount" }],
        };
        const total = { target_field: "city", source_section_id: "s2", source_field: "amount" };

        for (const [sec, field, want] of [
            [
                section({ aggregationRules: [{ ...total, op: "SUM" }] }),
                { ...city, fieldType: "decimal" },
                "Total: Sum of Amount from the lines.",
            ],
            [
                section(),
                { ...city, fetchFromField: "client", fetchFromCol: "town" },
                "Fetched from Client › town.",
            ],
            [
                section({
                    autoNumberField: "city",
                    autoNumberPrefix: "INV-",
                    autoNumberPadding: 4,
                }),
                city,
                "Numbered, e.g. INV-0001.",
            ],
        ]) {
            setActivePinia(createPinia());
            const w = mount(AppFieldRow, {
                props: { field, section: sec, sections: [sec, lines], workspaceId: "ws" },
            });

            await expand(w);

            expect(w.text(), want).toContain(want);
            expect(w.findAllComponents(BaseSelect).map((x) => x.props("label"))).toEqual([
                "Column",
            ]);
            w.unmount();
        }
    });

    it("offers a calculation field no answer", async () => {
        const w = mountRow({ ...city, name: "total", fieldType: "calculations" });

        await expand(w);

        expect(w.text()).not.toContain("Required");
    });
});
