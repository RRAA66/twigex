// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import GridHeaderRow from "@/components/Projects/Grid/GridHeaderRow.vue";

vi.mock("@/services/workspaceService", () => ({ default: {} }));

async function mountHeaders(props) {
    const pinia = createPinia();

    setActivePinia(pinia);

    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div/>" } }],
    });

    await router.push("/p/w1/t1");
    await router.isReady();

    return mount(GridHeaderRow, {
        props: {
            headers: [
                { name: "name", visible: true },
                { name: "due_date", display_name: "Due date", visible: true },
                { name: "amount", display_name: "Amount", visible: true },
            ],
            columnWidths: [200, 120, 120],
            isDataLoaded: true,
            ...props,
        },
        global: { plugins: [pinia, router] },
    });
}

const readOnlyMarks = (wrapper) =>
    wrapper.findAll("[data-column-index]").map((col) => col.find("[data-read-only]").exists());

describe("GridHeaderRow", () => {
    it("marks the columns the user's role may only read", async () => {
        const wrapper = await mountHeaders({ readOnlyFields: new Set(["due_date"]) });

        expect(readOnlyMarks(wrapper)).toEqual([false, true, false]);
        expect(wrapper.find("[data-read-only]").attributes("aria-label")).toBe(
            "Read-only for your role",
        );
    });

    it("marks nothing when every field may be edited", async () => {
        const wrapper = await mountHeaders({});

        expect(readOnlyMarks(wrapper)).toEqual([false, false, false]);
    });
});
