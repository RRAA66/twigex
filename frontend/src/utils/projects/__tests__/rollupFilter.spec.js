// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { rollupCompareOperators } from "../rollupFilter";

const rollup = (op) => ({ formula: { type: "rollup", args: [{ type: "op", value: op }] } });

describe("rollupCompareOperators", () => {
    it("offers the number compares for a rollup or lookup", () => {
        for (const op of ["SUM", "COUNT", "MAX", "LOOKUP"]) {
            expect(rollupCompareOperators(rollup(op)).map((o) => o.value)).toEqual([
                "=",
                "!=",
                ">",
                ">=",
                "<",
                "<=",
            ]);
        }
    });

    it("offers none for joined text or a column that is not a rollup", () => {
        expect(rollupCompareOperators(rollup("JOIN"))).toEqual([]);
        expect(rollupCompareOperators({ formula: { type: "expression" } })).toEqual([]);
        expect(rollupCompareOperators({ name: "status" })).toEqual([]);
        expect(rollupCompareOperators(undefined)).toEqual([]);
    });
});
