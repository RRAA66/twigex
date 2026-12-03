<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="space-y-3 border-b border-gray-200 bg-gray-50 px-4 py-3">
        <div class="flex items-center justify-between gap-x-3">
            <p class="text-xs text-gray-500">
                {{ t(`projects.app_builder.section_type.${section.sectionType}_desc`) }}
            </p>
            <BaseSelect
                v-if="section.views?.length"
                class="w-56 shrink-0"
                model-value=""
                :label="t('projects.app_builder.section.view_label')"
                hide-label
                :options="viewOptions"
                @update:model-value="applyView"
            />
        </div>

        <div
            v-if="section.sectionType === 'repeating'"
            class="flex items-center gap-x-2"
            role="group"
            :aria-labelledby="`${id}-layout`"
        >
            <span :id="`${id}-layout`" class="text-sm font-medium text-gray-900">
                {{ t("projects.app_builder.auto_number.layout") }}
            </span>
            <button
                v-for="mode in ['vertical', 'table']"
                :key="mode"
                type="button"
                :aria-pressed="displayMode === mode"
                :class="[
                    displayMode === mode
                        ? 'bg-indigo-50 text-indigo-700'
                        : 'text-gray-500 hover:text-gray-700',
                    'rounded-md px-3 py-1.5 text-sm font-medium',
                ]"
                @click="emit('update', { displayMode: mode })"
            >
                {{ t(`projects.app_builder.auto_number.${mode}`) }}
            </button>
        </div>

        <p v-if="section.rules_from_table" class="text-xs text-gray-500">
            {{ t("projects.app_builder.table_rules_note") }}
        </p>
        <fieldset
            v-if="section.sectionType === 'form'"
            class="min-w-0 space-y-3"
            :disabled="section.rules_from_table"
        >
            <BaseCheckbox
                :model-value="section.autoNumberEnabled"
                :label="t('projects.app_builder.auto_number.enabled')"
                @update:model-value="emit('update', { autoNumberEnabled: $event })"
            />
            <div v-if="section.autoNumberEnabled" class="grid grid-cols-3 items-end gap-3">
                <BaseSelect
                    :model-value="section.autoNumberField || ''"
                    :label="t('projects.app_builder.auto_number.field_label')"
                    :options="fieldOptions"
                    @update:model-value="emit('update', { autoNumberField: $event })"
                />
                <div>
                    <label :for="`${id}-prefix`" :class="labelClass">
                        {{ t("projects.app_builder.auto_number.prefix_label") }}
                    </label>
                    <input
                        :id="`${id}-prefix`"
                        :value="section.autoNumberPrefix || ''"
                        type="text"
                        :class="inputClass"
                        :placeholder="t('projects.app_builder.auto_number.prefix_placeholder')"
                        @input="emit('update', { autoNumberPrefix: $event.target.value })"
                    />
                </div>
                <BaseSelect
                    :model-value="section.autoNumberPadding || 4"
                    :label="t('projects.app_builder.auto_number.padding_label')"
                    :options="paddingOptions"
                    @update:model-value="emit('update', { autoNumberPadding: Number($event) })"
                />
                <p v-if="section.autoNumberField" class="col-span-3 text-xs text-gray-500">
                    {{
                        t("projects.app_builder.auto_number.preview", {
                            value: formatAutoNumberPreview(
                                section.autoNumberPrefix,
                                section.autoNumberPadding,
                            ),
                        })
                    }}
                </p>
            </div>
        </fieldset>
    </div>
</template>

<script setup>
import { computed, useId } from "vue";
import { t } from "@/i18n/index.js";
import BaseCheckbox from "@/components/BaseCheckbox.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import { formatAutoNumberPreview } from "@/utils/projects/appSectionSync";

const props = defineProps({
    section: {
        type: Object,
        required: true,
    },
});

const emit = defineEmits(["update", "applyView"]);

const id = useId();

const labelClass = "block text-sm font-medium leading-6 text-gray-900";
const inputClass =
    "mt-2 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 disabled:bg-gray-50 disabled:text-gray-500 sm:text-sm sm:leading-6";

// Built-in columns have their own meaning, so only a plain text column can
// carry the number.
const reservedFields = ["name", "status", "assignee", "start_date", "due_date", "description"];

const displayMode = computed(() => props.section.displayMode || "vertical");

const viewOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.view_inherit_placeholder") },
    ...props.section.views.map((v) => ({ value: v.id, label: v.name })),
]);

const fieldOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.auto_number.field_placeholder") },
    ...props.section.fields
        .filter((f) => !reservedFields.includes(f.name) && (!f.fieldType || f.fieldType === "text"))
        .map((f) => ({ value: f.name, label: f.label || f.name })),
]);

const paddingOptions = computed(() =>
    [3, 4, 5, 6].map((n) => ({
        value: n,
        label: t.value("projects.app_builder.auto_number.digits", { n }),
    })),
);

function applyView(viewId) {
    const view = props.section.views.find((v) => v.id === viewId);

    if (view?.order?.length) emit("applyView", view.order);
}
</script>
