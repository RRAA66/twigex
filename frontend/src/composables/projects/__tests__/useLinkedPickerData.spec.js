// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { reactive } from "vue";
import { useLinkedPickerData } from "../useLinkedPickerData";

function setup(fetchItems, opts) {
    const props = reactive({ token: "t", linkedId: "l", singleSelect: true, modelValue: null });
    const emit = vi.fn((_, value) => {
        props.modelValue = value;
    });

    return { props, emit, picker: useLinkedPickerData(props, emit, fetchItems, opts) };
}

describe("useLinkedPickerData", () => {
    it("replaces items on a fresh page but appends on a load-more page", async () => {
        const fetchItems = vi
            .fn()
            .mockResolvedValueOnce({ data: { items: [{ id: "1" }, { id: "2" }], total: 4 } })
            .mockResolvedValueOnce({ data: { items: [{ id: "3" }, { id: "4" }], total: 4 } });
        const { picker } = setup(fetchItems);

        await picker.fetchPage(1, false);
        expect(picker.items.value.map((i) => i.id)).toEqual(["1", "2"]);

        await picker.fetchPage(2, true);
        expect(picker.items.value.map((i) => i.id)).toEqual(["1", "2", "3", "4"]);
    });

    it("clears items and total on a fresh-page failure but keeps them on a load-more failure", async () => {
        const fetchItems = vi
            .fn()
            .mockResolvedValueOnce({ data: { items: [{ id: "1" }], total: 2 } })
            .mockRejectedValueOnce(new Error("boom"));
        const { picker } = setup(fetchItems);

        await picker.fetchPage(1, false);
        await picker.fetchPage(2, true);
        expect(picker.items.value.map((i) => i.id)).toEqual(["1"]);
        expect(picker.total.value).toBe(2);

        fetchItems.mockRejectedValueOnce(new Error("boom"));
        await picker.fetchPage(1, false);
        expect(picker.items.value).toEqual([]);
        expect(picker.total.value).toBe(0);
    });

    it("toggles a single-select value only when allowDeselectSingle is set", async () => {
        const fetchItems = vi.fn().mockResolvedValue({ data: { items: [], total: 0 } });
        const item = { id: "1", name: "A" };
        const { props, emit, picker } = setup(fetchItems, { allowDeselectSingle: true });

        picker.select(item);
        expect(emit).toHaveBeenLastCalledWith("update:modelValue", item);

        picker.select(item);
        expect(emit).toHaveBeenLastCalledWith("update:modelValue", null);
        expect(props.modelValue).toBeNull();
    });

    it("adds and removes items in multi-select mode", async () => {
        const fetchItems = vi.fn().mockResolvedValue({ data: { items: [], total: 0 } });
        const a = { id: "1" };
        const b = { id: "2" };
        const { props, emit } = setup(fetchItems);

        props.singleSelect = false;
        props.modelValue = [];
        const { select } = useLinkedPickerData(props, emit, fetchItems);

        select(a);
        expect(emit).toHaveBeenLastCalledWith("update:modelValue", [a]);
        props.modelValue = [a];

        select(b);
        expect(emit).toHaveBeenLastCalledWith("update:modelValue", [a, b]);
        props.modelValue = [a, b];

        select(a);
        expect(emit).toHaveBeenLastCalledWith("update:modelValue", [b]);
    });
});
