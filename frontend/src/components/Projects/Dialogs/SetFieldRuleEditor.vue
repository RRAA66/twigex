<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="space-y-2 rounded-md border border-gray-200 p-3">
        <div class="flex items-center gap-x-2">
            <BaseSelect
                class="min-w-0 flex-1"
                :model-value="rule.field"
                hide-label
                :label="t('projects.table_rules.set_target')"
                :placeholder="t('projects.table_rules.set_target')"
                :options="targetOptions"
                @update:model-value="emit('update', { ...rule, field: $event })"
            />
            <button
                type="button"
                class="text-xs text-gray-500 hover:text-red-600"
                @click="emit('remove')"
            >
                {{ t("projects.table_rules.remove") }}
            </button>
        </div>
        <div class="relative">
            <label :for="`${id}-formula`" class="sr-only">
                {{ t("projects.table_rules.set_formula") }}
            </label>
            <textarea
                :id="`${id}-formula`"
                ref="input"
                :value="rule.source"
                rows="2"
                class="block w-full rounded-md border-0 py-1.5 font-mono text-sm text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 focus:ring-2 focus:ring-indigo-600"
                :placeholder="t('projects.table_rules.set_formula_placeholder')"
                @input="onInput"
                @keydown.down.prevent="fieldRefs.move(1)"
                @keydown.up.prevent="fieldRefs.move(-1)"
                @keydown.enter.prevent="fieldRefs.chooseSelected()"
                @keydown.tab="(e) => fieldRefs.chooseSelected() && e.preventDefault()"
                @keydown.esc="fieldRefs.close"
            />
            <ul
                v-if="fieldRefs.visible.value && fieldRefs.entries.value.length"
                class="absolute z-10 mt-1 max-h-48 w-full overflow-auto rounded-md bg-white py-1 text-sm shadow-lg ring-1 ring-black ring-opacity-5"
            >
                <li
                    v-for="(entry, index) in fieldRefs.entries.value"
                    :key="entry.label"
                    class="cursor-pointer select-none px-3 py-1.5"
                    :class="
                        index === fieldRefs.selected.value
                            ? 'bg-indigo-600 text-white'
                            : 'text-gray-900'
                    "
                    @mousedown.prevent.stop="fieldRefs.choose(entry)"
                    @mouseenter="fieldRefs.selected.value = index"
                >
                    {{ entry.label }}
                </li>
            </ul>
        </div>
        <p v-if="error" class="text-xs text-red-600" role="alert">
            {{ t(error.key, error.params) }}
        </p>
        <p v-else class="text-xs text-gray-500">{{ t("projects.table_rules.set_hint") }}</p>
        <BaseButton
            variant="secondary"
            size="small"
            :is-disabled="!rule.field || !rule.source?.trim() || !!error"
            :is-loading="previewing"
            data-test="set-preview-button"
            @click="loadPreview"
        >
            {{ t("projects.table_rules.set_preview") }}
        </BaseButton>
        <ul v-if="!error && preview.length" class="text-xs text-gray-600" data-test="set-preview">
            <li v-for="row in preview" :key="row.id">
                {{
                    t("projects.table_rules.set_preview_row", {
                        name: row.name || "—",
                        day: row.day || "—",
                    })
                }}
            </li>
        </ul>
    </div>
</template>

<script setup>
import { computed, ref, toRef, useId } from "vue";
import { t } from "@/i18n/index.js";
import BaseButton from "@/components/BaseButton.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import { useFieldRefAutocomplete } from "@/composables/projects/useFieldRefAutocomplete";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { validateExpression } from "@/utils/projects/expressionParser";
import { expressionWithIds, headerKey } from "@/utils/projects/formulas";

// One "set a date" rule: the built-in date it sets and the formula, written
// with field labels, that gives the day.
const props = defineProps({
    rule: { type: Object, required: true },
    fields: { type: Array, default: () => [] },
    workspaceId: { type: String, required: true },
    tableId: { type: String, required: true },
});

const emit = defineEmits(["update", "remove"]);

const id = useId();
const input = ref(null);
const source = computed({
    get: () => props.rule.source,
    set: (value) => emit("update", { ...props.rule, source: value }),
});
const fieldRefs = useFieldRefAutocomplete({
    text: source,
    input: () => input.value,
    fields: toRef(props, "fields"),
});

const targetOptions = ["start_date", "due_date"].map((value) => ({
    value,
    label: t.value(`projects.grid_view.${value}`),
}));

const withIds = computed(() => expressionWithIds(props.rule.source || "", props.fields));
const error = computed(() => {
    if (!props.rule.source?.trim()) return null;
    const checked = validateExpression(withIds.value, (ref) =>
        props.fields.some((f) => headerKey(f) === ref.trim()),
    );

    return checked.ok ? null : checked.error;
});
// The server works the rule out for the table's first rows, as a save will.
const preview = ref([]);
const previewing = ref(false);

async function loadPreview() {
    previewing.value = true;
    try {
        const res = await appService.previewSetField(props.workspaceId, props.tableId, {
            field: props.rule.field,
            formula: { type: "expression", source: withIds.value },
        });

        preview.value = res.data || [];
    } catch (err) {
        useAlertStore().showError(extractErrorMessage(err));
    } finally {
        previewing.value = false;
    }
}

function onInput(event) {
    source.value = event.target.value;
    preview.value = [];
    fieldRefs.onInput(event);
}
</script>
