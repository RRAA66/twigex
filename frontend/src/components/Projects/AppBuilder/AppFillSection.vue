<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <section class="space-y-4 py-6 first:pt-0 last:pb-0" :aria-labelledby="headingId">
        <div class="flex items-center gap-x-2">
            <h2 :id="headingId" class="text-base font-semibold text-gray-900">
                {{ section.name }}
            </h2>
            <span
                class="rounded-full px-2 py-0.5 text-xs font-medium"
                :class="BADGE_CLASSES[section.section_type] || BADGE_CLASSES.list"
            >
                {{ t(`projects.app_builder.section_type.${section.section_type}`) }}
            </span>
        </div>

        <AppListSection
            v-if="section.section_type === 'list'"
            :token="token"
            :section-id="section.id"
            :selected="selected"
            :disabled="disabled"
            @toggle="emit('toggleLink', $event)"
        />
        <AppRepeatingTable
            v-else-if="section.section_type === 'repeating' && section.display_mode === 'table'"
            v-bind="rowsProps"
            :resizable="resizable"
            @update="forwardUpdate"
            @add="emit('addRow')"
            @remove="emit('removeRow', $event)"
            @resize="(name, width) => emit('resize', name, width)"
        />
        <AppRepeatingSection
            v-else-if="section.section_type === 'repeating'"
            v-bind="rowsProps"
            @update="forwardUpdate"
            @add="emit('addRow')"
            @remove="emit('removeRow', $event)"
        />
        <AppSectionFields
            v-else-if="rows[0]"
            :section="section"
            :row="rows[0]"
            :errors="errors"
            :input-props="inputProps"
            :auto-number="autoNumber"
            @update="(field, value) => forwardUpdate(0, field, value)"
        />
    </section>
</template>

<script setup>
import { computed, useId } from "vue";
import { t } from "@/i18n/index.js";
import AppListSection from "@/components/Projects/AppBuilder/AppListSection.vue";
import AppRepeatingSection from "@/components/Projects/AppBuilder/AppRepeatingSection.vue";
import AppRepeatingTable from "@/components/Projects/AppBuilder/AppRepeatingTable.vue";
import AppSectionFields from "@/components/Projects/AppBuilder/AppSectionFields.vue";

const BADGE_CLASSES = {
    form: "bg-indigo-50 text-indigo-700",
    repeating: "bg-amber-50 text-amber-700",
    list: "bg-gray-100 text-gray-600",
};

const props = defineProps({
    section: { type: Object, required: true },
    rows: { type: Array, default: () => [] },
    token: { type: String, default: "" },
    selected: { type: Set, default: null },
    errors: { type: Object, default: () => ({}) },
    inputProps: { type: Object, default: () => ({}) },
    autoNumber: { type: Object, default: null },
    accentColor: { type: String, required: true },
    disabled: { type: Boolean, default: false },
    resizable: { type: Boolean, default: false },
});

const emit = defineEmits(["update", "addRow", "removeRow", "toggleLink", "resize"]);

const headingId = useId();

const rowsProps = computed(() => ({
    section: props.section,
    rows: props.rows,
    errors: props.errors,
    inputProps: props.inputProps,
    autoNumber: props.autoNumber,
    accentColor: props.accentColor,
}));

function forwardUpdate(rowIdx, field, value) {
    emit("update", rowIdx, field, value);
}
</script>
