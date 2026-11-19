// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import useNotificationOperations from "@/composables/useNotifications.js";
import notificationService from "@/services/notificationService";

const push = vi.fn(() => Promise.resolve());

vi.mock("vue-router", () => ({ useRouter: () => ({ push }) }));
vi.mock("@/services/notificationService", () => ({
    default: { resolve: vi.fn() },
}));

function submission(details) {
    return {
        id: "n1",
        app: "projects",
        details: { notificationType: "app_submission", workspace_id: "ws", ...details },
    };
}

describe("useNotificationOperations", () => {
    beforeEach(() => {
        setActivePinia(createPinia());
        push.mockClear();
        notificationService.resolve.mockResolvedValue({ data: { status: "ok", app: "projects" } });
    });

    it("opens the submissions of the app a submission notification is about", async () => {
        useNotificationOperations().redirect(submission({ appID: "a1" }));
        await flushPromises();

        expect(push).toHaveBeenCalledWith({
            name: "app-builder",
            params: { id: "ws", appId: "a1" },
            query: { tab: "submissions" },
        });
    });

    it("falls back to the workspace's apps when the notification names no app", async () => {
        useNotificationOperations().redirect(submission({}));
        await flushPromises();

        expect(push).toHaveBeenCalledWith({ name: "app-builder", params: { id: "ws" } });
    });
});
