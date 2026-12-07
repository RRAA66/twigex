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

        <p
            v-if="section.sectionType === 'form' && section.autoNumberEnabled"
            class="text-xs text-gray-500"
        >
            {{
                t("projects.app_builder.auto_number.read_only", {
                    field: fieldLabel,
                    value: formatAutoNumberPreview(
                        section.autoNumberPrefix,
                        section.autoNumberPadding,
                    ),
                })
            }}
            {{ t("projects.app_builder.field.set_by_table") }}
        </p>
    </div>
</template>

<script setup>
import { computed, useId } from "vue";
import { t } from "@/i18n/index.js";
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

const displayMode = computed(() => props.section.displayMode || "vertical");

const viewOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.view_inherit_placeholder") },
    ...props.section.views.map((v) => ({ value: v.id, label: v.name })),
]);

const fieldLabel = computed(() => {
    const f = props.section.fields.find((x) => x.name === props.section.autoNumberField);

    return f?.label || f?.name || props.section.autoNumberField;
});

function applyView(viewId) {
    const view = props.section.views.find((v) => v.id === viewId);

    if (view?.order?.length) emit("applyView", view.order);
}
</script>
