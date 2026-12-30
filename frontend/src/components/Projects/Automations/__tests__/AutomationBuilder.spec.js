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
        channel: vi.fn(() => Promise.reject(new Error("not found"))),
        check: vi.fn(),
        save: vi.fn(),
        setState: vi.fn(),
        test: vi.fn(),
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
            { name: "f_flag", display_name: "Flag", header_usage: "bool", header_type: "TINYINT" },
            { name: "f_when", display_name: "When", header_usage: "date", header_type: "DATE" },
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

    it("titles the test's check by receivers for a direct message", async () => {
        workspaceService.getLinkedRecordsLite.mockResolvedValue({
            data: [{ id: "r1", name: "First row" }],
        });
        automationService.test.mockResolvedValue({
            data: { conditions_met: true, message: "Hi", blocked: [], members_checked: 2 },
        });
        const wrapper = mountBuilder({
            automation: automation({
                actions: [
                    {
                        type: "chat.dm",
                        config: { person_field: "assignee", user_ids: [], template: "Hi" },
                    },
                ],
            }),
        });

        await flushPromises();
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "First row")
            .trigger("click");
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Run test")
            .trigger("click");
        await flushPromises();

        expect(wrapper.text()).toContain("Receiver check");
        expect(wrapper.text()).not.toContain("Channel check");
        wrapper.unmount();
    });

    it("says so when no row matches the test's search", async () => {
        workspaceService.getLinkedRecordsLite.mockResolvedValue({ data: [] });
        const wrapper = mountBuilder();

        await flushPromises();
        await wrapper.find('input[placeholder="Search rows"]').setValue("zzz");
        await flushPromises();

        expect(wrapper.text()).toContain("No results found");
        wrapper.unmount();
    });

    it("closes the Insert field menu on a click outside it or Esc", async () => {
        const wrapper = mountBuilder();
        const insertButton = () =>
            wrapper.findAll("button").find((b) => b.text() === "Insert field");
        const menuOpen = () =>
            wrapper.findAll("li button").some((b) => b.text() === "Link to the row");

        await flushPromises();
        await insertButton().trigger("click");
        expect(menuOpen()).toBe(true);

        document.body.dispatchEvent(new Event("pointerdown", { bubbles: true }));
        await flushPromises();
        expect(menuOpen()).toBe(false);

        await insertButton().trigger("click");
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
        await flushPromises();
        expect(menuOpen()).toBe(false);
        wrapper.unmount();
    });

    it("creates one automation when Turn on is clicked twice at once", async () => {
        let checked;

        automationService.check.mockReturnValue(
            new Promise((resolve) => {
                checked = resolve;
            }),
        );
        automationService.save.mockResolvedValue({ data: automation() });
        automationService.setState.mockResolvedValue({ data: automation({ state: "on" }) });
        const wrapper = mountBuilder({ automation: automation({ id: undefined }) });

        await flushPromises();

        const button = turnOnButton(wrapper);

        await button.trigger("click");
        await button.trigger("click");
        checked({ data: { warnings: [] } });
        await flushPromises();

        expect(automationService.check).toHaveBeenCalledTimes(1);
        expect(automationService.save).toHaveBeenCalledTimes(1);
        expect(automationService.setState).toHaveBeenCalledTimes(1);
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

    it("picks the people a person field changes to, saving their ids", async () => {
        const wrapper = mountBuilder({
            automation: automation({ trigger_config: { field: "assignee", to: ["u1"] } }),
        });

        await flushPromises();

        const picker = wrapper.findComponent(FormPersonPicker);

        expect(picker.exists()).toBe(true);
        expect(picker.props("modelValue")).toEqual(["u1"]);
        expect(wrapper.find('input[type="text"][id$="-to"]').exists()).toBe(false);

        picker.vm.$emit("update:modelValue", ["u1", "u9"]);
        automationService.save.mockResolvedValue({ data: automation() });
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Save draft")
            .trigger("click");
        await flushPromises();

        expect(automationService.save.mock.calls[0][1].trigger_config).toEqual({
            field: "assignee",
            to: ["u1", "u9"],
        });
        wrapper.unmount();
    });

    it("offers ticked or not for a checkbox and a day for a date", async () => {
        const save = async (wrapper) => {
            await wrapper
                .findAll("button")
                .find((b) => b.text() === "Save draft")
                .trigger("click");
            await flushPromises();

            return automationService.save.mock.calls.at(-1)[1].trigger_config;
        };

        automationService.save.mockResolvedValue({ data: automation() });
        const flag = mountBuilder({
            automation: automation({ trigger_config: { field: "f_flag", to: [] } }),
        });

        await flushPromises();

        const boxes = flag.findAll('input[type="checkbox"]');

        expect(boxes.map((b) => b.element.parentElement.textContent.trim())).toEqual([
            "Ticked",
            "Not ticked",
        ]);
        await boxes[0].setValue(true);
        expect(await save(flag)).toEqual({ field: "f_flag", to: ["1"] });
        flag.unmount();

        const when = mountBuilder({
            automation: automation({
                trigger_config: { field: "f_when", to: ["2027-01-15T00:00:00Z"] },
            }),
        });

        await flushPromises();

        const day = when.find('input[type="date"]');

        expect(day.element.value).toBe("2027-01-15");
        await day.setValue("2027-02-01");
        expect(await save(when)).toEqual({ field: "f_when", to: ["2027-02-01"] });
        when.unmount();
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

    it("names the saved channel when the channel list does not reach it", async () => {
        automationService.channels.mockResolvedValue({
            data: [{ id: "ch2", name: "team", type: "P" }],
        });
        automationService.channel.mockResolvedValue({
            data: { id: "ch1", displayname: "", name: "late-channel", type: "P", deleted: 0 },
        });

        const wrapper = mountBuilder();

        await flushPromises();

        expect(automationService.channel).toHaveBeenCalledWith("ch1");
        expect(wrapper.find("input[id$='-channel']").element.value).toBe("late-channel");
        expect(wrapper.text()).not.toContain("You cannot see the saved channel");
        wrapper.unmount();
    });

    it("says so when the saved channel is not one the user can see", async () => {
        automationService.channels.mockResolvedValue({ data: [] });
        automationService.channel.mockRejectedValue({ response: { status: 403 } });

        const wrapper = mountBuilder();

        await flushPromises();

        expect(wrapper.find("input[id$='-channel']").element.value).toBe("");
        expect(wrapper.text()).toContain("You cannot see the saved channel. Pick another channel.");

        await wrapper.find("input[id$='-channel']").trigger("focus");
        automationService.channels.mockResolvedValue({
            data: [{ id: "ch2", name: "team", type: "P" }],
        });
        await wrapper.find("input[id$='-channel']").trigger("input");
        await flushPromises();
        await wrapper
            .findAll("li button")
            .find((b) => b.text() === "# team")
            .trigger("click");

        expect(wrapper.text()).not.toContain("You cannot see the saved channel");
        wrapper.unmount();
    });

    it("asks for no channel by id when the channel list has the saved one", async () => {
        automationService.channels.mockResolvedValue({
            data: [{ id: "ch1", name: "general", type: "P" }],
        });

        const wrapper = mountBuilder();

        await flushPromises();

        expect(wrapper.find("input[id$='-channel']").element.value).toBe("general");
        expect(automationService.channel).not.toHaveBeenCalled();
        wrapper.unmount();
    });

    it("says under the test buttons what they wait for", async () => {
        workspaceService.getLinkedRecordsLite.mockResolvedValue({
            data: [{ id: "r1", name: "First row" }],
        });
        automationService.channels.mockResolvedValue({ data: [] });
        const wrapper = mountBuilder({
            automation: automation({
                actions: [{ type: "chat.post", config: { channel_id: "", template: "Hi" } }],
            }),
        });
        const hint = (text) => wrapper.findAll("p").some((p) => p.text() === text);

        await flushPromises();
        expect(hint("Pick a sample row from the list.")).toBe(true);

        await wrapper.find('input[placeholder="Search rows"]').setValue("First");
        await flushPromises();
        expect(hint("Pick a sample row from the list.")).toBe(true);

        await wrapper
            .findAll("button")
            .find((b) => b.text() === "First row")
            .trigger("click");
        expect(hint("Pick a sample row from the list.")).toBe(false);
        expect(hint("Choose a channel first.")).toBe(true);

        const select = wrapper
            .findAllComponents(BaseSelect)
            .find((c) => c.props("label") === "Action");

        select.vm.$emit("update:modelValue", "chat.dm");
        await flushPromises();
        expect(hint("Choose a channel first.")).toBe(false);
        expect(hint("Choose who gets the message first.")).toBe(true);

        wrapper.findComponent(FormPersonPicker).vm.$emit("update:modelValue", ["u9"]);
        await flushPromises();
        expect(hint("Choose who gets the message first.")).toBe(false);
        wrapper.unmount();
    });

    it("marks the empty message red after a refused save until it is changed", async () => {
        const refusal = "Write the message to post.";

        automationService.save.mockRejectedValue({
            response: { status: 400, data: { id: "automation.invalid_template", error: refusal } },
        });
        const wrapper = mountBuilder({
            automation: automation({
                actions: [{ type: "chat.post", config: { channel_id: "ch1", template: "" } }],
            }),
        });
        const textarea = () => wrapper.find("textarea");

        await flushPromises();
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Save draft")
            .trigger("click");
        await flushPromises();

        expect(textarea().classes()).toContain("ring-red-600");
        expect(textarea().attributes("aria-invalid")).toBe("true");
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(true);

        await textarea().setValue("Hi");

        expect(textarea().classes()).not.toContain("ring-red-600");
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(false);
        wrapper.unmount();
    });

    it("marks the channel red when Turn on is refused for it", async () => {
        const refusal = "Choose a channel that is open for posting.";

        automationService.channels.mockResolvedValue({ data: [] });
        automationService.check.mockRejectedValue({
            response: { status: 400, data: { id: "automation.invalid_channel", error: refusal } },
        });
        const wrapper = mountBuilder({
            automation: automation({
                actions: [{ type: "chat.post", config: { channel_id: "", template: "Hi" } }],
            }),
        });
        const channel = () => wrapper.find("input[id$='-channel']");

        await flushPromises();
        await turnOnButton(wrapper).trigger("click");
        await flushPromises();

        expect(channel().classes()).toContain("ring-red-600");
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(true);

        await channel().setValue("gen");

        expect(channel().classes()).not.toContain("ring-red-600");
        wrapper.unmount();
    });

    it("marks who gets a direct message red when nobody is chosen", async () => {
        const refusal = "Choose who gets the direct message: a person field, people, or both.";

        automationService.save.mockRejectedValue({
            response: { status: 400, data: { id: "automation.no_receivers", error: refusal } },
        });
        const wrapper = mountBuilder({
            automation: automation({
                actions: [
                    {
                        type: "chat.dm",
                        config: { person_field: "", user_ids: [], template: "Hi" },
                    },
                ],
            }),
        });
        const personField = () =>
            wrapper
                .findAllComponents(BaseSelect)
                .find((c) => c.props("label") === "Person field on the row");

        await flushPromises();
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Save draft")
            .trigger("click");
        await flushPromises();

        expect(personField().props("error")).toBe(true);
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(true);

        personField().vm.$emit("update:modelValue", "assignee");
        await flushPromises();

        expect(personField().props("error")).toBe(false);
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(false);
        wrapper.unmount();
    });

    it("marks the trigger red when its values are refused", async () => {
        const refusal =
            "Choose a trigger, and for a field change the field and at least one value.";

        automationService.save.mockRejectedValue({
            response: { status: 400, data: { id: "automation.invalid_trigger", error: refusal } },
        });
        const wrapper = mountBuilder({
            automation: automation({ trigger_config: { field: "", to: [] } }),
        });
        const field = () =>
            wrapper.findAllComponents(BaseSelect).find((c) => c.props("label") === "Field");

        await flushPromises();
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Save draft")
            .trigger("click");
        await flushPromises();

        expect(field().props("error")).toBe(true);
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(true);

        field().vm.$emit("update:modelValue", "name");
        await flushPromises();

        expect(field().props("error")).toBe(false);
        expect(wrapper.findAll("p").some((p) => p.text() === refusal)).toBe(false);
        wrapper.unmount();
    });
});
