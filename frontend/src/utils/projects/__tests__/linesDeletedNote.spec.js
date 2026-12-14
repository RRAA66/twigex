// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, beforeEach, vi } from "vitest";
import workspaceService from "@/services/workspaceService";
import { linesDeletedNote, withLinesNote } from "@/utils/projects/linesDeletedNote";

vi.mock("@/services/workspaceService", () => ({
    default: { countLinesOf: vi.fn() },
}));

beforeEach(() => {
    vi.clearAllMocks();
});

describe("linesDeletedNote", () => {
    it("says how many lines go with the rows", async () => {
        workspaceService.countLinesOf.mockResolvedValue({ data: { count: 3 } });

        expect(await linesDeletedNote("ws", "orders", ["o1", "o2"])).toBe(
            "This also deletes 3 lines.",
        );
        expect(workspaceService.countLinesOf).toHaveBeenCalledWith({
            workspace_id: "ws",
            table_id: "orders",
            ids: ["o1", "o2"],
        });
    });

    it("says one line", async () => {
        workspaceService.countLinesOf.mockResolvedValue({ data: { count: 1 } });

        expect(await linesDeletedNote("ws", "orders", ["o1"])).toBe("This also deletes 1 line.");
    });

    it("says nothing when no line goes, or the count cannot be read", async () => {
        workspaceService.countLinesOf.mockResolvedValue({ data: { count: 0 } });
        expect(await linesDeletedNote("ws", "orders", ["o1"])).toBe("");

        workspaceService.countLinesOf.mockRejectedValue(new Error("offline"));
        expect(await linesDeletedNote("ws", "orders", ["o1"])).toBe("");
    });

    it("asks nothing for no rows", async () => {
        expect(await linesDeletedNote("ws", "orders", [])).toBe("");
        expect(workspaceService.countLinesOf).not.toHaveBeenCalled();
    });
});

describe("withLinesNote", () => {
    it("adds the note to the message, or leaves the message alone", () => {
        expect(withLinesNote("Delete this item?", "This also deletes 3 lines.")).toBe(
            "Delete this item? This also deletes 3 lines.",
        );
        expect(withLinesNote("Delete this item?", "")).toBe("Delete this item?");
    });
});
