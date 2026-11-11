// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { visibilityRuleFromApi, visibilityRuleToApi } from "../useAppBuilder";

// visibility_rule's nested keys must be explicitly converted between the
// builder's camelCase and the backend's snake_case JSON tags — see
// visibilityRuleFromApi/visibilityRuleToApi in useAppBuilder.js.
describe("visibilityRuleToApi", () => {
    it("converts the legacy single-condition shape to snake_case", () => {
        const rule = { triggerField: "status", operator: "equals", value: "approved" };

        expect(visibilityRuleToApi(rule)).toEqual({
            trigger_field: "status",
            operator: "equals",
            value: "approved",
        });
    });

    it("converts a multi-condition shape to snake_case", () => {
        const rule = {
            combinator: "or",
            conditions: [
                { triggerField: "status", operator: "equals", value: "approved" },
                { triggerField: "status", operator: "equals", value: "rejected" },
            ],
        };

        expect(visibilityRuleToApi(rule)).toEqual({
            combinator: "or",
            conditions: [
                { trigger_field: "status", operator: "equals", value: "approved" },
                { trigger_field: "status", operator: "equals", value: "rejected" },
            ],
        });
    });

    it("returns null for a null rule", () => {
        expect(visibilityRuleToApi(null)).toBe(null);
    });
});

describe("visibilityRuleFromApi", () => {
    it("converts the legacy single-condition shape to camelCase", () => {
        const rule = { trigger_field: "status", operator: "equals", value: "approved" };

        expect(visibilityRuleFromApi(rule)).toEqual({
            triggerField: "status",
            operator: "equals",
            value: "approved",
        });
    });

    it("converts a multi-condition shape to camelCase", () => {
        const rule = {
            combinator: "and",
            conditions: [
                { trigger_field: "status", operator: "equals", value: "approved" },
                { trigger_field: "amount", operator: "is_not_empty" },
            ],
        };

        expect(visibilityRuleFromApi(rule)).toEqual({
            combinator: "and",
            conditions: [
                { triggerField: "status", operator: "equals", value: "approved" },
                { triggerField: "amount", operator: "is_not_empty", value: "" },
            ],
        });
    });

    it("returns null for a null rule", () => {
        expect(visibilityRuleFromApi(null)).toBe(null);
    });

    it("round-trips through both converters unchanged", () => {
        const builderShape = { triggerField: "status", operator: "equals", value: "approved" };

        expect(visibilityRuleFromApi(visibilityRuleToApi(builderShape))).toEqual(builderShape);
    });
});
