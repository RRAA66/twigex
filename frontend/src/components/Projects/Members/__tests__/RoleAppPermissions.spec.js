// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import RoleAppPermissions from "@/components/Projects/Members/RoleAppPermissions.vue";

const apps = [{ id: "a1", name: "Invoices" }];

function mountPerms(modelValue, custom = modelValue.length > 0) {
    return mount(RoleAppPermissions, { props: { apps, modelValue, custom } });
}

describe("RoleAppPermissions", () => {
    it("switches to custom by granting every app, and back by clearing", async () => {
        const w = mountPerms([]);
        const [all, custom] = w.findAll("button");

        expect(all.attributes("aria-pressed")).toBe("true");

        await custom.trigger("click");

        expect(w.emitted("update:custom")).toEqual([[true]]);
        expect(w.emitted("update:modelValue")).toEqual([[[{ app_id: "a1", action: "view" }]]]);
    });

    it("switches back to all apps by clearing the ticks", async () => {
        const w = mountPerms([{ app_id: "a1", action: "view" }]);
        const [all] = w.findAll("button");

        await all.trigger("click");

        expect(w.emitted("update:custom")).toEqual([[false]]);
        expect(w.emitted("update:modelValue")).toEqual([[[]]]);
    });

    it("stays on custom with no app ticked", () => {
        const w = mountPerms([], true);
        const [all, custom] = w.findAll("button");

        expect(all.attributes("aria-pressed")).toBe("false");
        expect(custom.attributes("aria-pressed")).toBe("true");
        expect(w.find("input[aria-label='View: Invoices']").element.checked).toBe(false);
    });

    it("names each app's view box and sends its change, with no level control", async () => {
        const w = mountPerms([{ app_id: "a1", action: "view" }]);
        const view = w.find("input[aria-label='View: Invoices']");

        expect(w.find("select").exists()).toBe(false);

        await view.setValue(false);

        expect(w.emitted("update:modelValue")).toEqual([[[{ app_id: "a1", action: "hidden" }]]]);
    });
});
