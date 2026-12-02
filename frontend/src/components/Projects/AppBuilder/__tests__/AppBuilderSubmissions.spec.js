// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { reactive, ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import "moment-timezone";
import { createPinia, setActivePinia } from "pinia";
import AppBuilderSubmissions from "@/components/Projects/AppBuilder/AppBuilderSubmissions.vue";
import { useAppSubmissionsTab } from "@/composables/projects/useAppSubmissionsTab";
import appService from "@/services/appService";
import { useUserStore } from "@/store/user";

vi.mock("@/services/appService", () => ({
    default: { getAppSessions: vi.fn(), getSessionDetail: vi.fn() },
}));

const sessions = [
    {
        id: "aaaaaaaa1111",
        submitted_by: "u1",
        submitted_at: 1792510423,
        submitter_info: { id: "u1", name: "Anna", lastname: "Berg", photo: "" },
        title: "INV-0004",
    },
    { id: "bbbbbbbb2222", submitted_by: "", submitted_at: 1792510000 },
];

const detail = {
    session_id: "aaaaaaaa1111",
    sections: [
        {
            section_id: "f1",
            section_name: "Invoices",
            section_type: "form",
            headers: [
                { header_name: "name", label: "Invoice #", visible: true, field_type: "text" },
                {
                    header_name: "customer",
                    label: "Client",
                    visible: true,
                    linked_id: "l1",
                    parent_table_id: "t-clients",
                },
                { header_name: "secret", label: "Secret", visible: false },
            ],
            tasks: [{ name: "INV-1", customer: { id: "c1", name: "Acme" }, secret: "x" }],
        },
        {
            section_id: "r1",
            section_name: "Lines",
            section_type: "repeating",
            headers: [
                { header_name: "qty", label: "Qty", visible: true, field_type: "decimal" },
                {
                    header_name: "line_total",
                    label: "Line Total",
                    visible: true,
                    field_type: "calculations",
                },
            ],
            tasks: [
                { qty: "2", line_total: "4.5" },
                { qty: "1", line_total: "3" },
            ],
        },
    ],
};

async function mountTab(app = { sections: [] }) {
    setActivePinia(createPinia());
    const submissions = reactive(useAppSubmissionsTab(ref("w1"), ref("a1"), ref(app)));
    const w = mount(AppBuilderSubmissions, { props: { submissions }, attachTo: document.body });

    await flushPromises();

    return w;
}

