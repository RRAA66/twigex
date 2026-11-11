<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <input
        v-if="isAutoNumber"
        type="text"
        readonly
        :class="readonlyClass"
        :placeholder="autoNumberPlaceholder"
    />
    <input
        v-else-if="type === 'calculated' && variant === 'cell'"
        type="text"
        readonly
        :class="readonlyClass"
        :value="modelValue || ''"
        :placeholder="t('projects.app_builder.auto_number.placeholder')"
    />
    <input
        v-else-if="(type === 'number' || type === 'decimal') && variant === 'cell'"
        type="number"
        :step="type === 'decimal' ? '0.01' : '1'"
        :class="cellInputClass"
        v-model="localValue"
        :placeholder="field.placeholder || ''"
    />
    <AppLinkedPicker
        v-else-if="type === 'single-select' || type === 'multi-select'"
        :token="token"
        :linkedId="linkedId"
        :singleSelect="type === 'single-select'"
        v-model="localValue"
    />
    <FormDatePicker
        v-else-if="type === 'date' && inTable"
        v-model="localValue"
        :placeholder="field.placeholder || ''"
        :confirmLabel="t('common.button.add')"
        floating
        defaultToToday
    />
    <FormMasterLinkPicker
        v-else-if="type === 'master-link'"
        v-model="localValue"
        :tables="tables"
        :placeholder="field.placeholder || t('projects.form_view.placeholder.select_table')"
    />
    <input
        v-else-if="variant === 'cell'"
        :type="type === 'url' ? 'url' : 'text'"
        :class="cellInputClass"
        v-model="localValue"
        :placeholder="field.placeholder || ''"
    />
    <FormFieldInput
        v-else
        :type="type"
        :field="field"
        v-model="localValue"
        :token="token"
        :members="members"
        @filesSelected="(files) => $emit('filesSelected', files)"
    />
</template>

<script setup>
import { computed } from "vue";
import { t } from "@/i18n/index.js";
import AppLinkedPicker from "@/components/Projects/AppBuilder/AppLinkedPicker.vue";
import FormDatePicker from "@/components/Projects/FormDatePicker.vue";
import FormFieldInput from "@/components/Projects/FormFieldInput.vue";
import FormMasterLinkPicker from "@/components/Projects/FormMasterLinkPicker.vue";

// One field-type dispatch for an App Builder section, shared by the
// repeating-table cell, its detail row of non-column fields, and vertical
// mode — previously three separate, drifting copies across AppBuilderView.vue
// and PublicApp.vue. `date` goes through FormDatePicker with floating set
// (Teleport-based, so its popover escapes a clipping table cell) only when
// inTable is set; otherwise it falls through to FormFieldInput, which uses
// FormDatePicker without floating — a plain vertical layout doesn't need
// Teleport for it.
const props = defineProps({
    // Already-resolved field-rendering bucket from resolveSectionFieldType.
    type: { type: String, required: true },
    field: { type: Object, required: true },
    modelValue: { type: [String, Number, Boolean, Object, Array], default: null },
    // Auto-number is a per-section config flag, not a field type, so the
    // caller checks it and passes both of these rather than this component
    // reaching into a "section" prop shaped two different ways.
    isAutoNumber: { type: Boolean, default: false },
    autoNumberPlaceholder: { type: String, default: "" },
    linkedId: { type: String, default: "" },
    token: { type: String, default: "" },
    tables: { type: Array, default: () => [] },
    members: { type: Array, default: null },
    // 'cell': compact table-cell input, matching the rest of that row.
    // 'block': full-width labeled field, matching a vertical form layout.
    variant: { type: String, default: "block" },
    inTable: { type: Boolean, default: false },
});

const emit = defineEmits(["update:modelValue", "filesSelected"]);

const localValue = computed({
    get: () => props.modelValue,
    set: (v) => emit("update:modelValue", v),
});

// Matches Grid/InlineEditInput.vue's own cell input, minus the negative
// margins it uses to bleed into its row's hover outline — this one sits in a
// plain <td> with no sibling competing for the same space.
const CELL_INPUT_BASE_CLASS =
    "block w-full min-w-[60px] h-[34px] rounded-lg border-0 px-2 text-[13px] shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600";

const cellInputClass = computed(() => `${CELL_INPUT_BASE_CLASS} bg-white text-gray-900`);

const readonlyClass = computed(() =>
    props.variant === "cell"
        ? `${CELL_INPUT_BASE_CLASS} bg-gray-50 text-gray-400 cursor-not-allowed`
        : "block w-full rounded-md border border-gray-200 px-3 py-1.5 text-sm text-gray-400 bg-gray-50 cursor-not-allowed",
);
</script>
