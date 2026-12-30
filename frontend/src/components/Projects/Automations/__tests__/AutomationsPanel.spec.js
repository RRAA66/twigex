// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import AutomationsPanel from "@/components/Projects/Automations/AutomationsPanel.vue";

const items = [
    { id: "a1", name: "Quiet", state: "on", runs_24h: 4, failed_24h: 0 },
    { id: "a2", name: "Failing", state: "on", runs_24h: 4, failed_24h: 1 },
    { id: "a3", name: "Skipping", state: "on", runs_24h: 4, failed_24h: 1, skipped_24h: 2 },
    { id: "a4", name: "On a gone table", state: "paused", table_deleted: true, table_name: "" },
    { id: "a5", name: "On tickets", state: "on", table_name: "Tickets" },
];

vi.mock("@/services/automationService", () => ({
    default: {
        list: () => Promise.resolve({ data: { items, total: items.length } }),
        get: (ws, id) => Promise.resolve({ data: { ...items[0], id, channel_type: "O" } }),
    },
}));

vi.mock("@/services/workspaceService", () => ({
    default: { getWorkspaceTables: () => Promise.resolve({ data: [] }) },
}));

function mountPanel() {
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div/>" } }],
    });

    return mount(AutomationsPanel, {
        props: { workspaceId: "w1" },
        global: {
            plugins: [createPinia(), router],
            stubs: {
                AutomationBuilder: {
                    name: "AutomationBuilder",
                    props: ["automation"],
                    template: "<div/>",
                },
            },
        },
    });
}

describe("AutomationsPanel", () => {
    it("opens an automation as the server gives it, with its channel's type", async () => {
        const wrapper = mountPanel();

        await flushPromises();
        await wrapper
            .findAll("tbody button")
            .find((b) => b.text() === "Quiet")
            .trigger("click");
        await flushPromises();

        expect(
            wrapper.findComponent({ name: "AutomationBuilder" }).props("automation"),
        ).toMatchObject({
            id: "a1",
            channel_type: "O",
        });
        wrapper.unmount();
    });

    it("shows a day's runs, failures and skips in one column, the failures in red", async () => {
        const router = createRouter({
            history: createMemoryHistory(),
            routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div/>" } }],
        });

        const wrapper = mount(AutomationsPanel, {
            props: { workspaceId: "w1" },
            global: { plugins: [createPinia(), router] },
        });

        await flushPromises();

        const headers = wrapper.findAll("th").map((th) => th.text());

        expect(headers).toContain("Runs (24 h)");
        expect(headers.some((h) => h.startsWith("Failed"))).toBe(false);

        const rows = wrapper.findAll("tbody tr");
        const cells = (row) => row.findAll("td").map((td) => td.text().replace(/\s+/g, " "));

        expect(cells(rows[0])).toContain("4");
        expect(cells(rows[1])).toContain("4 · 1 failed");
        expect(rows[0].find("span.text-red-600").exists()).toBe(false);
        expect(rows[1].find("span.text-red-600").text().replace(/\s+/g, " ")).toBe("· 1 failed");
        expect(cells(rows[2])).toContain("4 · 1 failed · 2 skipped");
        expect(rows[1].find("span.text-amber-700").exists()).toBe(false);
        wrapper.unmount();
    });

    it("names an automation's table, and a deleted table as deleted", async () => {
        const wrapper = mountPanel();

        await flushPromises();

        const row = (name) =>
            wrapper
                .findAll("tbody tr")
                .find((tr) => tr.text().includes(name))
                .findAll("td")
                .map((td) => td.text());

        expect(row("On a gone table")).toContain("Deleted table");
        expect(row("On tickets")).toContain("Tickets");
        expect(row("On tickets")).not.toContain("Deleted table");
        wrapper.unmount();
    });
});
