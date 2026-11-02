// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, nextTick, ref } from "vue";
import { fieldRefLabel } from "@/utils/projects/formulas";

// A [ that starts a field reference, with no closing ] yet: at the start of
// the text or anywhere before the caret, followed by whatever's been typed
// of the field's label so far.
const FIELD_REF_AT_CARET = /\[([^[\]]*)$/;

// useFieldRefAutocomplete is the list of fields an Advanced formula's [
// offers while typing: every field whose label contains what follows the [,
// read from the table's own header list (no fetch — it's already in memory).
// Choosing one puts its [Label] (or [Label (internal_name)] when the label
// collides with another field's) in place of what was typed.
//
// text is the box's text, input returns its element, and fields is the
// table's header list (a ref/computed), the same one the formula's resolver
// needs to turn a chosen label back into a field at evaluation time.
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

    // onInput looks before the cursor for a field reference being typed, and
    // opens or closes the list to match.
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

    // insert puts [Label] in place of the reference being typed, and leaves
    // the cursor just after the closing bracket.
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

    // chooseSelected takes the highlighted entry when the list is open, and
    // reports whether it did, so Enter/Tab can fall back to their usual job.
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
