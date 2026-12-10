// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { columnTotal } from "../formulas";
// The server totals the same columns in app/workspace_grid_footer_test.go.
import vectors from "../../../../../app/testdata/footer_text_vectors.json";

const headers = [
    { name: "label", header_type: "TEXT", header_usage: "text" },
    { name: "qty", header_type: "DECIMAL", header_usage: "decimal" },
];

describe("footer of a calculation, vectors shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const header = {
                name: "calc",
                header_usage: "calculations",
                formula: vector.formula ?? { type: "expression", source: vector.source },
            };
            const got = columnTotal(header, vector.rows, [...headers, header]);

            if (typeof vector.total === "number") expect(got).toBeCloseTo(vector.total, 6);
            else expect(got).toBe("");
        });
    }
});
