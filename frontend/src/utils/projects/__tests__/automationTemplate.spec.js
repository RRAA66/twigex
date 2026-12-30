// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { templateForEditor, templateForSave } from "../automationTemplate.js";

const headers = [
    { name: "name", display_name: "Name" },
    { name: "f_8a1", display_name: "Priority" },
];

describe("automation templates", () => {
    it("shows stored fields by their names", () => {
        expect(templateForEditor("New {{f:name}} ({{f:f_8a1}}) {{link}}", headers)).toBe(
            "New {{Name}} ({{Priority}}) {{link}}",
        );
    });

    it("stores named fields by id and keeps the rest", () => {
        expect(templateForSave("New {{ Name }} ({{Priority}}) {{link}} {{Unknown}}", headers)).toBe(
            "New {{f:name}} ({{f:f_8a1}}) {{link}} {{Unknown}}",
        );
    });

    it("names a field without a display name by its name", () => {
        const plain = [{ name: "Status" }, { name: "c2", display_name: "" }];

        expect(templateForEditor("{{f:Status}} {{f:c2}}", plain)).toBe("{{Status}} {{c2}}");
        expect(templateForSave("{{Status}} {{c2}}", plain)).toBe("{{f:Status}} {{f:c2}}");
    });

    it("keeps a field that is gone as it was stored", () => {
        expect(templateForEditor("{{f:gone}}", headers)).toBe("{{f:gone}}");
    });

    it("names a field that is gone when told how", () => {
        expect(templateForEditor("{{f:gone}} {{f:name}}", headers, "Deleted field")).toBe(
            "{{Deleted field}} {{Name}}",
        );
    });
});
