// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { appFieldType, formatAutoNumberPreview } from "../appSectionSync";

describe("formatAutoNumberPreview", () => {
    it("pads the preview number to the configured width", () => {
        expect(formatAutoNumberPreview("INV-", 4)).toBe("INV-0001");
    });

    it("defaults padding to 4 and prefix to empty", () => {
        expect(formatAutoNumberPreview("", 0)).toBe("0001");
        expect(formatAutoNumberPreview(undefined, undefined)).toBe("0001");
    });
});

// Each test runs against the builder's camelCase shape and the public API's
// snake_case shape.
const shapes = {
    camelCase: {
        fieldType: (t) => ({ fieldType: t }),
        linkedId: (id) => ({ linkedId: id }),
        singleSelect: (v) => ({ singleSelect: v }),
    },
    snake_case: {
        fieldType: (t) => ({ field_type: t }),
        linkedId: (id) => ({ linked_id: id }),
        singleSelect: (v) => ({ single_select: v }),
    },
};

for (const [shapeName, s] of Object.entries(shapes)) {
    describe(`appSectionSync — ${shapeName} shape`, () => {
        it("appFieldType reads a field as the form's inputs do", () => {
            expect(appFieldType({ ...s.fieldType("calculations") })).toBe("calculated");
            expect(appFieldType({ ...s.fieldType("default_date") })).toBe("date");
            expect(appFieldType({ ...s.fieldType("checkbox") })).toBe("checkbox");
            expect(appFieldType({ ...s.fieldType("master link") })).toBe("master-link");
            expect(
                appFieldType({
                    ...s.fieldType("single select"),
                    ...s.linkedId("t1"),
                    ...s.singleSelect(true),
                }),
            ).toBe("single-select");
            expect(appFieldType({ ...s.fieldType("single select") })).toBe("text");
            expect(appFieldType({ ...s.linkedId("t1") })).toBe("link");
            expect(
                appFieldType({
                    ...s.fieldType("link"),
                    ...s.linkedId("t1"),
                    ...s.singleSelect(true),
                }),
            ).toBe("single-select");
            expect(appFieldType({})).toBe("text");
        });
    });
}
