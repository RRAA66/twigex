// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import constructNotificationMessage, { postNotificationText } from "@/utils/notifications.js";

const users = {
    u1: { name: "Ada", lastname: "Abele" },
    "user-caller": { id: "user-caller", name: "Anna", lastname: "Ozola" },
};

vi.mock("@/store/user", () => ({
    useUserStore: () => ({
        getUserById: (id) => users[id],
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

    it("words an automation alert without naming its sender, even with the prefix", () => {
        const off = constructNotificationMessage(
            {
                app: "projects",
                sender: "u1",
                details: {
                    notificationType: "automation_alert",
                    automationName: "New ticket",
                    kind: "turned_off",
                    detail: "channel_gone",
                },
            },
            true,
        );

        expect(off).toBe(
            "Automation “New ticket” was turned off: its channel was deleted or archived. Pick another channel.",
        );

        const failed = constructNotificationMessage({
            app: "projects",
            sender: "u1",
            details: {
                notificationType: "automation_alert",
                automationName: "New ticket",
                kind: "failed",
                detail: "connection lost",
            },
        });

        expect(failed).toBe("Automation “New ticket” failed: connection lost");
    });

    it("words the alert about runs skipped because someone cannot see the row", () => {
        const skipped = constructNotificationMessage({
            app: "projects",
            sender: "u1",
            details: {
                notificationType: "automation_alert",
                automationName: "New ticket",
                kind: "skipped",
                detail: "members_blocked:1",
            },
        });

        expect(skipped).toBe(
            "Automation “New ticket”: runs were skipped because someone cannot see the row or a field it uses. See Run history.",
        );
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

describe("missed call notification", () => {
    const missedCall = {
        app: "chat",
        sender: "user-caller",
        details: { notificationType: "call_missed" },
    };

    it("names the caller where no name is shown above it", () => {
        expect(constructNotificationMessage(missedCall, true)).toBe("Missed call from Anna Ozola");
    });

    it("does not repeat the caller under their name in the bell", () => {
        expect(constructNotificationMessage(missedCall)).toBe("Missed call");
    });
});