describe("AppBuilderSubmissions", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        appService.getAppSessions.mockResolvedValue({ data: { sessions, total: 2 } });
        appService.getSessionDetail.mockResolvedValue({ data: detail });
    });

    afterEach(() => document.body.replaceChildren());

    it("lists each submission with who sent it and when", async () => {
        const w = await mountTab();
        const rows = w.findAll("tbody tr");

        expect(w.findAll("thead th").map((th) => th.text())).toEqual([
            "ID",
            "Submitted by",
            "Date",
            "Details",
        ]);
        expect(rows[0].text()).toContain("INV-0004");
        expect(rows[0].text()).toContain("#aaaaaaaa");
        expect(rows[0].text()).toContain("Anna Berg");
        expect(rows[1].text()).toContain("Public link");
        w.unmount();
    });

    it("says nothing is shown and points to My submissions, which a role may see apart", async () => {
        appService.getAppSessions.mockResolvedValue({ data: { sessions: [], total: 0 } });
        const w = await mountTab();

        expect(w.text()).toContain("No submissions to show here.");
        expect(w.text()).toContain("My submissions");
        w.unmount();
    });

    it("says when no submission falls in the days picked", async () => {
        const w = await mountTab();

        appService.getAppSessions.mockResolvedValue({ data: { sessions: [], total: 0 } });
        w.findAllComponents({ name: "DatePickerField" })[0].vm.$emit(
            "update:modelValue",
            "2026-11-01",
        );
        await flushPromises();

        expect(w.text()).toContain("No submissions in this date range");
        expect(w.text()).not.toContain("No submissions to show here.");
        w.unmount();
    });

    it("opens a submission below its row and closes it again", async () => {
        const w = await mountTab();
        const toggle = w.find("tbody button[aria-expanded]");

        await toggle.trigger("click");
        await flushPromises();

        expect(appService.getSessionDetail).toHaveBeenCalledWith("w1", "a1", "aaaaaaaa1111");
        expect(toggle.attributes("aria-expanded")).toBe("true");

        const panel = w.find(`[id="${toggle.attributes("aria-controls")}"]`);

        expect(panel.text()).toContain("Invoice #");
        expect(panel.text()).toContain("INV-1");
        expect(panel.find("button").text()).toBe("Acme");
        expect(panel.text()).not.toContain("Secret");
        expect(panel.findAll("tfoot td").map((td) => td.text())).toEqual(["", "7.50"]);

        await w.find("tbody tr").trigger("click");
        await flushPromises();

        expect(w.find(`[id="${toggle.attributes("aria-controls")}"]`).exists()).toBe(false);
        w.unmount();
    });

    it("shows a Simple amount of decimal fields with two decimals in the lines", async () => {
        const lines = detail.sections[1];

        appService.getSessionDetail.mockResolvedValue({
            data: {
                ...detail,
                sections: [
                    detail.sections[0],
                    {
                        ...lines,
                        headers: [
                            lines.headers[0],
                            {
                                header_name: "line_net",
                                label: "Line net",
                                visible: true,
                                field_type: "calculations",
                                formula: {
                                    name: "PRODUCT",
                                    args: [{ type: "field", value: "qty" }],
                                },
                            },
                        ],
                        tasks: [{ qty: "3.5", line_net: "3.5" }],
                    },
                ],
            },
        });
        const w = await mountTab();

        await w.find("tbody button[aria-expanded]").trigger("click");
        await flushPromises();

        const table = w.findAll("section")[1].find("table").element;
        const cells = [...table.tBodies[0].rows[0].cells].map((td) => td.textContent.trim());

        expect(cells).toEqual(["3.50", "3.50"]);
        w.unmount();
    });

    it("shows the app's totals once, below the lines they add up", async () => {
        const invoices = detail.sections[0];

        appService.getSessionDetail.mockResolvedValue({
            data: {
                ...detail,
                sections: [
                    {
                        ...invoices,
                        headers: [
                            ...invoices.headers,
                            {
                                header_name: "net",
                                label: "Net",
                                visible: true,
                                field_type: "decimal",
                            },
                        ],
                        tasks: [{ ...invoices.tasks[0], net: "7.5" }],
                    },
                    detail.sections[1],
                ],
            },
        });
        const w = await mountTab({
            sections: [
                {
                    id: "f1",
                    fields: [{ name: "net", label: "Net total" }],
                    aggregationRules: [
                        {
                            target_field: "net",
                            source_section_id: "r1",
                            source_field: "line_total",
                            op: "SUM",
                        },
                    ],
                },
            ],
        });

        await w.find("tbody button[aria-expanded]").trigger("click");
        await flushPromises();

        const [invoice, lines] = w.findAll("section");

        expect(invoice.find("dl").text()).not.toContain("Net");
        expect(lines.text()).toContain("Net total");
        expect(lines.text()).toContain("7.50");
        // The lines' own column total would repeat the net.
        expect(w.find("tfoot").exists()).toBe(false);
        expect(w.text().match(/Net/g)).toHaveLength(1);
        w.unmount();
    });

    it("totals only the calculations that give numbers, an error value as the error", async () => {
        const calc = (header_name) => ({
            header_name,
            label: header_name,
            visible: true,
            field_type: "calculations",
        });

        appService.getSessionDetail.mockResolvedValue({
            data: {
                session_id: "aaaaaaaa1111",
                sections: [
                    {
                        section_id: "r1",
                        section_name: "Lines",
                        section_type: "repeating",
                        headers: ["total", "label", "big", "ratio"].map(calc),
                        tasks: [
                            { total: "4.5", label: "n1 / x", big: "TRUE", ratio: "0.5" },
                            { total: "3", label: "n2 / y", big: "FALSE", ratio: "#DIV/0!" },
                        ],
                    },
                ],
            },
        });
        const w = await mountTab();

        await w.find("tbody button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.findAll("tfoot td").map((td) => td.text())).toEqual(["7.50", "", "", "#DIV/0!"]);
        w.unmount();
    });

    it("loads the page picked below the table", async () => {
        appService.getAppSessions.mockResolvedValue({ data: { sessions, total: 120 } });
        const w = await mountTab();

        await w
            .findAll("nav button, nav a")
            .find((b) => b.text().trim() === "3")
            .trigger("click");
        await flushPromises();

        expect(appService.getAppSessions).toHaveBeenLastCalledWith("w1", "a1", {
            limit: 50,
            offset: 100,
        });
        w.unmount();
    });

    it("filters by the days picked", async () => {
        const w = await mountTab();
        const pickers = w.findAllComponents({ name: "DatePickerField" });

        pickers[0].vm.$emit("update:modelValue", "2026-11-01");
        await flushPromises();

        expect(appService.getAppSessions).toHaveBeenLastCalledWith("w1", "a1", {
            limit: 50,
            offset: 0,
            date_from: Math.floor(new Date("2026-11-01T00:00:00").getTime() / 1000),
        });
        w.unmount();
    });

    it("downloads the CSV from the app's export link", async () => {
        const w = await mountTab();

        useUserStore().user = { timezone: { manualTimezone: "Europe/Riga" } };
        const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

        await w
            .findAll("button")
            .find((b) => b.text() === "Export CSV")
            .trigger("click");

        const anchor = click.mock.contexts[0];

        const href = new URL(anchor.getAttribute("href"), "http://x");

        expect(href.pathname).toBe("/api/workspaces/w1/apps/a1/sessions/export");
        // The file's dates read as the user's own clock shows them.
        expect(href.searchParams.get("tz")).toBe("Europe/Riga");
        expect(href.searchParams.get("clock")).toBe("24h");
        expect(anchor.hasAttribute("download")).toBe(true);
        click.mockRestore();
        w.unmount();
    });
});
