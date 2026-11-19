// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppFieldRow from "@/components/Projects/AppBuilder/AppFieldRow.vue";

const city = {
    headerId: "city",
    name: "city",
    label: "City",
    fieldType: "text",
    visible: true,
    columnWidth: "left",
};
const section = {
    id: "s1",
    tableId: "t1",
    tableName: "Invoices",
    sectionType: "form",
    fields: [city],
};

function mountRow(field) {
    setActivePinia(createPinia());

    return mount(AppFieldRow, { props: { field, section } });
}

async function expand(w) {
    await w.find("button[aria-expanded]").trigger("click");
}

describe("AppFieldRow", () => {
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

    it("asks no answer of a calculation field", async () => {
        const w = mountRow({ ...city, name: "total", fieldType: "calculations" });

        await expand(w);

        expect(w.text()).not.toContain("Required");
    });
});
