// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { toActivityRow } from "../taskComment";

const people = {
    anna: { name: "Anna", lastname: "Ozola" },
    bob: { name: "Bob", lastname: "Berg" },
};
const deps = { getUser: (id) => people[id], translate: (key) => `<${key.split(".").pop()}>` };
const entry = (fields) => ({ id: "e1", user_id: "anna", created_at: 1700000000, ...fields });

describe("toActivityRow", () => {
    it("shows a comment as its author's text", () => {
        const row = toActivityRow(entry({ activity_type: "Comment", content: "Looks good" }), deps);

        expect(row).toMatchObject({
            type: "commented",
            userId: "anna",
            person: { name: "Anna Ozola" },
            comment: "Looks good",
        });
    });

    it("says what was done, by whom", () => {
        expect(toActivityRow(entry({ activity_type: "task_created" }), deps)).toMatchObject({
            userId: "anna",
            person: { name: "Anna Ozola" },
            comment: "<created_the_task>",
        });
    });

    it("lists an amendment on the copy and on the document it came from", () => {
        expect(
            toActivityRow(entry({ activity_type: "document_amended", document: "INV-1" }), deps),
        ).toMatchObject({ comment: "<amended_the_document>" });
        expect(
            toActivityRow(
                entry({ activity_type: "document_amended_into", document: "INV-1-1" }),
                deps,
            ),
        ).toMatchObject({ comment: "<amended_into>" });
    });

    it("names who a task was assigned to, and who assigned it", () => {
        const row = toActivityRow(
            entry({ activity_type: "task_assigned", affected_user: "bob" }),
            deps,
        );

        expect(row).toMatchObject({
            userId: "anna",
            person: { name: "Anna Ozola" },
            comment: "<assigned_the_task_to> Bob Berg.",
        });
    });

    it("shows an invitation as the invited person's", () => {
        const row = toActivityRow(
            entry({ activity_type: "project_invite", affected_user: "bob" }),
            deps,
        );

        expect(row).toMatchObject({
            userId: "bob",
            person: { name: "Bob Berg" },
            comment: "<was_invited_to_the_project>",
        });
    });

    it("keeps the text of an activity it does not know, and names an unknown user", () => {
        const row = toActivityRow(
            entry({ activity_type: "something_new", user_id: "gone", content: "did a thing" }),
            deps,
        );

        expect(row).toMatchObject({ person: { name: "Unknown User" }, comment: "did a thing" });
    });

    it("tells a document's change with old and new values and its lines", () => {
        const row = toActivityRow(
            entry({
                activity_type: "task_changed",
                changes: {
                    fields: [
                        { field: "c1", name: "Qty", old: "10", new: "20" },
                        { field: "c2", old: null, new: "Paid" },
                    ],
                    lines_added: ["Fresh apples"],
                    lines_removed: ["Oak board", "Nails"],
                },
            }),
            deps,
        );

        expect(row.comment).toBe(
            "<changed> Qty: 10 → 20; c2: — → Paid; <added_lines> Fresh apples; <removed_lines> Oak board, Nails.",
        );
    });

    it("tells lines added alone without the word for changed fields", () => {
        const row = toActivityRow(
            entry({ activity_type: "task_changed", changes: { lines_added: ["Pears"] } }),
            deps,
        );

        expect(row.comment).toBe("<added_lines> Pears.");
    });

    it("says a document was submitted or cancelled", () => {
        expect(toActivityRow(entry({ activity_type: "document_submitted" }), deps).comment).toBe(
            "<submitted_the_document>",
        );
        expect(toActivityRow(entry({ activity_type: "document_cancelled" }), deps).comment).toBe(
            "<cancelled_the_document>",
        );
    });

    it("dates an entry from its seconds", () => {
        expect(toActivityRow(entry({ activity_type: "task_deleted" }), deps).dateTime).toBe(
            "2023-11-14T22:13:20.000Z",
        );
    });
});
