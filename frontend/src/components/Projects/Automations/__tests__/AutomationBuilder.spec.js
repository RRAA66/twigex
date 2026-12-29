// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import automationService from "@/services/automationService";
import workspaceService from "@/services/workspaceService";
import AutomationBuilder from "@/components/Projects/Automations/AutomationBuilder.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import FormPersonPicker from "@/components/Projects/Form/FormPersonPicker.vue";

vi.mock("@/services/automationService", () => ({
    default: {
        channels: vi.fn(() => Promise.resolve({ data: [] })),
        check: vi.fn(),
        save: vi.fn(),
        setState: vi.fn(),
    },
}));

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTableStatusTypes: vi.fn(() => Promise.resolve({ data: { options: [] } })),
        getLinkedRecordsLite: vi.fn(() => Promise.resolve({ data: [] })),
    },
}));

const tables = [
    {
        id: "t1",
        name: "Tickets",
        headers: [
            { name: "name", title: "Name" },
            { name: "f_customer", title: "Customer", linked_id: "j1", parent_table_id: "t2" },
            { name: "f_payment", title: "Payment", linked_id: "o1", single_select: true },
            { name: "assignee", display_name: "Assignee", header_usage: "assignee" },
        ],
    },
];

function automation(extra = {}) {
    return {
        id: "a1",
        name: "Big customer",
        scope_type: "table",
        scope_id: "t1",
        trigger_type: "row.field_changed",
        trigger_config: { field: "f_customer", to: ["c7"] },
        conditions: { flatFilters: [], groups: [] },
        actions: [{ type: "chat.post", config: { channel_id: "ch1", template: "{{f:name}}" } }],
        state: "draft",
        owner_id: "me",
        ...extra,
    };
}

function mountBuilder(props = {}, stubs = {}) {
    return mount(AutomationBuilder, {
        props: { workspaceId: "w1", tables, automation: automation(), ...props },
        attachTo: document.body,
        global: {
            stubs: {
                FilterBuilder: true,
                MessageContent: true,
                AutomationHistory: true,
                AutomationChanges: true,
                FormLinkedPicker: {
                    props: ["modelValue", "loader", "multiple"],
                    emits: ["update:modelValue"],
                    template:
                        "<div class='linked-picker'>{{ modelValue.map((i) => i.name).join(',') }}</div>",
                },
                ...stubs,
            },
        },
    });
}

function turnOnButton(wrapper) {
    return wrapper.findAll("button").find((b) => b.text() === "Turn on");
}

