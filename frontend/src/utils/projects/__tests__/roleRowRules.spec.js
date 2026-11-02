// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { rulesByTable, setTableRule } from "@/utils/projects/roleRowRules";

const rules = [
    { table_id: "t1", field_name: "client", record_id: "acme" },
    { table_id: "t1", field_name: "client", record_id: "nordic" },
    { table_id: "t2", field_name: "region", record_id: "west" },
];

describe("rulesByTable", () => {
    it("groups the records of each table and field", () => {
        expect(rulesByTable(rules)).toEqual([
            { tableId: "t1", field: "client", recordIds: ["acme", "nordic"] },
            { tableId: "t2", field: "region", recordIds: ["west"] },
        ]);
    });
});

describe("setTableRule", () => {
    it("replaces the table's rule and keeps the others", () => {
        const next = setTableRule(rules, "t1", "owner", ["anna"]);

        expect(rulesByTable(next)).toEqual([
            { tableId: "t2", field: "region", recordIds: ["west"] },
            { tableId: "t1", field: "owner", recordIds: ["anna"] },
        ]);
    });

    it("removes the table's rule when no record is left", () => {
        expect(setTableRule(rules, "t1", "client", [])).toEqual([
            { table_id: "t2", field_name: "region", record_id: "west" },
        ]);
    });
});
