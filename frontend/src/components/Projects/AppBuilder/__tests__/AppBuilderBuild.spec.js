// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppBuilderBuild from "@/components/Projects/AppBuilder/AppBuilderBuild.vue";
import AppSectionCard from "@/components/Projects/AppBuilder/AppSectionCard.vue";
import appService from "@/services/appService";

vi.mock("@/services/appService", () => ({ default: { getTableFieldsForApp: vi.fn() } }));

const form = (id) => ({ id, tableId: `t-${id}`, tableName: id, sectionType: "form", fields: [] });
const lines = { id: "s3", tableId: "t3", tableName: "Lines", sectionType: "repeating", fields: [] };

function mountBuild(sections) {
    setActivePinia(createPinia());

    return mount(AppBuilderBuild, {
        props: { app: { sections }, workspaceId: "ws" },
        global: { stubs: { AppSectionCard: true, AppTablesPanel: true } },
    });
}

describe("AppBuilderBuild", () => {
    beforeEach(() => vi.clearAllMocks());

    it("asks once for a repeating table's calculations, for every form section", async () => {
        appService.getTableFieldsForApp.mockResolvedValue({
            data: [
                { name: "total", field_type: "calculations" },
                { name: "qty", field_type: "number" },
            ],
        });

        const w = mountBuild([form("s1"), form("s2"), lines]);

        await flushPromises();

        expect(appService.getTableFieldsForApp).toHaveBeenCalledTimes(1);
        expect(appService.getTableFieldsForApp).toHaveBeenCalledWith("ws", "t3");
        expect(w.findAllComponents(AppSectionCard)[0].props("calcFieldsByTable")).toEqual({
            t3: [{ name: "total", field_type: "calculations" }],
        });
    });

    it("asks again after a failed load once the sections change", async () => {
        appService.getTableFieldsForApp
            .mockRejectedValueOnce(new Error("down"))
            .mockResolvedValueOnce({ data: [] });

        const w = mountBuild([form("s1"), lines]);

        await flushPromises();
        await w.setProps({ app: { sections: [form("s1"), lines, form("s2")] } });
        await flushPromises();

        expect(appService.getTableFieldsForApp).toHaveBeenCalledTimes(2);
    });
});
