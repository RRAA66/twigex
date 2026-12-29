// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppSubmissionDetail from "@/components/Projects/AppBuilder/AppSubmissionDetail.vue";

function section(type) {
    return {
        section_id: `s-${type}`,
        section_name: "Invoices",
        section_type: type,
        headers: [
            { header_name: "c_notes", label: "", display_name: "Notes", visible: true },
            {
                header_name: "c_ship",
                label: "Ship to",
                display_name: "Ship address",
                visible: true,
            },
        ],
        tasks: [{ id: "r1", c_notes: "hello", c_ship: "Riga" }],
    };
}

describe("AppSubmissionDetail", () => {
    it.each(["form", "repeating"])(
        "names a %s field without a label after its table field",
        (type) => {
            setActivePinia(createPinia());

            const w = mount(AppSubmissionDetail, {
                props: { detail: { sections: [section(type)] }, columnTotals: () => null },
            });

            expect(w.text()).toContain("Notes");
            expect(w.text()).toContain("Ship to");
            expect(w.text()).not.toContain("c_notes");
        },
    );
});
