// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { filterKind, isDayOperator, operatorsFor } from "../filterOperators";

describe("filterKind", () => {
    it.each([
        [{ header_type: "TEXT", header_usage: "text" }, "text"],
        [{ header_type: "VARCHAR", header_usage: "text" }, "text"],
        [{ header_type: "DECIMAL", header_usage: "decimal" }, "number"],
        [{ header_type: "BIGINT", header_usage: "number" }, "number"],
        [{ header_type: "BIGINT", header_usage: "default_date" }, "other"],
        [{ header_type: "DATE", header_usage: "default_date" }, "date"],
        [{ header_type: "TEXT", header_usage: "calculations" }, "calculated"],
        [{ header_type: "TEXT", header_usage: "calculations", rollup_result: "date" }, "date"],
        [{ header_type: "TEXT", header_usage: "calculations", rollup_result: "text" }, "text"],
        [
            { header_type: "TEXT", header_usage: "calculations", rollup_result: "number" },
            "calculated",
        ],
        [{ header_type: "TEXT", header_usage: "link", linked_id: "t1" }, "other"],
        [{ header_type: "TEXT", header_usage: "status" }, "other"],
        [{ header_type: "TINYINT", header_usage: "bool" }, "other"],
    ])("reads %j as %s", (header, kind) => {
        expect(filterKind(header)).toBe(kind);
    });
});

describe("operatorsFor", () => {
    it("keeps the old four for every kind", () => {
        for (const kind of ["text", "number", "date", "calculated", "other"]) {
            expect(operatorsFor(kind)).toEqual(
                expect.arrayContaining(["is", "is_not", "is_set", "is_not_set"]),
            );
        }
    });

    it("gives each kind its own", () => {
        expect(operatorsFor("text")).toContain("contains");
        expect(operatorsFor("text")).not.toContain("greater_than");
        expect(operatorsFor("number")).toContain("between");
        expect(operatorsFor("number")).not.toContain("contains");
        expect(operatorsFor("date")).toContain("on_or_after");
        expect(operatorsFor("calculated")).toEqual(
            expect.arrayContaining(["contains", "greater_than", "between"]),
        );
        expect(operatorsFor("other")).toHaveLength(4);
    });

    it("tells a day operator from a preset", () => {
        expect(isDayOperator("before", "date")).toBe(true);
        expect(isDayOperator("is", "date")).toBe(false);
        expect(isDayOperator("between", "number")).toBe(false);
    });
});
