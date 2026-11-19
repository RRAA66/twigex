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

    it("opens a blank app without creating it, so leaving it leaves nothing behind", () => {
        const { createApp } = useCreateApp();

        createApp("ws");

        expect(appService.createWorkspaceApp).not.toHaveBeenCalled();
        expect(push).toHaveBeenCalledWith({
            name: "app-builder",
            params: { id: "ws", appId: "new" },
        });
    });
});
