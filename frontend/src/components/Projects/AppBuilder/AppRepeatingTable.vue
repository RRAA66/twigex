<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="space-y-4">
        <div class="overflow-x-auto rounded-lg ring-1 ring-gray-200">
            <table
                class="min-w-full table-fixed divide-y divide-gray-200"
                :style="{ width: `${tableWidth}px` }"
                :data-section-id="section.id"
            >
                <thead class="bg-gray-50">
                    <tr>
                        <th
                            v-for="field in columns"
                            :key="field.header_name"
                            scope="col"
                            :data-column-name="field.header_name"
                            :style="widthStyle(field)"
                            class="relative whitespace-nowrap px-2 py-2 text-left text-xs font-semibold text-gray-900"
                        >
                            {{ appFieldLabel(field, t) }}
                            <span v-if="field.required" class="text-red-500">*</span>
                            <button
                                v-if="resizable"
                                type="button"
                                class="group absolute inset-y-0 right-0 z-10 flex w-2 cursor-col-resize items-center justify-center focus:outline-none"
                                :aria-label="
                                    t('projects.app_builder.resize_column', {
                                        name: appFieldLabel(field, t),
                                    })
                                "
                                @mousedown.prevent="onDragStart(field, $event)"
                                @keydown.left.prevent="nudge(field, -RESIZE_STEP)"
                                @keydown.right.prevent="nudge(field, RESIZE_STEP)"
                            >
                                <span
                                    class="h-[calc(100%-8px)] w-0.5 rounded-full bg-gray-300 transition-colors group-hover:bg-indigo-500 group-focus-visible:bg-indigo-500 group-active:bg-indigo-500"
                                />
                            </button>
                        </th>
                        <th scope="col" class="sticky right-0 w-9 bg-gray-50 px-2 py-2">
                            <span class="sr-only">{{ t("projects.app_builder.row_actions") }}</span>
                        </th>
                    </tr>
                </thead>
                <tbody class="divide-y divide-gray-200 bg-white">
                    <template v-for="(row, rowIdx) in rows" :key="rowIdx">
                        <tr>
                            <td
                                v-for="field in columns"
                                :key="field.header_name"
                                :data-column-name="field.header_name"
                                :style="widthStyle(field)"
                                class="overflow-hidden px-2 py-2 align-top"
                            >
                                <AppSectionFieldInput
                                    v-if="isFieldVisible(field, row, section.fields)"
                                    v-bind="inputProps"
                                    :field="field"
                                    :auto-number-text="autoNumberText(autoNumber, field, true)"
                                    cell
                                    :error="errors[`${section.id}.${rowIdx}.${field.header_name}`]"
                                    :model-value="row[field.header_name]"
                                    @update:model-value="emit('update', rowIdx, field, $event)"
                                />
                            </td>
                            <td
                                class="sticky right-0 w-9 bg-white px-2 py-2 text-center align-middle"
                            >
                                <button
                                    type="button"
                                    class="rounded p-0.5 text-gray-400 hover:text-red-600 focus-visible:outline focus-visible:outline-2 focus-visible:outline-indigo-600"
                                    :aria-label="
                                        t('projects.app_builder.remove_row_n', { n: rowIdx + 1 })
                                    "
                                    @click="emit('remove', rowIdx)"
                                >
                                    <XMarkIcon class="h-4 w-4" aria-hidden="true" />
                                </button>
                            </td>
                        </tr>
                        <tr v-if="hasDetail">
                            <td :colspan="columns.length + 1" class="bg-gray-50 px-4 py-3">
                                <AppSectionFields
                                    :section="section"
                                    :row="row"
                                    :row-idx="rowIdx"
                                    :only="isDetailField"
                                    :errors="errors"
                                    :input-props="inputProps"
                                    :auto-number="autoNumber"
                                    compact-auto-number
                                    @update="(field, value) => emit('update', rowIdx, field, value)"
                                />
                            </td>
                        </tr>
                    </template>
                </tbody>
            </table>
        </div>

        <AppAddRowButton :accent-color="accentColor" @click="emit('add')" />
        <AppTotals v-if="totals.length" :items="totals" />
    </div>
</template>

<script setup>
import { computed, ref } from "vue";
import { XMarkIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import { useAppBuilderColumnResize } from "@/composables/projects/useAppBuilderColumnResize";
import {
    appFieldLabel,
    autoNumberText,
    isFieldVisible,
    SYSTEM_FIELDS,
    sectionTotalItems,
    tableColumns,
    tableColumnWidth,
} from "@/utils/projects/appSectionSync";
import AppAddRowButton from "@/components/Projects/AppBuilder/AppAddRowButton.vue";
import AppSectionFieldInput from "@/components/Projects/AppBuilder/AppSectionFieldInput.vue";
import AppSectionFields from "@/components/Projects/AppBuilder/AppSectionFields.vue";
import AppTotals from "@/components/Projects/AppBuilder/AppTotals.vue";

const RESIZE_STEP = 10;
const ACTIONS_WIDTH = 36;

const props = defineProps({
    section: { type: Object, required: true },
    rows: { type: Array, default: () => [] },
    errors: { type: Object, default: () => ({}) },
    inputProps: { type: Object, default: () => ({}) },
    autoNumber: { type: Object, default: null },
    accentColor: { type: String, required: true },
    // Columns the app adds up into a total of its own, shown there instead.
    summed: { type: Set, default: () => new Set() },
    // The builder's preview lets the columns be widened, and keeps the width.
    resizable: { type: Boolean, default: false },
});

const emit = defineEmits(["update", "add", "remove", "resize"]);

const { startResize, MIN_WIDTH } = useAppBuilderColumnResize();

const columns = computed(() => tableColumns(props.section));

const hasDetail = computed(() => props.section.fields.some((f) => f.visible && isDetailField(f)));

const totals = computed(() =>
    sectionTotalItems({ [props.section.id]: props.rows }, props.section, props.summed),
);

function isDetailField(field) {
    return field.table_column === false && !SYSTEM_FIELDS.includes(field.header_name);
}

// The column being dragged, at its width so far.
const dragging = ref(null);

// Each column keeps its set width, else the one its kind of value needs. The
// table lays them out as given (fixed), so a narrowed column stays narrow and
// a wide table scrolls in its card; the first column, usually what the line is
// (an item), takes any room left over, so the figures stay compact.
function columnWidth(field) {
    if (dragging.value?.name === field.header_name) return dragging.value.width;

    return tableColumnWidth(field);
}

const tableWidth = computed(
    () => columns.value.reduce((sum, f) => sum + columnWidth(f), 0) + ACTIONS_WIDTH,
);

function widthStyle(field) {
    if (field === columns.value[0]) {
        return { minWidth: `${columnWidth(field)}px` };
    }

    return { width: `${columnWidth(field)}px` };
}

function onDragStart(field, event) {
    startResize(
        tableColumnWidth(field),
        event,
        (width) => {
            dragging.value = { name: field.header_name, width };
        },
        (width) => {
            dragging.value = null;
            emit("resize", field.header_name, width);
        },
    );
}

function nudge(field, step) {
    emit("resize", field.header_name, Math.max(MIN_WIDTH, tableColumnWidth(field) + step));
}
</script>
