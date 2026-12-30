// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { t } from "@/i18n/index.js";
import MyAppSubmissions from "@/components/Projects/AppBuilder/MyAppSubmissions.vue";
import appService from "@/services/appService";
import { useUserStore } from "@/store/user";

vi.mock("@/services/appService", () => ({
    default: { getMyAppSubmissions: vi.fn(), getMyAppSubmission: vi.fn() },
}));

describe("MyAppSubmissions", () => {
    it("shows when each was sent in the user's own time zone and clock", async () => {
        setActivePinia(createPinia());
        useUserStore().setUser({ id: "u1", timezone: { manualTimezone: "Asia/Almaty" } });
        appService.getMyAppSubmissions.mockResolvedValue({
            data: [{ id: "s1", submitted_at: Date.UTC(2026, 10, 12, 9, 30) / 1000 }],
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();

        expect(w.text()).toContain("12.11.2026 14:30");
    });

    it("names each entry after its main record and shows dates as the grid does", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({
            data: [{ id: "s1", submitted_at: 1, title: "INV-0004" }],
        });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "f1",
                        section_name: "Invoices",
                        headers: [
                            {
                                header_name: "invoice_date",
                                label: "Invoice date",
                                field_type: "date",
                                visible: true,
                            },
                        ],
                        tasks: [{ invoice_date: "2026-11-30T00:00:00Z" }],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();
        expect(w.find("li").text()).toContain("INV-0004");

        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.find("dd").text()).toBe("30.11.2026");
    });

    it("labels a built-in field in the user's language and others as typed", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "f1",
                        section_name: "Orders",
                        headers: [
                            { header_name: "due_date", label: "due_date", visible: true },
                            { header_name: "qty", label: "Quantity", visible: true },
                        ],
                        tasks: [{ due_date: "2026-11-20", qty: 3 }],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();
        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.findAll("dt").map((dt) => dt.text())).toEqual([
            t.value("projects.grid_view.due_date"),
            "Quantity",
        ]);
    });

    it("shows an Advanced calculation with two decimals, as the app page did", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "lines",
                        section_name: "Lines",
                        headers: [
                            {
                                header_name: "line_total",
                                label: "Line total",
                                field_type: "calculations",
                                formula: { type: "expression", source: "[qty] * [price]" },
                                visible: true,
                            },
                        ],
                        tasks: [{ line_total: "617.5" }],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();
        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.find("dd").text()).toBe("617.50");
    });

    it("shows a Simple amount of decimal fields with two decimals, as the app page did", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "lines",
                        section_name: "Lines",
                        headers: [
                            { header_name: "qty", field_type: "decimal", visible: false },
                            { header_name: "price", field_type: "decimal", visible: false },
                            {
                                header_name: "line_net",
                                label: "Line net",
                                field_type: "calculations",
                                formula: {
                                    name: "PRODUCT",
                                    args: [
                                        { type: "field", value: "qty" },
                                        { type: "field", value: "price" },
                                    ],
                                },
                                visible: true,
                            },
                        ],
                        tasks: [{ qty: "1.00", price: "3.50", line_net: "3.5" }],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();
        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.find("dd").text()).toBe("3.50");
    });

    it("draws its Show links in the app's accent colour", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();

        const show = w.find("button[aria-expanded]");

        expect(show.element.style.color).toBe("rgb(15, 118, 110)");
        expect(show.classes()).not.toContain("text-indigo-600");
    });

    it("shows a checkbox as Yes or No", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "f1",
                        section_name: "Invoices",
                        headers: [
                            {
                                header_name: "paid",
                                label: "Paid",
                                field_type: "bool",
                                visible: true,
                            },
                            {
                                header_name: "sent",
                                label: "Sent",
                                field_type: "bool",
                                visible: true,
                            },
                            {
                                header_name: "kept",
                                label: "Kept",
                                field_type: "bool",
                                visible: true,
                            },
                        ],
                        tasks: [{ paid: 0, sent: "1", kept: null }],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();
        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.findAll("dd").map((d) => d.text())).toEqual(["No", "Yes", "No"]);
    });

    it("names a master link's table and a person in full, never by an id", async () => {
        setActivePinia(createPinia());
        appService.getMyAppSubmissions.mockResolvedValue({ data: [{ id: "s1", submitted_at: 1 }] });
        appService.getMyAppSubmission.mockResolvedValue({
            data: {
                sections: [
                    {
                        section_id: "f1",
                        section_name: "Invoices",
                        headers: [
                            { header_name: "src", field_type: "master link", visible: true },
                            { header_name: "hid", field_type: "master link", visible: true },
                            { header_name: "rep", field_type: "default_assignee", visible: true },
                            { header_name: "gone", field_type: "user", visible: true },
                        ],
                        tasks: [
                            {
                                src: { id: "t1", name: "Customers" },
                                hid: { id: "t2", name: "", restricted: true },
                                rep: { id: "u2", name: "Anna", lastname: "Berzina" },
                                gone: "0123456789abcdefghijklmnop",
                            },
                        ],
                    },
                ],
            },
        });

        const w = mount(MyAppSubmissions, { props: { token: "tok", accentColor: "#0f766e" } });

        await flushPromises();
        await w.find("button[aria-expanded]").trigger("click");
        await flushPromises();

        expect(w.findAll("dd").map((d) => d.text())).toEqual([
            "Customers",
            t.value("projects.full_task_navigation.unknown_table"),
            "Anna Berzina",
            t.value("common.label.unknown_user"),
        ]);
    });
});
