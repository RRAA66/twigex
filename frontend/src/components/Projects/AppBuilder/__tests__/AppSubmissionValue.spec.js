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
});
