// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";

vi.mock("@/utils/utils", async (importOriginal) => {
    const original = await importOriginal();

    return { ...original, hasSessionCookie: () => true };
});

const me = vi.fn();

vi.mock("@/services/workspaceService", () => ({ default: { me: (id) => me(id) } }));
vi.mock("@/services/settingsService", () => ({
    default: { getLicense: () => Promise.resolve({ data: {} }) },
}));

import router from "@/router";
import { useAlertStore } from "@/store/alerts";

describe("the create role page", () => {
    beforeEach(async () => {
        setActivePinia(createPinia());
        me.mockReset();
        await router.push("/profile");
    });

    it("sends a member who may not create roles to the members page", async () => {
        me.mockResolvedValue({ data: { role: "limited", permissions: ["views_grid"] } });

        await router.push({ name: "create-role", params: { id: "w1" } });

        expect(me).toHaveBeenCalledWith("w1");
        expect(router.currentRoute.value.name).not.toBe("create-role");
        expect(router.currentRoute.value.params).toMatchObject({ id: "w1", tab: "members" });
        expect(useAlertStore().$state).toMatchObject({
            message:
                "You don't have permission to manage roles. Contact your administrator to request access.",
        });
    });

    it("opens for a member who may create roles", async () => {
        me.mockResolvedValue({ data: { role: "admin", permissions: ["create_roles"] } });

        await router.push({ name: "create-role", params: { id: "w1" } });

        expect(router.currentRoute.value.name).toBe("create-role");
    });
});