describe("AutomationBuilder", () => {
    beforeEach(() => {
        setActivePinia(createPinia());
        vi.clearAllMocks();
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    it("asks about warnings before saving, and saves nothing when cancelled", async () => {
        automationService.check.mockResolvedValue({
            data: { warnings: [{ code: "duplicate", name: "Twin" }] },
        });
        const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
        const wrapper = mountBuilder();

        await flushPromises();
        await turnOnButton(wrapper).trigger("click");
        await flushPromises();

        expect(automationService.check).toHaveBeenCalledTimes(1);
        expect(confirm).toHaveBeenCalledTimes(1);
        expect(confirm.mock.calls[0][0]).toContain("Twin");
        expect(automationService.save).not.toHaveBeenCalled();
        expect(automationService.setState).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it("saves and turns on once the warnings are accepted", async () => {
        automationService.check.mockResolvedValue({
            data: { warnings: [{ code: "duplicate", name: "Twin" }] },
        });
        automationService.save.mockResolvedValue({ data: automation() });
        automationService.setState.mockResolvedValue({ data: automation({ state: "on" }) });
        vi.spyOn(window, "confirm").mockReturnValue(true);
        const wrapper = mountBuilder();

        await flushPromises();
        await turnOnButton(wrapper).trigger("click");
        await flushPromises();

        expect(automationService.save).toHaveBeenCalledTimes(1);
        expect(automationService.setState).toHaveBeenCalledWith("w1", "a1", "on");
        wrapper.unmount();
    });

    it("picks the linked values with the searching, paging picker and shows the saved ones by name", async () => {
        workspaceService.getLinkedRecordsLite.mockImplementation((ws, table, params) =>
            Promise.resolve({
                data: params.ids ? [{ id: "c7", name: "Acme" }] : [{ id: "c9", name: "Zeta" }],
            }),
        );
        const wrapper = mountBuilder();

        await flushPromises();

        const picker = wrapper.findComponent(".linked-picker");

        expect(picker.text()).toBe("Acme");
        expect(workspaceService.getLinkedRecordsLite).toHaveBeenCalledWith("w1", "t2", {
            ids: "c7",
        });

        const page = await picker.props("loader")({ page: 2, limit: 50, search: "ze" });

        expect(workspaceService.getLinkedRecordsLite).toHaveBeenLastCalledWith("w1", "t2", {
            q: "ze",
            limit: 51,
            offset: 50,
        });
        expect(page.items).toEqual([{ id: "c9", name: "Zeta", color: undefined }]);

        picker.vm.$emit("update:modelValue", [
            { id: "c7", name: "Acme" },
            { id: "c9", name: "Zeta" },
        ]);
        automationService.check.mockResolvedValue({ data: { warnings: [] } });
        automationService.save.mockResolvedValue({ data: automation() });
        automationService.setState.mockResolvedValue({ data: automation({ state: "on" }) });
        await turnOnButton(wrapper).trigger("click");
        await flushPromises();

        expect(automationService.save.mock.calls[0][1].trigger_config).toEqual({
            field: "f_customer",
            to: ["c7", "c9"],
        });
        wrapper.unmount();
    });

    it("lists the new field's values in Changes to once the field is switched", async () => {
        workspaceService.getLinkedRecordsLite.mockImplementation((ws, table, params) => {
            if (params.ids) return Promise.resolve({ data: [{ id: "c7", name: "Acme" }] });

            return Promise.resolve({
                data: table === "o1" ? [{ id: "p1", name: "Paid" }] : [{ id: "c9", name: "Zeta" }],
            });
        });
        const wrapper = mountBuilder({}, { FormLinkedPicker: false });
        const optionNames = () =>
            [...document.querySelectorAll("[role='option']")].map((o) => o.textContent.trim());
        const openPicker = async () => {
            await wrapper.find("input[id$='-to']").trigger("click");
            await flushPromises();
        };

        await flushPromises();
        await openPicker();

        expect(optionNames()).toEqual(["Zeta"]);

        await wrapper.find("input[id$='-to']").trigger("keydown", { key: "Escape" });
        wrapper
            .findAllComponents(BaseSelect)
            .find((c) => c.props("label") === "Field")
            .vm.$emit("update:modelValue", "f_payment");
        await flushPromises();

        expect(wrapper.text()).not.toContain("Acme");

        await openPicker();

        expect(workspaceService.getLinkedRecordsLite).toHaveBeenLastCalledWith("w1", "o1", {
            q: undefined,
            limit: 51,
            offset: 0,
        });
        expect(optionNames()).toEqual(["Paid"]);
        wrapper.unmount();
    });

    it("names a saved value it cannot find instead of showing its id", async () => {
        workspaceService.getLinkedRecordsLite.mockResolvedValue({ data: [] });
        const wrapper = mountBuilder();

        await flushPromises();

        const picker = wrapper.find(".linked-picker");

        expect(picker.text()).toBe("Row deleted or not visible to you");
        expect(picker.text()).not.toContain("c7");
        wrapper.unmount();
    });

    it("tells when it holds an edit not yet saved, and when it no longer does", async () => {
        const wrapper = mountBuilder();

        await flushPromises();

        expect(wrapper.emitted("dirty")).toBeUndefined();

        const name = wrapper.find("input[type='text']");

        await name.setValue("Renamed");
        await flushPromises();
        await name.setValue("Big customer");
        await flushPromises();

        expect(wrapper.emitted("dirty")).toEqual([[true], [false]]);

        await name.setValue("Renamed");
        automationService.save.mockResolvedValue({ data: automation({ name: "Renamed" }) });
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Save draft")
            .trigger("click");
        await flushPromises();

        expect(wrapper.emitted("dirty").at(-1)).toEqual([false]);
        wrapper.unmount();
    });

    it("sends a direct message to a person field and picked people, keeping the message", async () => {
        const wrapper = mountBuilder();

        await flushPromises();

        const select = (label) =>
            wrapper.findAllComponents(BaseSelect).find((c) => c.props("label") === label);

        select("Action").vm.$emit("update:modelValue", "chat.dm");
        await flushPromises();

        expect(select("Person field on the row").props("options")).toEqual([
            { value: "", label: "None" },
            { value: "assignee", label: "Assignee" },
        ]);

        select("Person field on the row").vm.$emit("update:modelValue", "assignee");
        wrapper.findComponent(FormPersonPicker).vm.$emit("update:modelValue", ["u9"]);
        automationService.check.mockResolvedValue({ data: { warnings: [] } });
        automationService.save.mockResolvedValue({ data: automation() });
        automationService.setState.mockResolvedValue({ data: automation({ state: "on" }) });
        await turnOnButton(wrapper).trigger("click");
        await flushPromises();

        expect(automationService.save.mock.calls[0][1].actions).toEqual([
            {
                type: "chat.dm",
                config: { person_field: "assignee", user_ids: ["u9"], template: "{{f:name}}" },
            },
        ]);
        wrapper.unmount();
    });

    it("shows the link-only hint next to the channel once, only for a public channel", async () => {
        automationService.channels.mockResolvedValue({
            data: [
                { id: "ch1", name: "general", type: "O" },
                { id: "ch2", name: "team", type: "P" },
            ],
        });

        const wrapper = mountBuilder();

        await flushPromises();

        const hint = "Public channel: link only — field values are not sent.";
        const hints = wrapper.findAll("p").filter((p) => p.text().startsWith(hint));

        expect(hints).toHaveLength(1);
        expect(
            hints[0].element.parentElement.querySelector("input[id$='-channel']"),
        ).not.toBeNull();

        await wrapper.find("input[id$='-channel']").trigger("focus");
        await wrapper
            .findAll("li button")
            .find((b) => b.text() === "# team")
            .trigger("click");

        expect(wrapper.findAll("p").some((p) => p.text().startsWith(hint))).toBe(false);
        wrapper.unmount();
    });

    it("shows the link-only hint for a public channel the channel list does not reach", async () => {
        automationService.channels.mockResolvedValue({
            data: [{ id: "ch2", name: "team", type: "P" }],
        });

        const wrapper = mountBuilder({ automation: automation({ channel_type: "O" }) });

        await flushPromises();

        const hint = "Public channel: link only — field values are not sent.";

        expect(wrapper.findAll("p").filter((p) => p.text().startsWith(hint))).toHaveLength(1);
        wrapper.unmount();
    });
});
