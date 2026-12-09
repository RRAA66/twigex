// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { usePublicAppSubmit } from "@/composables/projects/usePublicAppSubmit";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({ default: { submitPublicApp: vi.fn() } }));

const section = {
    id: "s1",
    table_id: "t1",
    section_type: "form",
    fields: [{ header_name: "site", label: "Website", field_type: "url", visible: true }],
};

describe("usePublicAppSubmit", () => {
    beforeEach(() => vi.clearAllMocks());

    it("refuses a link that would run code, at the field, before sending", async () => {
        const app = usePublicAppSubmit([section]);

        app.initFormData([section]);
        app.formData.s1[0].site = "javascript:alert(1)";

        expect(await app.submitApp("tok", [section])).toBe(false);
        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(app.fieldErrors["s1.0.site"]).toBe(
            "Enter a web address starting with http:// or https://.",
        );

        app.formData.s1[0].site = "data:text/html,x";
        await nextTick();
        expect(app.fieldErrors["s1.0.site"]).toBeTruthy();

        app.formData.s1[0].site = "example.com";
        await nextTick();
        expect(app.fieldErrors["s1.0.site"]).toBeUndefined();
    });

    it("asks for the Name at the field when no rule names the row, and sends nothing", async () => {
        const orders = {
            id: "s3",
            table_id: "t1",
            section_type: "form",
            fields: [{ header_name: "name", label: "Name", field_type: "text", visible: true }],
        };
        const app = usePublicAppSubmit([orders]);

        app.initFormData([orders]);

        expect(await app.submitApp("tok", [orders])).toBe(false);
        expect(appService.submitPublicApp).not.toHaveBeenCalled();
        expect(app.fieldErrors["s3.0.name"]).toBe("The Name field is required in our tables");

        app.formData.s3[0].name = "Order 1";
        await nextTick();
        expect(app.fieldErrors["s3.0.name"]).toBeUndefined();
    });

    it("does not ask for the Name when the table's rule names the row", async () => {
        appService.submitPublicApp.mockResolvedValue({ data: {} });
        const orders = {
            id: "s4",
            table_id: "t1",
            section_type: "form",
            name_fill_field: "code",
            fields: [
                { header_name: "name", label: "Name", field_type: "text", visible: true },
                { header_name: "code", label: "Code", field_type: "text", visible: true },
            ],
        };
        const app = usePublicAppSubmit([orders]);

        app.initFormData([orders]);
        app.formData.s4[0].code = "A1";

        expect(await app.submitApp("tok", [orders])).toBe(true);
    });

    it("neither asks for nor sends a field the role may only read", async () => {
        const priced = {
            id: "s2",
            table_id: "t1",
            section_type: "form",
            fields: [
                { header_name: "name", label: "Name", field_type: "text", visible: true },
                {
                    header_name: "price",
                    label: "Price",
                    field_type: "decimal",
                    visible: true,
                    required: true,
                    read_only: true,
                },
            ],
        };
        const app = usePublicAppSubmit([priced]);

        appService.submitPublicApp.mockResolvedValue({ data: {} });
        app.initFormData([priced]);
        app.formData.s2[0].name = "Order";
        app.formData.s2[0].price = "9";

        expect(await app.submitApp("tok", [priced])).not.toBe(false);
        const sent = appService.submitPublicApp.mock.calls[0][1].sections[0].fields;

        expect(sent).toEqual({ name: "Order" });
    });
});

describe("usePublicAppSubmit defaults", () => {
    it("starts a date that defaults to today on the user's today", () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date(2026, 10, 30, 9, 0));
        const dated = {
            id: "s2",
            section_type: "form",
            fields: [
                {
                    header_name: "invoice_date",
                    field_type: "date",
                    visible: true,
                    default_value: "today",
                },
                { header_name: "due", field_type: "date", visible: true },
            ],
        };
        const app = usePublicAppSubmit([dated]);

        app.initFormData([dated]);

        expect(app.formData.s2[0].invoice_date).toBe("2026-11-30");
        expect(app.formData.s2[0].due).toBe("");
        vi.useRealTimers();
    });
});
