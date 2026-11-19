// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import constructNotificationMessage, { postNotificationText } from "@/utils/notifications.js";

vi.mock("@/store/user", () => ({
    useUserStore: () => ({
        getUserById: () => ({ name: "Ada", lastname: "Abele" }),
        ensureUsers: () => {},
    }),
}));

describe("postNotificationText", () => {
    it("prefixes the sender's handle", () => {
        expect(postNotificationText("ada.abele", "ping")).toBe("@ada.abele: ping");
    });

    it("omits the prefix rather than naming an unresolved sender", () => {
        for (const handle of [undefined, null, ""]) {
            expect(postNotificationText(handle, "ping")).toBe("ping");
        }
    });

    it("never invents a stand-in handle", () => {
        expect(postNotificationText(undefined, "ping")).not.toContain("@");
    });
});

describe("constructNotificationMessage", () => {
    it("describes an app submission", () => {
        const message = constructNotificationMessage({
            app: "projects",
            sender: "u1",
            details: { notificationType: "app_submission", appName: "Orders" },
        });

        expect(message).toContain("Orders");
    });

    it("does not throw on a type it does not know, so the rest of the list still renders", () => {
        const message = constructNotificationMessage({
            app: "projects",
            sender: "u1",
            details: { notificationType: "something_new" },
        });

        expect(typeof message).toBe("string");
    });
});
