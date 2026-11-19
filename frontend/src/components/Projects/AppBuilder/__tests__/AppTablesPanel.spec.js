// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import AppTablesPanel from "@/components/Projects/AppBuilder/AppTablesPanel.vue";

describe("AppTablesPanel", () => {
    it("keeps two workspaces of the same name apart", async () => {
        const w = mount(AppTablesPanel, {
            props: {
                tables: [
                    { id: "t1", name: "Orders", workspaceId: "w1", workspaceName: "Sales" },
                    { id: "t2", name: "Leads", workspaceId: "w2", workspaceName: "Sales" },
                ],
            },
        });
        const groups = w.findAll("button[aria-expanded]");

        expect(groups.map((g) => g.text())).toEqual(["Sales", "Sales"]);

        await groups[0].trigger("click");

        expect(groups[0].attributes("aria-expanded")).toBe("false");
        expect(groups[1].attributes("aria-expanded")).toBe("true");
    });
});
