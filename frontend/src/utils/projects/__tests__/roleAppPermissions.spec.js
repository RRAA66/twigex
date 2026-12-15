// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { customAppPerms, hasAppPerm, setAppView } from "@/utils/projects/roleAppPermissions";

describe("customAppPerms", () => {
    it("grants view on every app", () => {
        const perms = customAppPerms([{ id: "a1" }, { id: "a2" }]);

        expect(hasAppPerm(perms, "a1", "view")).toBe(true);
        expect(hasAppPerm(perms, "a2", "view")).toBe(true);
    });
});

describe("setAppView", () => {
    it("replaces every entry of an unticked app with hidden", () => {
        const perms = setAppView(customAppPerms([{ id: "a1" }, { id: "a2" }]), "a1", false);

        expect(perms.filter((p) => p.app_id === "a1")).toEqual([
            { app_id: "a1", action: "hidden" },
        ]);
        expect(hasAppPerm(perms, "a2", "view")).toBe(true);
    });

    it("drops hidden when the app is ticked again", () => {
        const perms = setAppView(setAppView([], "a1", false), "a1", true);

        expect(perms).toEqual([{ app_id: "a1", action: "view" }]);
    });
});
