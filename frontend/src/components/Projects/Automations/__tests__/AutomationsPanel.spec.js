// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import AutomationsPanel from "@/components/Projects/Automations/AutomationsPanel.vue";
import workspaceService from "@/services/workspaceService";

globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
};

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
    default: { getWorkspaceTables: vi.fn(() => Promise.resolve({ data: [] })) },
}));

// The panel is drawn by a route, as in the workspace settings, so its
// leave guards run.
function mountPanel(router = makeRouter()) {
    return mount(
        { template: "<router-view />" },
        {
            attachTo: document.body,
            global: {
                plugins: [createPinia(), router],
                stubs: {
                    AutomationBuilder: {
                        name: "AutomationBuilder",
                        props: ["automation"],
                        emits: ["close", "dirty", "saved"],
                        template: "<div class='builder'/>",
                    },
                },
            },
        },
    );
}

function makeRouter() {
    return createRouter({
        history: createMemoryHistory(),
        routes: [
            {
                path: "/:pathMatch(.*)*",
                component: AutomationsPanel,
                props: { workspaceId: "w1" },
            },
        ],
    });
}

async function openQuiet(wrapper) {
    await flushPromises();
    await wrapper
        .findAll("tbody button")
        .find((b) => b.text() === "Quiet")
        .trigger("click");
    await flushPromises();
}

function leaveDialog() {
    return document.body.textContent.includes("Leave without saving?");
}

function dialogButton(text) {
    return [...document.querySelectorAll("button")].find((b) => b.textContent.trim() === text);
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

    it("names the open automation in the address, so a reload opens it again", async () => {
        const router = makeRouter();
        const wrapper = mountPanel(router);

        await openQuiet(wrapper);

        expect(router.currentRoute.value.query.automation).toBe("a1");
        wrapper.unmount();

        const reloaded = mountPanel(router);

        await flushPromises();

        expect(reloaded.findComponent({ name: "AutomationBuilder" }).props("automation").id).toBe(
            "a1",
        );
        reloaded.unmount();
    });

    it("reopens a new automation on reload with the first table picked", async () => {
        workspaceService.getWorkspaceTables.mockResolvedValueOnce({
            data: [{ id: "t1", name: "Tickets" }],
        });
        const router = makeRouter();

        await router.push("/?automation=new");
        const wrapper = mountPanel(router);

        await flushPromises();

        expect(
            wrapper.findComponent({ name: "AutomationBuilder" }).props("automation"),
        ).toMatchObject({ scope_id: "t1", state: "draft" });
        wrapper.unmount();
    });

    it("asks before the back link drops unsaved changes", async () => {
        const router = makeRouter();
        const wrapper = mountPanel(router);

        await openQuiet(wrapper);

        const builder = wrapper.findComponent({ name: "AutomationBuilder" });

        builder.vm.$emit("dirty", true);
        builder.vm.$emit("close");
        await flushPromises();

        expect(leaveDialog()).toBe(true);

        dialogButton("Cancel").click();
        await flushPromises();

        expect(wrapper.find(".builder").exists()).toBe(true);
        expect(router.currentRoute.value.query.automation).toBe("a1");

        builder.vm.$emit("close");
        await flushPromises();
        dialogButton("Leave").click();
        await flushPromises();

        expect(wrapper.find(".builder").exists()).toBe(false);
        expect(router.currentRoute.value.query.automation).toBeUndefined();
        wrapper.unmount();
    });

    it("asks before the browser goes back from unsaved changes", async () => {
        const router = makeRouter();

        await router.push("/");
        const wrapper = mountPanel(router);

        await openQuiet(wrapper);
        wrapper.findComponent({ name: "AutomationBuilder" }).vm.$emit("dirty", true);
        router.back();
        await flushPromises();

        expect(leaveDialog()).toBe(true);
        expect(wrapper.find(".builder").exists()).toBe(true);
        wrapper.unmount();
    });

    it("leaves at once when nothing was changed", async () => {
        const router = makeRouter();
        const wrapper = mountPanel(router);

        await openQuiet(wrapper);
        wrapper.findComponent({ name: "AutomationBuilder" }).vm.$emit("close");
        await flushPromises();

        expect(leaveDialog()).toBe(false);
        expect(wrapper.find(".builder").exists()).toBe(false);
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
