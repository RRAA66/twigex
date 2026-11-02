// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import {
    appPermLevel,
    customAppPerms,
    hasAppPerm,
    setAppAction,
    setAppPermLevel,
    setAppView,
} from "@/utils/projects/roleAppPermissions";

describe("customAppPerms", () => {
    it("grants view on every app", () => {
        const perms = customAppPerms([{ id: "a1" }, { id: "a2" }]);

        expect(hasAppPerm(perms, "a1", "view")).toBe(true);
        expect(hasAppPerm(perms, "a2", "view")).toBe(true);
        expect(hasAppPerm(perms, "a1", "view_submissions")).toBe(false);
    });
});

describe("setAppView", () => {
    it("replaces every entry of an unticked app with hidden", () => {
        const perms = setAppView(customAppPerms([{ id: "a1" }, { id: "a2" }]), "a1", false);

        expect(perms.filter((p) => p.app_id === "a1")).toEqual([
            { app_id: "a1", action: "hidden", level: 0 },
        ]);
        expect(hasAppPerm(perms, "a2", "view")).toBe(true);
    });

    it("drops hidden when the app is ticked again", () => {
        const perms = setAppView(setAppView([], "a1", false), "a1", true);

        expect(perms).toEqual([{ app_id: "a1", action: "view", level: 0 }]);
    });
});

describe("setAppAction", () => {
    it("adds and removes one action without touching the others", () => {
        let perms = customAppPerms([{ id: "a1" }]);

        perms = setAppAction(perms, "a1", "view_submissions", true);
        expect(hasAppPerm(perms, "a1", "view_submissions")).toBe(true);

        perms = setAppAction(perms, "a1", "view_submissions", false);
        expect(hasAppPerm(perms, "a1", "view_submissions")).toBe(false);
        expect(hasAppPerm(perms, "a1", "view")).toBe(true);
    });
});

describe("setAppPermLevel", () => {
    it("stores the level on the view entry", () => {
        let perms = setAppAction(customAppPerms([{ id: "a1" }]), "a1", "view_submissions", true);

        perms = setAppPermLevel(perms, "a1", 3);

        expect(appPermLevel(perms, "a1")).toBe(3);
        expect(perms.find((p) => p.action === "view_submissions").level).toBe(0);
    });

    it("reads 0 for an app without view", () => {
        expect(appPermLevel([], "a1")).toBe(0);
    });
});
