// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import {
    fixedLineParent,
    keepServedColumns,
    parseViewSort,
    pickView,
    readOnlyFieldNames,
    readOnlyReason,
    rowLockHint,
    rowLocksField,
    tableDisplayName,
    tableDisplayNames,
    viewFilterState,
    viewHeaders,
    withReadOnly,
} from "../gridView";

const table = {
    headers: [
        { name: "name", display_name: "Name" },
        { name: "c1", display_name: "Budget" },
        { name: "c2", display_name: "Owner" },
    ],
    options: [{ id: "v1" }, { id: "v2" }],
    views: [{ id: "v3" }],
};

describe("pickView", () => {
    it("finds the view named among the table's views", () => {
        expect(pickView(table, "v2").id).toBe("v2");
        expect(pickView(table, "v3").id).toBe("v3");
    });

    it("falls back to the table's first view", () => {
        expect(pickView(table, "gone").id).toBe("v1");
        expect(pickView({}, "v1")).toBeNull();
    });
});

describe("viewHeaders", () => {
    it("names, shows and sizes the fields as the view saved them", () => {
        const order = [
            { name: "c1", display_name: "Cost", visible: false, width: "220" },
            { name: "name", visible: false },
        ];
        const { headers, widths } = viewHeaders(table, { order: JSON.stringify(order) });

        expect(headers.map((h) => [h.name, h.display_name, h.visible])).toEqual([
            ["name", "Name", true],
            ["c1", "Cost", false],
            ["c2", "Owner", true],
        ]);
        expect(widths).toEqual([150, 220, 150]);
    });

    it("puts the fields in the view's saved order", () => {
        const order = [{ name: "headerOrder", value: ["c2", "name", "gone", "c1"] }];
        const { headers } = viewHeaders(table, { order: JSON.stringify(order) });

        expect(headers.map((h) => h.name)).toEqual(["name", "c2", "c1"]);
    });

    it("keeps id and then name first however the saved order has them", () => {
        const withId = { headers: [{ name: "id" }, ...table.headers] };
        const order = [{ name: "headerOrder", value: ["name", "c2", "id", "c1"] }];
        const { headers, widths } = viewHeaders(withId, { order: JSON.stringify(order) });

        expect(headers.map((h) => h.name)).toEqual(["id", "name", "c2", "c1"]);
        expect(widths).toHaveLength(4);
    });

    it("shows the name, first, when the saved order leaves it out", () => {
        const withId = { headers: [{ name: "id" }, ...table.headers] };
        const order = [{ name: "headerOrder", value: ["c2", "id", "c1"] }];
        const { headers, widths } = viewHeaders(withId, { order: JSON.stringify(order) });

        expect(headers.map((h) => h.name)).toEqual(["id", "name", "c2", "c1"]);
        expect(headers[1].visible).toBe(true);
        expect(widths).toHaveLength(4);
    });

    it("keeps the headers as they are when the table sent none", () => {
        expect(viewHeaders({}, null)).toEqual({ headers: null, widths: [] });
    });
});

describe("keepServedColumns", () => {
    it("drops a column the server left out of the page, with its width", () => {
        const kept = keepServedColumns(
            table.headers,
            [100, 200, 300],
            [{ name: "name" }, { name: "c2" }],
        );

        expect(kept.headers.map((h) => h.name)).toEqual(["name", "c2"]);
        expect(kept.widths).toEqual([100, 300]);
    });

    it("keeps every column when the page names no headers", () => {
        const kept = keepServedColumns(table.headers, [100, 200, 300], undefined);

        expect(kept.headers).toBe(table.headers);
        expect(kept.widths).toEqual([100, 200, 300]);
    });
});

describe("readOnlyFieldNames", () => {
    it("names the fields the server marks read-only", () => {
        const names = readOnlyFieldNames([
            { name: "name" },
            { name: "cost", read_only: true },
            { name: "notes", read_only: false },
        ]);

        expect([...names]).toEqual(["cost"]);
    });

    it("names none when the page names no headers", () => {
        expect(readOnlyFieldNames(undefined).size).toBe(0);
    });
});

describe("withReadOnly", () => {
    it("marks the named fields read-only and leaves the headers given unchanged", () => {
        const headers = [{ name: "name" }, { name: "email" }];

        const marked = withReadOnly(headers, new Set(["email"]));

        expect(marked.map((h) => !!h.read_only)).toEqual([false, true]);
        expect(headers[1].read_only).toBeUndefined();
    });
});

describe("tableDisplayNames", () => {
    it("uses a table's display name when it has one", () => {
        const names = tableDisplayNames([
            { id: "t1", name: "t1abc", display_name: { Valid: true, String: "Tasks" } },
            { id: "t2", name: "Bugs", display_name: { Valid: true, String: "  " } },
            { id: "t3", name: "Ideas" },
        ]);

        expect(names).toEqual({ t1: "Tasks", t2: "Bugs", t3: "Ideas" });
    });
});

