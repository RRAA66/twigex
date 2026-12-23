// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { automationReason, automationWarningTexts } from "@/utils/projects/automationTexts.js";

describe("automationReason", () => {
    it("names a known reason", () => {
        expect(automationReason("table_gone")).toBe("its table was deleted.");
    });

    it("shows an unknown one as it came", () => {
        expect(automationReason("something new")).toBe("something new");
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
