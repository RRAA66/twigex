// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { setFieldDay } from "../setFields";
// The server stores the same days, in app/workspace_documents_test.go.
import vectors from "../../../../../app/testdata/set_field_vectors.json";

describe("set-field vectors shared with the server", () => {
    for (const vector of vectors) {
        it(vector.name, () => {
            const headers = ["invoice_date", "payment_days"].map((name) => ({ name }));
            const formula = { type: "expression", source: vector.source };

            expect(setFieldDay(formula, vector.fields, headers)).toBe(vector.want);
        });
    }
});
