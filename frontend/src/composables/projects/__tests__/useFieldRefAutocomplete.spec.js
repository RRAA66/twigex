// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { nextTick, ref } from "vue";
import { useFieldRefAutocomplete } from "../useFieldRefAutocomplete";

const qty = { name: "qty", display_name: "Qty" };
const price = { name: "price", display_name: "Price" };
const priceUsd = { name: "price_usd", display_name: "Price" };

function setup(initialFields = [qty, price]) {
    const text = ref("");
    const el = { selectionStart: 0, focus: vi.fn(), setSelectionRange: vi.fn() };
    const fields = ref(initialFields);
    const a = useFieldRefAutocomplete({ text, input: () => el, fields });
    const type = (value, caret = value.length) => {
        text.value = value;
        el.selectionStart = caret;
        a.onInput();
    };

    return { a, text, el, fields, type };
}

describe("useFieldRefAutocomplete", () => {
    it("opens on an unclosed [ and lists matching fields", () => {
        const { a, type } = setup();

        type("[Q");

        expect(a.visible.value).toBe(true);
        expect(a.query.value).toBe("Q");
        expect(a.entries.value.map((e) => e.label)).toEqual(["Qty"]);
    });

    it("closes once the bracket is closed", () => {
        const { a, type } = setup();

        type("[Qty]");

        expect(a.visible.value).toBe(false);
    });

    it("lists every field when the bracket is empty", () => {
        const { a, type } = setup();

        type("[");

        expect(a.entries.value.map((e) => e.label)).toEqual(["Qty", "Price"]);
    });

    it("disambiguates colliding display labels in the suggestion list", () => {
        const { a, type } = setup([price, priceUsd, qty]);

        type("[Price");

        expect(a.entries.value.map((e) => e.label)).toEqual(["Price (price)", "Price (price_usd)"]);
    });

    it("insert replaces the typed reference with [Label] and closes the list", () => {
        const { a, text, type } = setup();

        type("Total: [Q");
        a.insert(a.entries.value[0]);

        expect(text.value).toBe("Total: [Qty]");
        expect(a.visible.value).toBe(false);
    });

    it("insert keeps text after the caret", async () => {
        const { a, text, el, type } = setup();

        type("[Q] + 1", 2); // caret right after "[Q"
        a.insert(a.entries.value[0]);
        await nextTick();

        expect(text.value).toBe("[Qty]] + 1");
        expect(el.setSelectionRange).toHaveBeenCalled();
    });

    it("move wraps around the entry list", () => {
        const { a, type } = setup();

        type("[");
        expect(a.entries.value.length).toBe(2);
        a.move(-1);
        expect(a.selected.value).toBe(1);
        a.move(1);
        expect(a.selected.value).toBe(0);
    });

    it("chooseSelected inserts the highlighted entry and reports it did", () => {
        const { a, text, type } = setup();

        type("[Qt");
        const chose = a.chooseSelected();

        expect(chose).toBe(true);
        expect(text.value).toBe("[Qty]");
    });

    it("chooseSelected reports false when the list isn't open", () => {
        const { a } = setup();

        expect(a.chooseSelected()).toBe(false);
    });
});
