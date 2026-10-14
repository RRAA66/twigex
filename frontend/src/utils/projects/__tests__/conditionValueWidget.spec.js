// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { conditionValueWidgetKind } from "../conditionValueWidget";

describe("conditionValueWidgetKind", () => {
    it("hides the value input for is_empty/is_not_empty regardless of field type", () => {
        expect(conditionValueWidgetKind("status", "is_empty")).toBe("none");
        expect(conditionValueWidgetKind("date", "is_not_empty")).toBe("none");
    });

    it("falls back to plain text for contains, even on a picker-backed type", () => {
        expect(conditionValueWidgetKind("status", "contains")).toBe("text");
        expect(conditionValueWidgetKind("link", "contains", "", "t-order")).toBe("text");
    });

    it("maps the built-in status column to the status widget", () => {
        expect(conditionValueWidgetKind("status", "equals")).toBe("status");
    });

    it("maps any field with a resolvable linked table to the linked-record widget, regardless of its field_type string", () => {
        expect(conditionValueWidgetKind("single select", "equals", "", "t-order")).toBe("linked");
        expect(conditionValueWidgetKind("link", "equals", "link-tbl-1", "")).toBe("linked");
        expect(conditionValueWidgetKind("master link", "not_equals", "", "t-vendor")).toBe(
            "linked",
        );
    });

    // A real field seen in demo data: field_type comes back empty even though
    // linked_id/parent_table_id are populated — Grid's own Filter panel keys
    // off the relationship ids, not the type string, so this must too.
    it("maps a field with an empty field_type but a real linked table to the linked-record widget", () => {
        expect(conditionValueWidgetKind("", "equals", "", "t-clients")).toBe("linked");
    });

    it("does not treat a field with no resolvable linked table as linked, even if its type string suggests one", () => {
        expect(conditionValueWidgetKind("link", "equals", "", "")).toBe("text");
    });

    it("maps date field types to the date widget", () => {
        expect(conditionValueWidgetKind("date", "equals")).toBe("date");
        expect(conditionValueWidgetKind("default_date", "not_equals")).toBe("date");
    });

    it("maps assignee field types to the assignee widget", () => {
        expect(conditionValueWidgetKind("assignee", "equals")).toBe("assignee");
        expect(conditionValueWidgetKind("default_assignee", "not_equals")).toBe("assignee");
    });

    it("maps bool/checkbox field types to the checkbox widget", () => {
        expect(conditionValueWidgetKind("bool", "equals")).toBe("checkbox");
        expect(conditionValueWidgetKind("checkbox", "not_equals")).toBe("checkbox");
    });

    it("falls back to plain text for everything else", () => {
        expect(conditionValueWidgetKind("text", "equals")).toBe("text");
        expect(conditionValueWidgetKind("number", "equals")).toBe("text");
        expect(conditionValueWidgetKind(undefined, "equals")).toBe("text");
    });
});
