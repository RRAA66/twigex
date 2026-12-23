// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppFillSection from "@/components/Projects/AppBuilder/AppFillSection.vue";
import AppRepeatingSection from "@/components/Projects/AppBuilder/AppRepeatingSection.vue";
import AppRepeatingTable from "@/components/Projects/AppBuilder/AppRepeatingTable.vue";

const lines = {
    id: "lines",
    name: "Items",
    section_type: "repeating",
    display_mode: "table",
    fields: [{ header_name: "item", label: "Item", field_type: "text", visible: true }],
};

function stubScreen(narrow) {
    const query = { matches: narrow, listeners: [] };

    query.addEventListener = (_, fn) => query.listeners.push(fn);
    query.removeEventListener = vi.fn();
    vi.stubGlobal("matchMedia", () => query);

    return query;
}

function mountSection() {
    return mount(AppFillSection, {
        props: { section: lines, rows: [{ item: "Pen" }], accentColor: "#123456" },
    });
}

describe("AppFillSection", () => {
    beforeEach(() => setActivePinia(createPinia()));
    afterEach(() => vi.unstubAllGlobals());

    it("draws a table section as a table on a wide screen", () => {
        stubScreen(false);
        const w = mountSection();

        expect(w.findComponent(AppRepeatingTable).exists()).toBe(true);
        w.unmount();
    });

    it("stacks a table section's rows on a phone, and follows the screen when it turns", async () => {
        const query = stubScreen(true);
        const w = mountSection();

        await w.vm.$nextTick();
        expect(w.findComponent(AppRepeatingSection).exists()).toBe(true);
        expect(w.findComponent(AppRepeatingTable).exists()).toBe(false);

        query.listeners.forEach((fn) => fn({ matches: false }));
        await w.vm.$nextTick();

        expect(w.findComponent(AppRepeatingTable).exists()).toBe(true);
        w.unmount();
        expect(query.removeEventListener).toHaveBeenCalled();
    });
});
