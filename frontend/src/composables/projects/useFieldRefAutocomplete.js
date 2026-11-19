// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, nextTick, ref } from "vue";
import { fieldRefLabel } from "@/utils/projects/formulas";

// A [ that starts a field reference, with no closing ] yet: at the start of
// the text or anywhere before the caret, followed by whatever's been typed
// of the field's label so far.
const FIELD_REF_AT_CARET = /\[([^[\]]*)$/;

// A label that collides with another field's is inserted as
// [Label (internal_name)].
export function useFieldRefAutocomplete({ text, input, fields }) {
    const visible = ref(false);
    const query = ref("");
    const selected = ref(0);

    const entries = computed(() => {
        const q = query.value.toLowerCase();
        const all = fields.value || [];

        return all
            .map((header) => ({ header, label: fieldRefLabel(header, all) }))
            .filter((e) => e.label.toLowerCase().includes(q))
            .slice(0, 20);
    });

    function close() {
        visible.value = false;
        query.value = "";
    }

    function onInput() {
        const el = input();
        const caret = el?.selectionStart ?? text.value.length;
        const m = FIELD_REF_AT_CARET.exec(text.value.slice(0, caret));

        if (!m) {
            close();

            return;
        }

        if (!visible.value || query.value !== m[1]) selected.value = 0;
        query.value = m[1];
        visible.value = true;
    }

    function insert(entry) {
        const el = input();
        const caret = el?.selectionStart ?? text.value.length;
        const before = text.value.slice(0, caret);
        const start = before.lastIndexOf("[");

        if (start === -1) return;
        text.value = `${text.value.slice(0, start)}[${entry.label}]${text.value.slice(caret)}`;
        close();

        nextTick(() => {
            const pos = start + entry.label.length + 2;

            el?.focus();
            el?.setSelectionRange(pos, pos);
        });
    }

    function choose(entry) {
        if (entry) insert(entry);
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

    return {
        visible,
        query,
        selected,
        entries,
        onInput,
        close,
        choose,
        insert,
        move,
        chooseSelected,
    };
}
