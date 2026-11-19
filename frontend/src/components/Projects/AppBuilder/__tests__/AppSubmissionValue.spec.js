// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppSubmissionValue from "@/components/Projects/AppBuilder/AppSubmissionValue.vue";

const link = { header_name: "client", field_type: "link", linked_id: "rel-client" };

function mountValue(value) {
    setActivePinia(createPinia());

    return mount(AppSubmissionValue, { props: { header: link, value } });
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
});
