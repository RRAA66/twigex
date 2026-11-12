// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { useCreateApp } from "@/composables/projects/useCreateApp";
import appService from "@/services/appService";

const push = vi.fn();

vi.mock("vue-router", () => ({ useRouter: () => ({ push }) }));
vi.mock("@/services/appService", () => ({ default: { createWorkspaceApp: vi.fn() } }));

describe("useCreateApp", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        setActivePinia(createPinia());
    });

    it("creates one app however often it is asked while the first is on its way", async () => {
        appService.createWorkspaceApp.mockResolvedValue({ data: { id: "a1" } });

        const { createApp } = useCreateApp();

        await Promise.all([createApp("ws"), createApp("ws")]);

        expect(appService.createWorkspaceApp).toHaveBeenCalledTimes(1);
        expect(push).toHaveBeenCalledWith({
            name: "app-builder",
            params: { id: "ws", appId: "a1" },
        });
    });

    it("can create another once the first has failed", async () => {
        appService.createWorkspaceApp.mockRejectedValueOnce(new Error("down"));
        appService.createWorkspaceApp.mockResolvedValueOnce({ data: { id: "a2" } });

        const { createApp } = useCreateApp();

        await createApp("ws");
        await createApp("ws");

        expect(appService.createWorkspaceApp).toHaveBeenCalledTimes(2);
    });
});
