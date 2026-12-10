// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { evaluateFormulaForRow } from "../formulas";
// The server stores the same formulas from the rollup it works out, in
// app/workspace_row_formulas_test.go, so a filter finds what the grid shows.
import vectors from "../../../../../app/testdata/rollup_calc_vectors.json";

describe("calculations over a rollup, shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const row = { ...vector.row, total: vector.shown };
            const headers = Object.keys(row).map((name) => ({ header_name: name }));

            expect(String(evaluateFormulaForRow({ formula: vector.formula }, row, headers))).toBe(
                vector.want,
            );
        });
    }
});
