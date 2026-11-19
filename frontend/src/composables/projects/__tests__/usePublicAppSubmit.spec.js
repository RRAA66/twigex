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
});
