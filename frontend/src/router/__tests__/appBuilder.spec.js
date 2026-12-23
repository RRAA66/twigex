// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";

vi.mock("@/utils/utils", async (importOriginal) => {
    const original = await importOriginal();

    return { ...original, hasSessionCookie: () => true };
});

vi.mock("@/services/configService", () => ({ default: { config: vi.fn() } }));
vi.mock("@/services/settingsService", () => ({ default: { getLicense: vi.fn() } }));

import router from "@/router";
import { useSettingsStore } from "@/store/settings";
import settingsService from "@/services/settingsService";

const appPages = [
    { name: "app-builder", params: { id: "w1" } },
    { name: "app-builder", params: { id: "w1", appId: "a1" } },
    { name: "public-app", params: { token: "token-1" } },
];

describe("app pages", () => {
    beforeEach(async () => {
        setActivePinia(createPinia());
        settingsService.getLicense.mockResolvedValue({ data: { workspace_roles: true } });
        await router.push("/profile");
    });

    for (const page of appPages) {
        it(`${page.name} ${JSON.stringify(page.params)} does not open with AppBuilder off`, async () => {
            useSettingsStore().setConfig({
                FeatureFlags: { AppBuilder: false },
                EnterpriseModule: true,
            });

            await router.push(page);

            expect(router.currentRoute.value.name).not.toBe(page.name);
        });

        it(`${page.name} ${JSON.stringify(page.params)} does not open without workspace roles in the licence`, async () => {
            useSettingsStore().setConfig({
                FeatureFlags: { AppBuilder: true },
                EnterpriseModule: true,
            });
            settingsService.getLicense.mockResolvedValue({ data: { workspace_roles: false } });

            await router.push(page);

            expect(router.currentRoute.value.name).not.toBe(page.name);
        });

        it(`${page.name} ${JSON.stringify(page.params)} does not open in a build without the enterprise module`, async () => {
            useSettingsStore().setConfig({
                FeatureFlags: { AppBuilder: true },
                EnterpriseModule: false,
            });

            await router.push(page);

            expect(router.currentRoute.value.name).not.toBe(page.name);
        });

        it(`${page.name} ${JSON.stringify(page.params)} opens with AppBuilder on`, async () => {
            useSettingsStore().setConfig({
                FeatureFlags: { AppBuilder: true },
                EnterpriseModule: true,
            });

            await router.push(page);

            expect(router.currentRoute.value.name).toBe(page.name);
        });
    }
});
