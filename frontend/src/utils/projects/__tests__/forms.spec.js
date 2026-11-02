// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { isFieldVisible } from "../forms";

describe("isFieldVisible", () => {
    it("is always true for a field with no rule", () => {
        expect(isFieldVisible({ header_name: "notes" }, {})).toBe(true);
    });

    it("evaluates equals/not_equals/contains/is_empty/is_not_empty", () => {
        const field = (rule) => ({ header_name: "x", visibility_rule: rule });

        const equalsRule = { trigger_field: "status", operator: "equals", value: "rejected" };

        expect(isFieldVisible(field(equalsRule), { status: "rejected" })).toBe(true);
        expect(isFieldVisible(field(equalsRule), { status: "approved" })).toBe(false);

        const notEqualsRule = {
            trigger_field: "status",
            operator: "not_equals",
            value: "rejected",
        };

        expect(isFieldVisible(field(notEqualsRule), { status: "approved" })).toBe(true);
        expect(isFieldVisible(field(notEqualsRule), { status: "rejected" })).toBe(false);

        const containsRule = { trigger_field: "notes", operator: "contains", value: "urgent" };

        expect(isFieldVisible(field(containsRule), { notes: "this is urgent" })).toBe(true);
        expect(isFieldVisible(field(containsRule), { notes: "routine" })).toBe(false);

        const isEmptyRule = { trigger_field: "notes", operator: "is_empty" };

        expect(isFieldVisible(field(isEmptyRule), {})).toBe(true);
        expect(isFieldVisible(field(isEmptyRule), { notes: "x" })).toBe(false);

        const isNotEmptyRule = { trigger_field: "notes", operator: "is_not_empty" };

        expect(isFieldVisible(field(isNotEmptyRule), { notes: "x" })).toBe(true);
        expect(isFieldVisible(field(isNotEmptyRule), {})).toBe(false);
    });

    it("unwraps a linked field's {id, name} row value before comparing", () => {
        const field = (rule) => ({ header_name: "notes", visibility_rule: rule });
        const equalsRule = { trigger_field: "client", operator: "equals", value: "client-1" };

        expect(
            isFieldVisible(field(equalsRule), {
                client: { id: "client-1", name: "Nordic Retail" },
            }),
        ).toBe(true);
        expect(
            isFieldVisible(field(equalsRule), { client: { id: "client-2", name: "Acme Corp" } }),
        ).toBe(false);
    });
});
