// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { evaluateFormulaForRow } from "../formulas";
// The server reads a select field in an Advanced formula from the same table,
// in app/workspace_apps_formulas_test.go: by the option's name.
import vectors from "../../../../../app/testdata/select_vectors.json";

describe("select field vectors shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const options = vector.options || {};
            const headers = Object.keys(vector.fields).map((name) => ({
                name,
                single_select: name in options,
            }));
            // A grid row holds a select field's option, not its id.
            const row = Object.fromEntries(
                Object.entries(vector.fields).map(([name, value]) => [
                    name,
                    name in options ? { id: value, name: options[name][value] } : value,
                ]),
            );
            const header = { formula: { type: "expression", source: vector.source } };

            expect(String(evaluateFormulaForRow(header, row, headers))).toBe(vector.want);
        });
    }
});
