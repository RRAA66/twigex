// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { movesByTable, setTableMoves } from "@/utils/projects/roleStatusMoves";

const moves = [
    { table_id: "t1", from_status: "draft", to_status: "submitted", locks_row: false },
    { table_id: "t1", from_status: "submitted", to_status: "approved", locks_row: true },
    { table_id: "t2", from_status: "", to_status: "open", locks_row: false },
];

describe("movesByTable", () => {
    it("groups the moves of each table", () => {
        expect(movesByTable(moves)).toEqual([
            {
                tableId: "t1",
                moves: [
                    { from: "draft", to: "submitted", locks: false },
                    { from: "submitted", to: "approved", locks: true },
                ],
            },
            { tableId: "t2", moves: [{ from: "", to: "open", locks: false }] },
        ]);
    });
});

describe("setTableMoves", () => {
    it("replaces the table's moves and drops unfinished ones", () => {
        const next = setTableMoves(moves, "t1", [
            { from: "", to: "draft", locks: false },
            { from: "draft", to: "" },
            { from: "draft", to: "draft" },
        ]);

        expect(next).toEqual([
            { table_id: "t2", from_status: "", to_status: "open", locks_row: false },
            { table_id: "t1", from_status: "", to_status: "draft", locks_row: false },
        ]);
    });
});
