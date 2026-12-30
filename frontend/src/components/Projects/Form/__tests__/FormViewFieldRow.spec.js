// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import FormViewFieldRow from "@/components/Projects/Form/FormViewFieldRow.vue";
import workspaceService from "@/services/workspaceService";

vi.mock("@/services/workspaceService", () => ({
    default: { getLinkedRecordsLite: vi.fn(), getTableStatusTypes: vi.fn() },
}));

let w;

async function mountRow(field, props = {}) {
    w = mount(FormViewFieldRow, {
        props: {
            field: { header_name: "budget", label: "Budget", visible: true, ...field },
            fields: [],
            workspaceId: "w1",
            tableId: "t1",
            ...props,
        },
        global: { stubs: { Portal: { template: "<div><slot /></div>" } } },
        attachTo: document.body,
    });
    await w.find("button[aria-expanded]").trigger("click");

    return w;
}

function inputLabelled(text) {
    const label = w.findAll("label").find((l) => l.text().startsWith(text));

    return label && w.find(`[id="${label.attributes("for")}"]`);
}

describe("FormViewFieldRow", () => {
    beforeEach(() => setActivePinia(createPinia()));

    afterEach(() => w?.unmount());

    it("keeps a field's default as it would be answered", async () => {
        await mountRow({ field_type: "text" });

        await inputLabelled("Default value").setValue("Website");

        expect(w.emitted("update").at(-1)).toEqual([
            { default_value: "Website", default_items: [] },
        ]);
    });

    it("makes a field read-only", async () => {
        await mountRow({ field_type: "text", default_value: "Website" });

        await inputLabelled("Read-only").setValue(true);

        expect(w.emitted("update").at(-1)).toEqual([{ read_only: true }]);
    });

    it("says a lookup shows empty on the form until it is sent", async () => {
        await mountRow({ field_type: "calculations", formula: { type: "rollup", name: "ROLLUP" } });

        expect(w.text()).toContain("so the form shows it empty");
    });

    it("says nothing of linked rows for a calculation the form works out", async () => {
        await mountRow({
            field_type: "calculations",
            formula: { type: "expression", source: "1" },
        });

        expect(w.text()).not.toContain("so the form shows it empty");
    });

    it("offers no default for a file field", async () => {
        await mountRow({ field_type: "file" });

        expect(w.text()).not.toContain("Default value");
        expect(w.text()).not.toContain("Read-only");
    });

    it("lists a link's default rows by name, as the form's picker does", async () => {
        workspaceService.getLinkedRecordsLite.mockResolvedValue({ data: [] });
        await mountRow({ field_type: "link", linked_id: "t-clients" });

        await w.findComponent({ name: "FormFieldInput" }).props("rowsLoader")({
            page: 1,
            limit: 50,
            search: "",
        });

        expect(workspaceService.getLinkedRecordsLite).toHaveBeenLastCalledWith(
            "w1",
            "t-clients",
            expect.objectContaining({ order: "name" }),
        );
    });

    it("picks a master link's default from the tables it may name", async () => {
        await mountRow(
            { field_type: "master link" },
            { linkTables: [{ id: "tbl-c", name: "Clients" }] },
        );

        expect(w.text()).toContain("Default value");
        const picker = w.findAll("button").find((b) => b.text() === "Select table");

        await picker.trigger("click");
        await w
            .findAll("li")
            .find((o) => o.text() === "Clients")
            .trigger("click");

        expect(w.emitted("update").at(-1)[0]).toMatchObject({ default_value: "tbl-c" });
    });
});
