// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppSubmissionValue from "@/components/Projects/AppBuilder/AppSubmissionValue.vue";

const link = { header_name: "client", field_type: "link", linked_id: "rel-client" };

function mountValue(value, header = link) {
    setActivePinia(createPinia());

    return mount(AppSubmissionValue, { props: { header, value } });
}

describe("AppSubmissionValue", () => {
    it("shows a linked record the viewer may not see as restricted, without opening it", async () => {
        const w = mountValue([{ id: "c2", name: "", restricted: true }]);

        expect(w.text()).toContain("Restricted task");
        expect(w.text()).not.toContain("[object Object]");
        expect(w.find("button").exists()).toBe(false);
    });

    it("opens a linked record the viewer may see", async () => {
        const w = mountValue([{ id: "c1", name: "Acme" }]);

        await w.find("button").trigger("click");

        expect(w.text()).toContain("Acme");
        expect(w.emitted("openLinked")).toHaveLength(1);
    });

    it("names each file sent, and opens it", async () => {
        setActivePinia(createPinia());

        const files = [{ id: "f1", name: "contract.pdf" }];
        const w = mount(AppSubmissionValue, {
            props: { header: { header_name: "doc", field_type: "file" }, value: files },
        });

        expect(w.text()).toContain("contract.pdf");

        await w.find("button").trigger("click");

        expect(w.emitted("openFile")[0]).toEqual([files[0], files]);
    });

    it("shows each value as its field gives it: whole numbers whole, text and errors as they are", () => {
        const field = (field_type) => ({ header_name: "f", field_type });

        expect(mountValue("7", field("number")).text()).toBe("7");
        expect(mountValue("2.5", field("decimal")).text()).toBe("2.50");
        expect(mountValue("8.04", field("calculations")).text()).toBe("8.04");
        expect(mountValue("n1 / Urgent", field("calculations")).text()).toBe("n1 / Urgent");
        expect(mountValue("TRUE", field("calculations")).text()).toBe("TRUE");
        expect(mountValue("#DIV/0!", field("calculations")).text()).toBe("#DIV/0!");
    });

    it("shows a calculation as the grid does: Advanced with two decimals, Simple as before", () => {
        const advanced = {
            header_name: "line_total",
            field_type: "calculations",
            formula: { type: "expression", source: "[qty] * [price]" },
        };
        const simple = {
            header_name: "total",
            field_type: "calculations",
            formula: { name: "PRODUCT", args: [] },
        };

        expect(mountValue("617.5", advanced).text()).toBe("617.50");
        expect(mountValue("2498", advanced).text()).toBe("2498.00");
        expect(mountValue("2498", simple).text()).toBe("2498");
        expect(mountValue("617.5", simple).text()).toBe("617.5");
        expect(mountValue("617.5", { ...simple, decimals: 2 }).text()).toBe("617.50");
    });

    it.each([
        [0, false],
        ["0", false],
        ["", false],
        [1, true],
        ["1", true],
    ])("shows a checkbox stored as %j as the form submissions do", (value, ticked) => {
        const w = mountValue(value, { header_name: "paid", field_type: "bool" });

        expect(w.find("svg").exists()).toBe(ticked);
        expect(w.text()).toBe(ticked ? "" : "–");
    });

    it("names a master link's table as plain text, and one the viewer may not see as unknown", () => {
        const field = { header_name: "src", field_type: "master link" };
        const shown = mountValue({ id: "t1", name: "Customers" }, field);
        const hidden = mountValue({ id: "t2", name: "", restricted: true }, field);

        expect(shown.text()).toBe("Customers");
        expect(shown.find("button").exists()).toBe(false);
        expect(hidden.text()).toBe("Unknown Table");
        expect(hidden.text()).not.toContain("t2");
    });

    it("shows an option without a colour as an option, not as a record to open", () => {
        const field = {
            header_name: "stage",
            field_type: "single select",
            linked_id: "opt-stage",
            single_select: true,
        };
        const w = mountValue({ id: "o1", name: "Pickup" }, field);

        expect(w.text()).toBe("Pickup");
        expect(w.find("button").exists()).toBe(false);
    });

    it("does not open a single record the viewer may not see", () => {
        const field = { header_name: "owner", field_type: "link", linked_id: "rel-owner" };
        const w = mountValue({ id: "r1", name: "", restricted: true }, field);

        expect(w.text()).toBe("Restricted task");
        expect(w.find("button").exists()).toBe(false);
    });

    it.each(["default_assignee", "user", "assignee"])(
        "names a %s person in full as plain text, and an unknown one as unknown",
        (field_type) => {
            const field = { header_name: "rep", field_type };
            const known = mountValue({ id: "u2", name: "Anna", lastname: "Berzina" }, field);
            const unknown = mountValue("0123456789abcdefghijklmnop", field);

            expect(known.text()).toBe("Anna Berzina");
            expect(known.find("button").exists()).toBe(false);
            expect(unknown.text()).toBe("Unknown user");
        },
    );
});
