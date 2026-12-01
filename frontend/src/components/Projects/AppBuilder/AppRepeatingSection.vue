<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="space-y-4">
        <div v-for="(row, rowIdx) in rows" :key="rowIdx" class="space-y-4">
            <div v-if="rowIdx > 0" class="flex items-center gap-x-2">
                <div class="flex-1 border-t border-dashed border-gray-200" />
                <button
                    type="button"
                    class="rounded text-xs text-gray-400 hover:text-red-600 focus-visible:outline focus-visible:outline-2 focus-visible:outline-indigo-600"
                    :aria-label="t('projects.app_builder.remove_row_n', { n: rowIdx + 1 })"
                    @click="emit('remove', rowIdx)"
                >
                    {{ t("projects.app_builder.remove_row") }}
                </button>
            </div>
            <AppSectionFields
                :section="section"
                :row="row"
                :row-idx="rowIdx"
                :errors="errors"
                :input-props="inputProps"
                :auto-number="autoNumber"
                @update="(field, value) => emit('update', rowIdx, field, value)"
            />
        </div>

        <AppAddRowButton :accent-color="accentColor" @click="emit('add')" />
        <AppTotals v-if="totals.length" :items="totals" />
    </div>
</template>

<script setup>
import { computed } from "vue";
import { t } from "@/i18n/index.js";
import { sectionTotalItems } from "@/utils/projects/appSectionSync";
import AppAddRowButton from "@/components/Projects/AppBuilder/AppAddRowButton.vue";
import AppSectionFields from "@/components/Projects/AppBuilder/AppSectionFields.vue";
import AppTotals from "@/components/Projects/AppBuilder/AppTotals.vue";

const props = defineProps({
    section: { type: Object, required: true },
    rows: { type: Array, default: () => [] },
    errors: { type: Object, default: () => ({}) },
    inputProps: { type: Object, default: () => ({}) },
    autoNumber: { type: Object, default: null },
    accentColor: { type: String, required: true },
    // Columns the app adds up into a total of its own, shown there instead.
    summed: { type: Set, default: () => new Set() },
});

const emit = defineEmits(["update", "add", "remove"]);

const totals = computed(() =>
    sectionTotalItems({ [props.section.id]: props.rows }, props.section, props.summed),
);
</script>
