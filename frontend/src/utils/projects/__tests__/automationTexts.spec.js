// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, describe, expect, it } from "vitest";
import { setLocale } from "@/i18n/index.js";
import {
    automationReason,
    automationRunReason,
    automationWarningTexts,
    automationWhy,
} from "@/utils/projects/automationTexts.js";

describe("automationReason", () => {
    it("names a known reason", () => {
        expect(automationReason("table_gone")).toBe("its table was deleted.");
    });

    it("shows an unknown one as it came", () => {
        expect(automationReason("something new")).toBe("something new");
    });
});

describe("automationRunReason", () => {
    it("words a code with its count", () => {
        expect(automationRunReason("members_blocked:2")).toBe(
            "2 channel members cannot see the row or a field it uses",
        );
        expect(automationRunReason("members_blocked:1")).toBe(
            "1 channel member cannot see the row or a field it uses",
        );
    });

    it("shows text kept before codes as it came", () => {
        expect(automationRunReason("loop guard")).toBe("loop guard");
    });
});

describe("automationWarningTexts", () => {
    it("words each warning", () => {
        expect(
            automationWarningTexts([
                { code: "busy_table", count: 120 },
                { code: "duplicate", name: "New ticket" },
            ]),
        ).toEqual([
            "No conditions: this posts on every new row (120 rows were added in the last 7 days).",
            "“New ticket” already does the same: same trigger, conditions and channel.",
        ]);
    });
});

describe("automationWhy", () => {
    afterEach(() => setLocale("en"));

    it("names who and what", () => {
        const field = { code: "cannot_see_field", user_name: "Bob Smith", field_name: "Salary" };

        expect(automationWhy(field)).toBe("Bob Smith cannot see field Salary");
        expect(automationWhy({ code: "cannot_see_row", user_name: "Carol" })).toBe(
            "Carol cannot see this row",
        );
        expect(
            automationWhy({
                code: "owner_lost_permission",
                user_name: "Ada",
                permission: "manage_automations",
            }),
        ).toBe("Owner Ada lost permission Manage automations");
        expect(automationWhy({ code: "channel_public", channel_name: "x" })).toBe(
            "Channel #x became public",
        );
    });

    it("falls back to a generic text for a name the viewer may not see", () => {
        expect(automationWhy({ code: "cannot_see_field" })).toBe(
            "Someone cannot see a field the message uses",
        );
        expect(automationWhy({ code: "channel_public" })).toBe("The channel became public");
        expect(automationWhy({ code: "something_new" })).toBe("");
    });

    it("words them in Latvian", async () => {
        await setLocale("lv");

        const field = { code: "cannot_see_field", user_name: "Bob Smith", field_name: "Salary" };

        expect(automationWhy(field)).toBe("Bob Smith neredz lauku Salary");
    });
});
