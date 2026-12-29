<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="border-b border-gray-100 last:border-b-0">
        <div class="flex items-center justify-between gap-x-3 px-4 py-2 hover:bg-gray-50">
            <div class="flex min-w-0 flex-1 items-center gap-x-1.5">
                <Bars2Icon
                    class="app-field-drag-handle h-4 w-4 shrink-0 cursor-grab text-gray-300"
                    aria-hidden="true"
                />
                <button
                    type="button"
                    class="flex min-w-0 flex-1 select-none items-center gap-x-1.5 rounded text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-indigo-600"
                    :aria-expanded="expanded"
                    :aria-controls="`${id}-settings`"
                    @click="expanded = !expanded"
                >
                    <ChevronRightIcon
                        :class="[
                            'h-3 w-3 shrink-0 text-gray-400 transition-transform',
                            expanded ? 'rotate-90' : '',
                        ]"
                        aria-hidden="true"
                    />
                    <span
                        :class="[
                            'truncate text-sm',
                            field.visible ? 'text-gray-700' : 'text-gray-300 line-through',
                        ]"
                    >
                        {{ field.label || field.displayName || field.name }}
                    </span>
                    <span v-if="field.required" class="shrink-0 text-xs text-red-400">*</span>
                    <span v-if="halfWidth" class="shrink-0 text-xs text-indigo-400">
                        {{ t(`projects.app_builder.field.col_${field.columnWidth}_short`) }}
                    </span>
                </button>
            </div>
            <ToggleSwitch
                :model-value="field.visible"
                :sr-label="t('projects.app_builder.field.visible')"
                @update:model-value="emit('update', { visible: $event })"
            />
        </div>

        <div
            v-if="expanded"
            :id="`${id}-settings`"
            class="grid grid-cols-2 gap-3 border-t border-gray-200 bg-gray-50 p-4"
        >
            <p v-if="field.setFormula || ruleText" class="col-span-2 text-xs text-gray-500">
                {{ ruleText }} {{ t("projects.app_builder.field.set_by_table") }}
            </p>
            <p
                v-if="isNameField && !field.visible && nameFillError && !ruleText"
                class="col-span-2 text-xs text-red-600"
                role="alert"
            >
                {{ t("projects.app_builder.field.name_fill_error") }}
            </p>
            <div class="col-span-2">
                <label :for="`${id}-label`" :class="labelClass">
                    {{ t("projects.app_builder.field.label") }}
                </label>
                <input
                    :id="`${id}-label`"
                    :value="field.label"
                    type="text"
                    :class="inputClass"
                    :placeholder="field.displayName || field.name"
                    @input="emit('update', { label: $event.target.value })"
                />
            </div>
            <div class="col-span-2">
                <label :for="`${id}-placeholder`" :class="labelClass">
                    {{ t("projects.app_builder.field.placeholder") }}
                </label>
                <input
                    :id="`${id}-placeholder`"
                    :value="field.placeholder"
                    type="text"
                    :class="inputClass"
                    @input="emit('update', { placeholder: $event.target.value })"
                />
            </div>
            <BaseSelect
                :model-value="field.columnWidth"
                :label="t('projects.app_builder.field.column')"
                :options="columnOptions"
                @update:model-value="emit('update', { columnWidth: $event })"
            />
            <div v-if="!isNameField && !isCalculated" class="flex items-end pb-1.5">
                <BaseCheckbox
                    :model-value="!!field.required"
                    :label="t('projects.app_builder.field.required')"
                    @update:model-value="emit('update', { required: $event })"
                />
            </div>
            <BaseSelect
                v-if="isDate"
                :model-value="field.defaultValue || ''"
                :label="t('projects.app_builder.field.default_value')"
                :options="defaultOptions"
                @update:model-value="emit('update', { defaultValue: $event })"
            />
            <div v-if="inTable" class="col-span-2">
                <BaseCheckbox
                    :model-value="field.tableColumn !== false"
                    :label="t('projects.app_builder.field.table_column')"
                    :description="t('projects.app_builder.field.table_column_hint')"
                    @update:model-value="emit('update', { tableColumn: $event })"
                />
            </div>
            <AppFieldConditions
                v-if="!isNameField"
                class="col-span-2"
                :field="field"
                :fields="section.fields"
                :workspace-id="section.workspace_id || section.workspaceId || workspaceId"
                :table-id="section.tableId"
                @update="emit('update', { visibilityRule: $event })"
            />
        </div>
    </div>
</template>

<script setup>
import { computed, ref, useId, watch } from "vue";
import { Bars2Icon, ChevronRightIcon } from "@heroicons/vue/24/outline";
import { t } from "@/i18n/index.js";
import BaseCheckbox from "@/components/BaseCheckbox.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import ToggleSwitch from "@/components/ToggleSwitch.vue";
import AppFieldConditions from "@/components/Projects/AppBuilder/AppFieldConditions.vue";
import { formatAutoNumberPreview } from "@/utils/projects/appSectionSync";

const props = defineProps({
    field: {
        type: Object,
        required: true,
    },
    section: {
        type: Object,
        required: true,
    },
    sections: {
        type: Array,
        default: () => [],
    },
    workspaceId: {
        type: String,
        required: true,
    },
    expand: {
        type: Boolean,
        default: false,
    },
    nameFillError: {
        type: Boolean,
        default: false,
    },
});

const emit = defineEmits(["update"]);

const id = useId();

const labelClass = "block text-sm font-medium leading-6 text-gray-900";
const inputClass =
    "mt-2 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6";

const expanded = ref(false);

const isNameField = computed(() => props.field.name === "name");

const isCalculated = computed(() => props.field.fieldType === "calculations");

const halfWidth = computed(() => ["left", "right"].includes(props.field.columnWidth));

const inTable = computed(
    () => props.section.sectionType === "repeating" && props.section.displayMode === "table",
);

const columnOptions = computed(() =>
    ["full", "left", "right"].map((value) => ({
        value,
        label: t.value(`projects.app_builder.field.col_${value}`),
    })),
);

const isDate = computed(() => ["date", "default_date"].includes(props.field.fieldType));

const defaultOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.field.default_none") },
    { value: "today", label: t.value("projects.app_builder.field.default_today") },
]);

function labelOf(fields, name) {
    const f = (fields || []).find((x) => x.name === name);

    return f?.label || f?.name || name;
}

// The table's rule for this field, as the app shows it.
const ruleText = computed(() => {
    const { field, section } = props;

    if (field.name === section.autoNumberField) {
        return t.value("projects.app_builder.field.rule_number", {
            value: formatAutoNumberPreview(section.autoNumberPrefix, section.autoNumberPadding),
        });
    }

    const total = (section.aggregationRules || []).find((r) => r.target_field === field.name);

    if (total) {
        const lines = props.sections.find((s) => s.id === total.source_section_id);

        return t.value("projects.app_builder.field.rule_total", {
            op: t.value(`projects.app_builder.field.agg_op_${total.op.toLowerCase()}`),
            field: labelOf(lines?.fields, total.source_field),
        });
    }

    if (field.fetchFromField) {
        return t.value("projects.app_builder.field.rule_fetch", {
            link: labelOf(section.fields, field.fetchFromField),
            col: field.fetchFromCol,
        });
    }

    if (isNameField.value && section.nameFillField) {
        return t.value("projects.app_builder.field.rule_name", {
            field: labelOf(section.fields, section.nameFillField),
        });
    }

    return "";
});

watch(
    () => props.expand,
    (expand) => {
        if (expand) expanded.value = true;
    },
    { immediate: true },
);
</script>
