// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, nextTick, ref } from "vue";
import { EXPRESSION_FUNCTIONS } from "@/constants/expressionFunctions";

// The start of a function name right before the caret: not part of a longer
// word, and not inside a [field reference] or a quoted text.
const NAME_AT_CARET = /(?:^|[^A-Za-z0-9_])([A-Za-z_][A-Za-z0-9_]*)$/;
const MAX_ENTRIES = 8;

function insideFieldOrText(before) {
    if (before.lastIndexOf("[") > before.lastIndexOf("]")) return true;

    return ["'", '"'].some((quote) => before.split(quote).length % 2 === 0);
}

// Suggests the functions whose names start as the word being typed, the way
// useFieldRefAutocomplete suggests fields after a [.
export function useFunctionAutocomplete({ text, input }) {
    const visible = ref(false);
    const prefix = ref("");
    const selected = ref(0);

    const entries = computed(() => {
        const p = prefix.value.toUpperCase();

        if (!p) return [];

        return EXPRESSION_FUNCTIONS.filter((f) => f.name.startsWith(p)).slice(0, MAX_ENTRIES);
    });

    function close() {
        visible.value = false;
        prefix.value = "";
    }

    function onInput() {
        const caret = input()?.selectionStart ?? text.value.length;
        const before = text.value.slice(0, caret);
        const m = insideFieldOrText(before) ? null : NAME_AT_CARET.exec(before);

        if (!m) {
            close();

            return;
        }

        if (!visible.value || prefix.value !== m[1]) selected.value = 0;
        prefix.value = m[1];
        visible.value = true;
    }

    function choose(entry) {
        if (!entry) return;
        const el = input();
        const caret = el?.selectionStart ?? text.value.length;
        const start = caret - prefix.value.length;
        const after = text.value.slice(caret);
        const open = after.startsWith("(") ? "" : "(";

        text.value = `${text.value.slice(0, start)}${entry.name}${open}${after}`;
        close();

        nextTick(() => {
            const pos = start + entry.name.length + 1;

            el?.focus();
            el?.setSelectionRange(pos, pos);
        });
    }

    function move(direction) {
        const n = entries.value.length;

        if (n) selected.value = (selected.value + direction + n) % n;
    }

    // Reports whether it took one, so Enter and Tab can fall back to their
    // usual job.
    function chooseSelected() {
        if (!visible.value || entries.value.length === 0) return false;
        choose(entries.value[selected.value]);

        return true;
    }

    return { visible, selected, entries, onInput, close, choose, move, chooseSelected };
}
