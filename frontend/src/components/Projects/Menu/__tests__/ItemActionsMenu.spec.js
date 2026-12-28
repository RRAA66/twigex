// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ItemActionsMenu from "@/components/Projects/Menu/ItemActionsMenu.vue";

async function openMenu(props) {
    const w = mount(ItemActionsMenu, {
        props: { item: { id: "t1" }, canEdit: true, ...props },
        attachTo: document.body,
    });

    await w.find("button").trigger("click");
    await flushPromises();

    return w;
}

describe("ItemActionsMenu", () => {
    it("offers a table's lines and rules only where they may be set", async () => {
        const without = await openMenu({});

        expect(document.body.textContent).not.toContain("Lines and rules");
        without.unmount();

        const allowed = await openMenu({ canSetRules: true });
        const rules = [...document.body.querySelectorAll("button")].find(
            (b) => b.textContent.trim() === "Lines and rules",
        );

        rules.click();

        expect(allowed.emitted("rules")).toEqual([[{ id: "t1" }]]);
        allowed.unmount();
    });

    it("opens a table's automations only for those who may manage them", async () => {
        const without = await openMenu({});

        expect(document.body.textContent).not.toContain("Automations");
        without.unmount();

        const allowed = await openMenu({ canAutomate: true });
        const automations = [...document.body.querySelectorAll("button")].find(
            (b) => b.textContent.trim() === "Automations",
        );

        automations.click();

        expect(allowed.emitted("automations")).toEqual([[{ id: "t1" }]]);
        allowed.unmount();
    });
});
