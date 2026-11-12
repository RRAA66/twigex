// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import RoleAppPermissions from "@/components/Projects/Members/RoleAppPermissions.vue";

const apps = [{ id: "a1", name: "Invoices" }];

function mountPerms(modelValue) {
    return mount(RoleAppPermissions, { props: { apps, modelValue } });
}

describe("RoleAppPermissions", () => {
    it("switches to custom by granting every app, and back by clearing", async () => {
        const w = mountPerms([]);
        const [all, custom] = w.findAll("button");

        expect(all.attributes("aria-pressed")).toBe("true");

        await custom.trigger("click");

        expect(w.emitted("update:modelValue")).toEqual([
            [[{ app_id: "a1", action: "view", level: 0 }]],
        ]);
    });

    it("names each app's controls and sends their changes", async () => {
        const w = mountPerms([{ app_id: "a1", action: "view", level: 0 }]);
        const view = w.find("input[aria-label='View: Invoices']");
        const level = w.find("select[aria-label='Level: Invoices']");
        const submissions = w.find("input[aria-label='See submissions: Invoices']");

        await level.setValue("2");
        await submissions.setValue(true);
        await view.setValue(false);

        expect(w.emitted("update:modelValue")).toEqual([
            [[{ app_id: "a1", action: "view", level: 2 }]],
            [
                [
                    { app_id: "a1", action: "view", level: 0 },
                    { app_id: "a1", action: "view_submissions", level: 0 },
                ],
            ],
            [[{ app_id: "a1", action: "hidden", level: 0 }]],
        ]);
    });
});
