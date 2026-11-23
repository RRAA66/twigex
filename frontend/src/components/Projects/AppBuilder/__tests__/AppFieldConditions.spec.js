// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import AppFieldConditions from "@/components/Projects/AppBuilder/AppFieldConditions.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import FormConditionValueInput from "@/components/Projects/Form/FormConditionValueInput.vue";
import { visibilityRuleToApi } from "@/composables/projects/useAppBuilder";

vi.mock("@/services/workspaceService", () => ({
    default: {
        getTableStatusTypes: vi.fn().mockResolvedValue({ data: { options: [] } }),
        getLinkedRecordsLite: vi.fn().mockResolvedValue({ data: [] }),
        searchWorkspaceMembers: vi.fn().mockResolvedValue({ data: [] }),
    },
}));

const status = { name: "status", label: "Status", fieldType: "status", linkedId: "opts" };
const amount = { name: "amount", label: "Amount", fieldType: "number" };
const docs = { name: "docs", label: "Docs", fieldType: "file" };
const reason = { name: "reason", label: "Reason", fieldType: "text", visibilityRule: null };
const terms = {
    name: "terms",
    label: "Payment terms",
    fieldType: "single select",
    linkedId: "terms-options",
    singleSelect: true,
};

const one = { triggerField: "status", operator: "equals", value: "s1" };
const two = { triggerField: "amount", operator: "is_not_empty", value: "" };

function mountConditions(rule) {
    setActivePinia(createPinia());

    return mount(AppFieldConditions, {
        props: {
            field: { ...reason, visibilityRule: rule },
            fields: [reason, status, amount, docs, terms],
            workspaceId: "ws",
            tableId: "t1",
        },
    });
}

function lastUpdate(w) {
    return w.emitted("update").at(-1)[0];
}

describe("AppFieldConditions", () => {
    beforeEach(() => vi.clearAllMocks());

    it("turns a condition on and off", async () => {
        const w = mountConditions(null);

        await w.find("input[type='checkbox']").setValue(true);

        expect(lastUpdate(w)).toEqual({ triggerField: "", operator: "equals", value: "" });

        await w.setProps({ field: { ...reason, visibilityRule: one } });
        await w.find("input[type='checkbox']").setValue(false);

        expect(lastUpdate(w)).toBeNull();
    });

    it("offers the section's other fields as triggers, but no file field", () => {
        const w = mountConditions(one);
        const options = w.findAllComponents(BaseSelect)[0].props("options");

        expect(options.map((o) => o.value)).toEqual(["status", "amount", "terms"]);
    });

    it("joins a second condition with AND, sent as the server reads several", async () => {
        const w = mountConditions(one);

        await w
            .findAll("button")
            .find((b) => b.text() === "Add condition")
            .trigger("click");

        expect(visibilityRuleToApi(lastUpdate(w))).toEqual({
            combinator: "and",
            conditions: [
                { trigger_field: "status", operator: "equals", value: "s1" },
                { trigger_field: "", operator: "equals", value: "" },
            ],
        });
    });

    it("changes how several conditions are joined", async () => {
        const w = mountConditions({ combinator: "and", conditions: [one, two] });

        w.findAllComponents(BaseSelect)[0].vm.$emit("update:modelValue", "or");

        expect(lastUpdate(w)).toEqual({ combinator: "or", conditions: [one, two] });
    });

    it("keeps one condition left after a removal in the flat shape", async () => {
        const w = mountConditions({ combinator: "or", conditions: [one, two] });

        await w.find("button[aria-label='Remove condition']").trigger("click");

        expect(visibilityRuleToApi(lastUpdate(w))).toEqual({
            trigger_field: "amount",
            operator: "is_not_empty",
            value: "",
        });
    });

    it("clears the value when the trigger field changes", async () => {
        const w = mountConditions(one);

        w.findAllComponents(BaseSelect)[0].vm.$emit("update:modelValue", "amount");

        expect(lastUpdate(w)).toEqual({ triggerField: "amount", operator: "equals", value: "" });
    });

    it("picks the value with the input that suits the trigger", () => {
        const w = mountConditions(one);
        const input = w.findComponent(FormConditionValueInput);

        expect(input.props("field")).toMatchObject({ field_type: "status", linked_id: "opts" });
        expect(input.props("modelValue")).toBe("s1");
    });

    // The page and the server compare a select field by its option's name,
    // so the rule keeps the name, whichever way it was entered.
    it("keeps a select field's picked option by its name", async () => {
        const w = mountConditions({ triggerField: "terms", operator: "equals", value: "" });
        const input = w.findComponent(FormConditionValueInput);

        expect(input.props("byName")).toBe(true);

        input.findComponent({ name: "FormLinkedPicker" }).vm.$emit("update:modelValue", {
            id: "opt-30",
            name: "30 days",
        });

        expect(lastUpdate(w)).toEqual({
            triggerField: "terms",
            operator: "equals",
            value: "30 days",
        });
    });

    it("keeps any other trigger's value as picked, a status by its id", () => {
        const w = mountConditions(one);

        expect(w.findComponent(FormConditionValueInput).props("byName")).toBe(false);
    });
});
