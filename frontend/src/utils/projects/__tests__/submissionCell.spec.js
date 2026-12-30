// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { submissionCellText } from "@/utils/projects/submissionCell";

describe("submissionCellText", () => {
    it("shows a linked record by its name", () => {
        expect(submissionCellText({ id: "a1", name: "Acme" })).toBe("Acme");
    });

    it("joins several linked records", () => {
        expect(submissionCellText([{ name: "Acme" }, { name: "Nordic" }])).toBe("Acme, Nordic");
    });

    it("shows a day without its midnight time", () => {
        expect(submissionCellText("2026-11-02T00:00:00Z")).toBe("2026-11-02");
    });

    it("shows plain values as text and nothing for empty ones", () => {
        expect(submissionCellText(12.5)).toBe("12.5");
        expect(submissionCellText(null)).toBe("");
    });

    it("names a person in full", () => {
        expect(submissionCellText({ id: "u2", name: "Anna", lastname: "Berzina" })).toBe(
            "Anna Berzina",
        );
    });
});
