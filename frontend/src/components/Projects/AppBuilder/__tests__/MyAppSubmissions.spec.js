// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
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
});
