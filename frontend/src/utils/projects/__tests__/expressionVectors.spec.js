// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { evaluateExpression, isFormulaError, validateExpression } from "../expressionParser";
// The server works advanced formulas out from the same table, in
// app/workspace_apps_expression_test.go, so a saved total matches the screen.
import vectors from "../../../../../app/testdata/expression_vectors.json";

const pad = (n) => String(n).padStart(2, "0");

function localText(d) {
    const day = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

    if (!d.getHours() && !d.getMinutes() && !d.getSeconds() && !d.getMilliseconds()) return day;

    return `${day} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function run(vector) {
    const fields = vector.fields || {};
    const known = new Set([...Object.keys(fields), ...(vector.unset || [])]);
    const checked = validateExpression(vector.source, (name) => known.has(name.trim()));

    if (!checked.ok) return checked;

    return evaluateExpression(vector.source, (name) => fields[name.trim()]);
}

describe("expression vectors shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const result = run(vector);

            expect(result.ok).toBe(vector.ok);
            if (!vector.ok) return;

            if (vector.want?.date) {
                expect(result.value).toBeInstanceOf(Date);
                expect(localText(result.value)).toBe(vector.want.date);

                return;
            }

            if (vector.want?.error) {
                expect(isFormulaError(result.value)).toBe(true);
                expect(result.value.code).toBe(vector.want.error);

                return;
            }

            if (vector.want?.blank) {
                expect(result.value).toBeNull();

                return;
            }

            expect(result.value).toBe(vector.want);
        });
    }
});
