// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { reactive } from "vue";
import FilterRow from "@/components/Projects/Filters/FilterRow.vue";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceStore } from "@/store/workspaces";

vi.mock("vue-router", () => ({
    useRoute: () => ({ name: "workspace", params: { id: "ws-1" } }),
}));

vi.mock("@/services/workspaceService", () => ({
    default: { getLinkedRecordsLite: vi.fn() },
}));

const acme = { id: "c1", name: "Acme" };
const zenith = { id: "c2", name: "Zenith" };

function optionNames() {
    return [...document.querySelectorAll(".fr-linked-dropdown .fr-option")].map((o) =>
        o.textContent.trim(),
    );
}

describe("FilterRow linked value", () => {
    let w;

    beforeEach(() => {
        vi.clearAllMocks();
        vi.useFakeTimers();
        setActivePinia(createPinia());
        useWorkspaceStore().setTableHeaders([
            { name: "customer", display_name: "Customer", linked_id: "t-cust" },
        ]);
    });

    afterEach(() => {
        w?.unmount();
        vi.useRealTimers();
    });

    it("lists every row again when reopened after a searched pick", async () => {
        workspaceService.getLinkedRecordsLite.mockImplementation(async (_ws, _t, params) => ({
            data: params.q ? [zenith] : [acme, zenith],
        }));
        const filter = reactive({ field: "customer", operator: "is", value: "" });

        w = mount(FilterRow, { props: { filter }, attachTo: document.body });
        await flushPromises();

        const valueButton = w.findAll("button.fr-select").at(-1);

        await valueButton.trigger("click");
        await flushPromises();

        expect(optionNames()).toEqual(["Acme", "Zenith"]);

        const search = document.querySelector(".fr-linked-dropdown input");

        search.value = "Zen";
        search.dispatchEvent(new Event("input"));
        await flushPromises();
        vi.advanceTimersByTime(250);
        await flushPromises();

        expect(optionNames()).toEqual(["Zenith"]);

        document.querySelector(".fr-linked-dropdown .fr-option").click();
        await flushPromises();

        expect(filter.value).toBe("c2");
        expect(document.querySelector(".fr-linked-dropdown")).toBeNull();

        await valueButton.trigger("click");
        await flushPromises();
        vi.advanceTimersByTime(250);
        await flushPromises();

        expect(document.querySelector(".fr-linked-dropdown input").value).toBe("");
        expect(optionNames()).toEqual(["Acme", "Zenith"]);
    });
});

describe("FilterRow person value", () => {
    const anna = { id: "u1", name: "Anna", lastname: "Berg" };
    const bob = { id: "u2", name: "Bob", lastname: "Agent" };
    const cara = { id: "u3", name: "Cara", lastname: "Dune" };
    let w;

    beforeEach(() => {
        vi.useFakeTimers();
        setActivePinia(createPinia());
        useWorkspaceStore().setTableHeaders([
            { name: "assignee", display_name: "Assignee", header_usage: "default_assignee" },
        ]);
    });

    afterEach(() => {
        w?.unmount();
        vi.useRealTimers();
    });

    async function typeAndPress(text, key, searchUsers) {
        const filter = reactive({ field: "assignee", operator: "is", value: "" });

        w = mount(FilterRow, {
            props: { filter, users: [anna, bob], searchUsers },
            attachTo: document.body,
        });
        await flushPromises();

        const input = w.find("input.fr-select");

        await w.find("button[id^='headlessui-combobox-button']").trigger("click");
        await flushPromises();
        await input.setValue(text);
        await input.trigger("keydown", { key });
        await flushPromises();

        return filter;
    }

    it.each(["Enter", "Tab"])(
        "picks the person matching what was typed on %s before the search answers",
        async (key) => {
            const filter = await typeAndPress("bo", key, () => new Promise(() => {}));

            expect(filter.value).toBe("u2");
        },
    );

    it("picks the search's first person when no listed person matches", async () => {
        const filter = await typeAndPress("car", "Enter", async () => [cara]);

        expect(filter.value).toBe("");

        vi.advanceTimersByTime(250);
        await flushPromises();

        expect(filter.value).toBe("u3");
    });
});