describe("tableDisplayName", () => {
    it("is the display name, or the name when the display name is empty", () => {
        expect(
            tableDisplayName({ name: "t1abc", display_name: { Valid: true, String: "Tasks" } }),
        ).toBe("Tasks");
        expect(
            tableDisplayName({ name: "Bugs", display_name: { Valid: true, String: "  " } }),
        ).toBe("Bugs");
        expect(tableDisplayName({ name: "Old", display_name: { Valid: false, String: "X" } })).toBe(
            "Old",
        );
        expect(tableDisplayName({ name: "Ideas" })).toBe("Ideas");
    });
});

describe("viewFilterState", () => {
    const flat = [{ field: "status", value: "open" }];

    it("is empty for a view without a filter", () => {
        expect(viewFilterState([], [], [])).toBeNull();
    });

    it("opens with the active saved filter that matches the view's", () => {
        const saved = { is_active: true, filters: { groups: [], flatFilters: flat } };
        const state = viewFilterState([saved], [], flat);

        expect(state.filter).toBe(saved);
        expect(state.built).toBeNull();
    });

    it("otherwise builds the view's own filter with options for every row", () => {
        const state = viewFilterState([], [{ filters: [{ field: "x" }] }], flat);

        expect(state.built.flatFilters[0].linkedOptions).toEqual([]);
        expect(state.built.groups[0].filters[0].linkedOptions).toEqual([]);
        expect(state.filter.filters).toBe(state.built);
    });
});

describe("parseViewSort", () => {
    it("reads a sort saved as text or as a list", () => {
        const sort = [{ field: "name", direction: "asc" }];

        expect(parseViewSort(JSON.stringify(sort))).toEqual(sort);
        expect(parseViewSort(sort)).toEqual(sort);
    });

    it("reads nothing from a missing or broken sort", () => {
        expect(parseViewSort(undefined)).toEqual([]);
        expect(parseViewSort("{broken")).toEqual([]);
        expect(parseViewSort('{"field":"name"}')).toEqual([]);
    });
});

describe("readOnlyReason", () => {
    const headers = [
        { name: "c9", display_name: "Customer" },
        { name: "city", read_only: true, filled_by: "fetch", filled_from: "c9" },
        { name: "number", read_only: true, filled_by: "numbering" },
        { name: "total", read_only: true, filled_by: "calculated" },
        { name: "cost", read_only: true },
    ];

    it("names the rule that fills a field in", () => {
        expect(readOnlyReason(headers[1], headers)).toEqual([
            "projects.grid_view.filled_by_fetch",
            { field: "Customer" },
        ]);
        expect(readOnlyReason(headers[2], headers)).toEqual([
            "projects.grid_view.filled_by_numbering",
            {},
        ]);
        expect(readOnlyReason(headers[3], headers)).toEqual([
            "projects.grid_view.filled_by_calculated",
            {},
        ]);
    });

    it("names the role for a field no rule fills in", () => {
        expect(readOnlyReason(headers[4], headers)).toEqual([
            "projects.grid_view.read_only_field",
            {},
        ]);
    });
});

describe("fixedLineParent", () => {
    const link = { name: "invoice", lines_parent: true };

    it("fixes the document link of a line that has one", () => {
        expect(fixedLineParent(link, [{ id: "i1", name: "INV-1" }])).toBe(true);
        expect(fixedLineParent(link, "i1")).toBe(true);
    });

    it("leaves it open on a line without one and on any other link", () => {
        expect(fixedLineParent(link, [])).toBe(false);
        expect(fixedLineParent(link, "")).toBe(false);
        expect(fixedLineParent(link, null)).toBe(false);
        expect(fixedLineParent({ name: "product" }, "p1")).toBe(false);
    });
});

describe("rowLocksField", () => {
    it("locks a field the row's rules lock, and every field of a closed document", () => {
        expect(rowLocksField({ locked_fields: ["total"] }, "total")).toBe(true);
        expect(rowLocksField({ locked_fields: ["total"] }, "notes")).toBe(false);
        expect(rowLocksField({ locked_fields: [], document_state: "submitted" }, "notes")).toBe(
            true,
        );
        expect(rowLocksField({ document_state: "cancelled" }, "notes")).toBe(true);
        expect(rowLocksField(null, "notes")).toBe(false);
    });

    it("gives a closed document's reason before a locked field's", () => {
        expect(rowLockHint({ document_state: "submitted", locked_fields: ["notes"] })).toBe(
            "projects.grid_view.document_closed",
        );
        expect(rowLockHint({ locked_fields: ["notes"] })).toBe(
            "projects.grid_view.locked_field_hint",
        );
    });
});
