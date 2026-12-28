// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import {
    automationReason,
    automationRunReason,
    automationWarningTexts,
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
            "2 channel members cannot see this row",
        );
        expect(automationRunReason("members_blocked:1")).toBe(
            "1 channel member cannot see this row",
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
