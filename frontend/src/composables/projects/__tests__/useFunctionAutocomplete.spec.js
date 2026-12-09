// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { ref } from "vue";
import { EXPRESSION_FUNCTIONS } from "@/constants/expressionFunctions";
import { expressionFunctionNames } from "@/utils/projects/expressionParser";
import { useFunctionAutocomplete } from "../useFunctionAutocomplete";

function typed(source) {
    const text = ref(source);
    const el = { selectionStart: source.length, focus() {}, setSelectionRange() {} };
    const complete = useFunctionAutocomplete({ text, input: () => el });

    complete.onInput();

    return { text, complete };
}

describe("the function list of the formula editor", () => {
    it("names every function the evaluator has, and no other", () => {
        const listed = EXPRESSION_FUNCTIONS.map((f) => f.name).sort();

        expect(listed).toEqual(expressionFunctionNames().sort());
    });

    it("gives each a signature that starts with its name and a description", () => {
        for (const f of EXPRESSION_FUNCTIONS) {
            expect(f.sig.startsWith(`${f.name}(`)).toBe(true);
            expect(f.desc.length).toBeGreaterThan(0);
        }
    });
});

describe("useFunctionAutocomplete", () => {
    it("offers the functions that start as the word typed, in any case", () => {
        const { complete } = typed("1 + reg");

        expect(complete.visible.value).toBe(true);
        expect(complete.entries.value.map((f) => f.name)).toEqual([
            "REGEX_MATCH",
            "REGEX_EXTRACT",
            "REGEX_REPLACE",
        ]);
    });

    it("offers nothing inside a field reference, a text, or after a digit", () => {
        expect(typed("[Unit pri").complete.visible.value).toBe(false);
        expect(typed('IF([a], "ro').complete.visible.value).toBe(false);
        expect(typed("12ro").complete.visible.value).toBe(false);
        expect(typed("1 + ").complete.visible.value).toBe(false);
    });

    it("offers nothing for a word that is no function's start", () => {
        expect(typed("zzz").complete.entries.value).toEqual([]);
    });

    it("inserts the name and an opening bracket in place of the word", () => {
        const { text, complete } = typed("ROUND(1) + trun");

        complete.chooseSelected();

        expect(text.value).toBe("ROUND(1) + TRUNC(");
        expect(complete.visible.value).toBe(false);
    });

    it("moves through the entries and wraps", () => {
        const { complete } = typed("is");

        expect(complete.entries.value.length).toBeGreaterThan(2);
        complete.move(-1);
        expect(complete.selected.value).toBe(complete.entries.value.length - 1);
        complete.move(1);
        expect(complete.selected.value).toBe(0);
    });

    it("takes no Enter when nothing is offered", () => {
        expect(typed("1 + ").complete.chooseSelected()).toBe(false);
    });
});
