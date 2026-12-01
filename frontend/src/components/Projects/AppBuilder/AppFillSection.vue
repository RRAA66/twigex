<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <section class="space-y-4 py-6 first:pt-0 last:pb-0" :aria-labelledby="headingId">
        <h2 :id="headingId" class="text-base font-semibold text-gray-900">
            {{ section.name }}
        </h2>

        <AppListSection
            v-if="section.section_type === 'list'"
            :token="token"
            :section-id="section.id"
            :selected="selected"
            :disabled="disabled"
            @toggle="emit('toggleLink', $event)"
        />
        <AppRepeatingTable
            v-else-if="
                section.section_type === 'repeating' && section.display_mode === 'table' && !narrow
            "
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
        <AppTotals v-if="totals.length" :items="totals" summary />
    </section>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, useId } from "vue";
import AppListSection from "@/components/Projects/AppBuilder/AppListSection.vue";
import AppRepeatingSection from "@/components/Projects/AppBuilder/AppRepeatingSection.vue";
import AppRepeatingTable from "@/components/Projects/AppBuilder/AppRepeatingTable.vue";
import AppSectionFields from "@/components/Projects/AppBuilder/AppSectionFields.vue";
import AppTotals from "@/components/Projects/AppBuilder/AppTotals.vue";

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
    // The app's totals worked out from this section's rows.
    totals: { type: Array, default: () => [] },
    // Columns already added up into one of those totals.
    summed: { type: Set, default: () => new Set() },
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
    summed: props.summed,
}));

// A phone has no room for a table's columns, so its rows stack as cards.
const narrow = ref(false);
let narrowQuery = null;

function onWidthChange(event) {
    narrow.value = event.matches;
}

onMounted(() => {
    if (!window.matchMedia) return;
    narrowQuery = window.matchMedia("(max-width: 639px)");
    narrow.value = narrowQuery.matches;
    narrowQuery.addEventListener("change", onWidthChange);
});

onBeforeUnmount(() => narrowQuery?.removeEventListener("change", onWidthChange));

function forwardUpdate(rowIdx, field, value) {
    emit("update", rowIdx, field, value);
}
</script>
