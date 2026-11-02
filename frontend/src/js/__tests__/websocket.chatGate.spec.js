// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { handleEvent, onProjectChange } from "@/js/websocket";

vi.mock("@/services/userService", () => ({ default: {} }));
vi.mock("@/services/chatService", () => ({ default: {} }));
vi.mock("@/services/notificationService", () => ({ default: {} }));

// A connection opened with initialize({chat: false}) (a public app page) never
// runs initialize({chat: true}), so chat/notification module state is never
// wired up. The backend's Hub delivers by user id, not by page, so this same
// connection can still receive a chat event meant for another tab; it must be
// ignored, not crash on the null channelsStore/route/userStore.
describe("handleEvent without chat initialized", () => {
    it("ignores a chat event instead of throwing on null chat state", () => {
        expect(() =>
            handleEvent({
                event: "post",
                data: { post: { id: "p1", channel_id: "c1", user_id: "u1" }, mentions: [] },
            }),
        ).not.toThrow();
    });

    it("still dispatches project_change to listeners", () => {
        const listener = vi.fn();
        const stop = onProjectChange(listener);
        const change = { type: "APP_CONFIG_CHANGED", workspace_id: "w1" };

        handleEvent({ event: "project_change", data: change });
        stop();

        expect(listener).toHaveBeenCalledWith(change);
    });
});
