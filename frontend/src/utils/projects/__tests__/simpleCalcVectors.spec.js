// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { dateText } from "../expressionParser";
import { evaluateFormulaForRow } from "../formulas";
// The server works the same formulas out in
// app/workspace_apps_formulas_test.go, so the browser and the server agree.
import vectors from "../../../../../app/testdata/simple_calc_vectors.json";

const shown = (value) => (value instanceof Date ? dateText(value) : String(value));

describe("simple calculation vectors shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const header = { formula: vector.formula };

            expect(shown(evaluateFormulaForRow(header, vector.row))).toBe(vector.want);
        });
    }
});
