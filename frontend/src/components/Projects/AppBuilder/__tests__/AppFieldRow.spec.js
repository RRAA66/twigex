// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppFieldRow from "@/components/Projects/AppBuilder/AppFieldRow.vue";
import AppFieldAggregation from "@/components/Projects/AppBuilder/AppFieldAggregation.vue";
import AppFieldFetchFrom from "@/components/Projects/AppBuilder/AppFieldFetchFrom.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({
    default: { getTableFieldsForApp: vi.fn() },
}));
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
    beforeEach(() => {
        vi.clearAllMocks();
        appService.getTableFieldsForApp.mockResolvedValue({
            data: [{ name: "city", display_name: "Town" }],
        });
    });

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

    it("opens itself when asked to show a problem", async () => {
        const w = mountRow(name, { props: { expand: false } });

        await w.setProps({ expand: true });

        expect(w.find("button[aria-expanded]").attributes("aria-expanded")).toBe("true");
    });

    it("asks a hidden name to be filled from another field", async () => {
        const w = mountRow(name, { props: { expand: true, nameFillError: true } });

        expect(w.find("[role='alert']").exists()).toBe(true);

        w.findAllComponents(BaseSelect)
            .find((s) => s.props("label") === "Auto-fill from")
            .vm.$emit("update:modelValue", "s1::city");

        expect(w.emitted("updateSection")).toEqual([
            [{ nameFillSectionId: "s1", nameFillField: "city" }],
        ]);
    });

    it("replaces only this field's totalling rule", async () => {
        const other = { target_field: "total", source_section_id: "s2", source_field: "x" };
        const w = mountRow(
            { ...city, fieldType: "decimal" },
            { sec: section({ aggregationRules: [other] }) },
        );

        await expand(w);
        w.findComponent(AppFieldAggregation)
            .findComponent(BaseSelect)
            .vm.$emit("update:modelValue", "s2::amount");

        expect(w.emitted("updateSection")).toEqual([
            [
                {
                    aggregationRules: [
                        other,
                        {
                            target_field: "city",
                            source_section_id: "s2",
                            source_field: "amount",
                            op: "SUM",
                        },
                    ],
                },
            ],
        ]);
    });

    it("offers totalling only on a number field", async () => {
        for (const [fieldType, offered] of [
            ["url", false],
            ["text", false],
            ["number", true],
            ["decimal", true],
        ]) {
            const w = mountRow({ ...city, fieldType });

            await expand(w);

            expect(w.findComponent(AppFieldAggregation).exists(), fieldType).toBe(offered);
            w.unmount();
        }
    });

    it("lists the picked link's columns to copy from", async () => {
        const w = mountRow({ ...city, fetchFromField: "client" });

        await expand(w);
        await flushPromises();

        const fetch = w.findComponent(AppFieldFetchFrom);
        const [picker, column] = fetch.findAllComponents(BaseSelect);

        expect(appService.getTableFieldsForApp).toHaveBeenCalledWith("ws", "t-clients");
        expect(column.props("options").map((o) => o.label)).toContain("Town");

        picker.vm.$emit("update:modelValue", "");
        column.vm.$emit("update:modelValue", "city");

        expect(w.emitted("update")).toEqual([
            [{ fetchFromField: "", fetchFromCol: "" }],
            [{ fetchFromField: "client", fetchFromCol: "city" }],
        ]);
    });

    it("shows a marked table's totalling and copying rules without letting them change", async () => {
        for (const rulesFromTable of [false, true]) {
            const sec = section({ rules_from_table: rulesFromTable });
            const w = mountRow({ ...city, fieldType: "number" }, { sec });

            await expand(w);

            const sets = [AppFieldAggregation, AppFieldFetchFrom].map(
                (c) => w.findComponent(c).element.closest("fieldset").disabled,
            );

            expect(sets, String(rulesFromTable)).toEqual([rulesFromTable, rulesFromTable]);
            w.unmount();
        }
    });

    it("offers no copying on a link field itself", async () => {
        const w = mountRow(client);

        await expand(w);

        expect(w.findComponent(AppFieldFetchFrom).exists()).toBe(false);
    });

    it("offers a calculation field neither an answer nor copying", async () => {
        const w = mountRow({ ...city, name: "total", fieldType: "calculations" });

        await expand(w);

        expect(w.text()).not.toContain("Required");
        expect(w.findComponent(AppFieldFetchFrom).exists()).toBe(false);
    });
});
