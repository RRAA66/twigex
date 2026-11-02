// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { fieldAccessByTable, setTableFieldAccess } from "@/utils/projects/roleFieldAccess";

const perms = [
    { table_id: "t1", field_name: "cost", access: "hidden" },
    { table_id: "t1", field_name: "status", access: "read_only" },
    { table_id: "t2", field_name: "salary", access: "hidden" },
];

describe("fieldAccessByTable", () => {
    it("groups the limited fields of each table", () => {
        expect(fieldAccessByTable(perms)).toEqual([
            { tableId: "t1", fields: { cost: "hidden", status: "read_only" } },
            { tableId: "t2", fields: { salary: "hidden" } },
        ]);
    });
});

describe("setTableFieldAccess", () => {
    it("replaces the table's limits and drops editable fields", () => {
        const next = setTableFieldAccess(perms, "t1", { cost: "editable", margin: "hidden" });

        expect(fieldAccessByTable(next)).toEqual([
            { tableId: "t2", fields: { salary: "hidden" } },
            { tableId: "t1", fields: { margin: "hidden" } },
        ]);
    });
});
