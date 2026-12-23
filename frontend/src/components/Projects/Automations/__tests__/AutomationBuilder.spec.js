// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import automationService from "@/services/automationService";
import AutomationBuilder from "@/components/Projects/Automations/AutomationBuilder.vue";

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
            { name: "f_customer", title: "Customer", linked_id: "t2" },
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

function mountBuilder(props = {}) {
    return mount(AutomationBuilder, {
        props: { workspaceId: "w1", tables, automation: automation(), ...props },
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
});
