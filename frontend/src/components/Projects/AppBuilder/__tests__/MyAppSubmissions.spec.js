// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { t } from "@/i18n/index.js";
import MyAppSubmissions from "@/components/Projects/AppBuilder/MyAppSubmissions.vue";
import appService from "@/services/appService";
import { useUserStore } from "@/store/user";

vi.mock("@/services/appService", () => ({
    default: { getMyAppSubmissions: vi.fn(), getMyAppSubmission: vi.fn() },
}));

describe("MyAppSubmissions", () => {
    it("shows when each was sent in the user's own time zone and clock", async () => {
        setActivePinia(createPinia());
        useUserStore().setUser({ id: "u1", timezone: { manualTimezone: "Asia/Almaty" } });
        appService.getMyAppSubmissions.mockResolvedValue({
            data: [{ id: "s1", submitted_at: Date.UTC(2026, 10, 12, 9, 30) / 1000 }],
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok" } });

        await flushPromises();

        expect(w.text()).toContain("12.11.2026 14:30");
    });

    it("labels a built-in field in the user's language and others as typed", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "f1",
                        section_name: "Orders",
                        headers: [
                            { header_name: "due_date", label: "due_date", visible: true },
                            { header_name: "qty", label: "Quantity", visible: true },
                        ],
                        tasks: [{ due_date: "2026-11-20", qty: 3 }],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok" } });

        await flushPromises();
        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.findAll("dt").map((dt) => dt.text())).toEqual([
            t.value("projects.grid_view.due_date"),
            "Quantity",
        ]);
    });
});
