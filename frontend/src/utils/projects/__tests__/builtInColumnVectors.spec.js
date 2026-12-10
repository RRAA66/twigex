// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { dateText } from "../expressionParser";
import { evaluateFormulaForRow } from "../formulas";
// The server stores the same formulas from the row as the database holds it,
// in app/workspace_apps_formulas_test.go, so a filter finds what the grid shows.
import vectors from "../../../../../app/testdata/built_in_column_vectors.json";

const shown = (value) => (value instanceof Date ? dateText(value) : String(value));

describe("calculations over a row's built-in columns, shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const headers = Object.keys(vector.row).map((name) => ({ header_name: name }));

            expect(
                shown(evaluateFormulaForRow({ formula: vector.formula }, vector.row, headers)),
            ).toBe(vector.want);
        });
    }
});
