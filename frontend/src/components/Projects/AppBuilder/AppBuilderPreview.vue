<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="min-h-0 flex-1 overflow-y-auto bg-gray-50 p-6">
        <div class="max-w-2xl mx-auto bg-white rounded-xl shadow-sm border border-gray-200">
            <div class="bg-indigo-600 px-6 py-3 text-center">
                <h2 class="text-xl font-bold text-white">
                    {{ app.name || t("projects.app_builder.app_name_placeholder") }}
                </h2>
            </div>
            <div class="p-6 flex flex-col gap-6">
                <div v-if="!sections.length" class="text-center text-sm text-gray-400 py-8">
                    {{ t("projects.app_builder.preview_empty") }}
                </div>

                <div
                    v-for="section in sections"
                    :key="section.id"
                    class="border border-gray-200 rounded-lg"
                    style="position: relative"
                >
                    <div
                        class="px-4 py-2.5 border-b border-gray-100 flex items-center gap-2 bg-gray-50"
                    >
                        <span
                            class="inline-flex px-2 py-0.5 rounded text-xs font-medium"
                            :class="{
                                'bg-indigo-100 text-indigo-700': section.sectionType === 'form',
                                'bg-amber-100 text-amber-700': section.sectionType === 'repeating',
                                'bg-gray-100 text-gray-600': section.sectionType === 'list',
                            }"
                            >{{
                                t("projects.app_builder.section_type." + section.sectionType)
                            }}</span
                        >
                        <span class="text-sm font-semibold text-gray-700">{{
                            section.tableName
                        }}</span>
                    </div>

                    <div v-if="section.sectionType === 'list'" class="overflow-x-auto">
                        <div
                            v-if="!previewListData[section.id]"
                            class="px-4 py-3 text-xs text-gray-400"
                        >
                            {{ t("projects.form_view.loading") }}
                        </div>
                        <div
                            v-else-if="!previewListData[section.id].rows?.length"
                            class="px-4 py-3 text-xs text-gray-400 italic"
                        >
                            {{ t("projects.app_builder.list_empty") }}
                        </div>
                        <table v-else class="w-full text-sm">
                            <thead class="bg-gray-50 border-b border-gray-100">
                                <tr>
                                    <th
                                        v-for="col in previewListData[section.id].columns"
                                        :key="col.key"
                                        class="px-4 py-2 text-left text-xs font-medium text-gray-500"
                                    >
                                        {{ col.label || col.key }}
                                    </th>
                                </tr>
                            </thead>
                            <tbody class="divide-y divide-gray-50">
                                <tr
                                    v-for="row in previewListData[section.id].rows"
                                    :key="row.id"
                                    class="hover:bg-gray-50"
                                >
                                    <td
                                        v-for="col in previewListData[section.id].columns"
                                        :key="col.key"
                                        class="px-4 py-2 text-gray-700 text-xs"
                                    >
                                        {{ row[col.key] ?? "" }}
                                    </td>
                                </tr>
                            </tbody>
                        </table>
                    </div>

                    <template
                        v-if="
                            section.sectionType === 'repeating' && section.displayMode === 'table'
                        "
                    >
                        <div class="overflow-x-auto p-4">
                            <table class="rep-table" :data-section-id="section.id">
                                <thead>
                                    <tr>
                                        <th
                                            v-for="field in tableColumns(section)"
                                            :key="field.headerId"
                                            :data-column-name="field.name"
                                            :style="
                                                field.columnWidthPx
                                                    ? {
                                                          width: field.columnWidthPx + 'px',
                                                          minWidth: field.columnWidthPx + 'px',
                                                      }
                                                    : null
                                            "
                                        >
                                            {{ field.label || field.name
                                            }}<span
                                                v-if="field.required"
                                                class="text-red-400 ml-0.5"
                                                >*</span
                                            >
                                            <button
                                                type="button"
                                                class="rep-th-resize-handle"
                                                @mousedown="
                                                    startResize(
                                                        section.id,
                                                        field,
                                                        tableColumnWidth(field),
                                                        $event,
                                                    )
                                                "
                                                :title="t('projects.app_builder.resize_column')"
                                            >
                                                <span class="rep-th-resize-bar" />
                                            </button>
                                        </th>
                                        <th class="rep-table-action-th"></th>
                                    </tr>
                                </thead>
                                <tbody
                                    v-for="(row, rowIdx) in previewData[section.id]"
                                    :key="rowIdx"
                                >
                                    <tr>
                                        <td
                                            v-for="field in tableColumns(section)"
                                            :key="field.headerId"
                                            :data-column-name="field.name"
                                            :style="
                                                field.columnWidthPx
                                                    ? {
                                                          width: field.columnWidthPx + 'px',
                                                          minWidth: field.columnWidthPx + 'px',
                                                      }
                                                    : null
                                            "
                                        >
                                            <AppSectionFieldInput
                                                v-if="previewFieldVisible(field, row)"
                                                v-bind="previewInputProps"
                                                :field="field"
                                                :auto-number-text="
                                                    previewAutoNumberText(section, field)
                                                "
                                                cell
                                                :model-value="
                                                    previewData[section.id][rowIdx][field.name]
                                                "
                                                @update:model-value="
                                                    onPreviewFieldInput(
                                                        section,
                                                        rowIdx,
                                                        field,
                                                        $event,
                                                    )
                                                "
                                            />
                                        </td>
                                        <td class="rep-table-action-td">
                                            <button
                                                type="button"
                                                @click="removePreviewRow(section.id, rowIdx)"
                                                class="rep-remove-btn"
                                                :title="t('projects.app_builder.remove_row')"
                                            >
                                                ×
                                            </button>
                                        </td>
                                    </tr>
                                    <tr
                                        v-if="
                                            section.fields.some(
                                                (f) =>
                                                    f.visible &&
                                                    !SYSTEM_FIELDS.includes(f.name) &&
                                                    f.tableColumn === false,
                                            )
                                        "
                                        class="rep-detail-row"
                                    >
                                        <td
                                            :colspan="
                                                section.fields.filter(
                                                    (f) =>
                                                        f.visible &&
                                                        !SYSTEM_FIELDS.includes(f.name) &&
                                                        f.tableColumn !== false,
                                                ).length + 1
                                            "
                                        >
                                            <div class="p-4 grid grid-cols-2 gap-3">
                                                <div
                                                    v-for="field in section.fields.filter(
                                                        (f) =>
                                                            f.visible &&
                                                            !SYSTEM_FIELDS.includes(f.name) &&
                                                            f.tableColumn === false &&
                                                            previewFieldVisible(f, row),
                                                    )"
                                                    :key="field.headerId"
                                                    :class="
                                                        field.columnWidth === 'full'
                                                            ? 'col-span-2'
                                                            : 'col-span-1'
                                                    "
                                                >
                                                    <AppSectionFieldInput
                                                        v-bind="previewInputProps"
                                                        :field="field"
                                                        :auto-number-text="
                                                            previewAutoNumberText(section, field)
                                                        "
                                                        :model-value="
                                                            previewData[section.id][rowIdx][
                                                                field.name
                                                            ]
                                                        "
                                                        @update:model-value="
                                                            onPreviewFieldInput(
                                                                section,
                                                                rowIdx,
                                                                field,
                                                                $event,
                                                            )
                                                        "
                                                    />
                                                </div>
                                            </div>
                                        </td>
                                    </tr>
                                </tbody>
                            </table>
                        </div>
                        <div class="px-4 pb-4 flex flex-col gap-2">
                            <button
                                type="button"
                                class="text-xs text-indigo-500 border border-dashed border-indigo-200 rounded px-3 py-1.5 w-full hover:bg-indigo-50"
                                @click="addPreviewRow(section.id, section)"
                            >
                                + {{ t("projects.app_builder.add_row") }}
                            </button>
                            <template v-if="previewSectionTotals(section)">
                                <div class="totals-footer">
                                    <div
                                        v-for="f in previewSectionTotals(section).fields"
                                        :key="f.name"
                                        class="totals-row"
                                    >
                                        <span class="totals-label">{{ f.label || f.name }}</span>
                                        <span class="totals-value">{{
                                            Number(
                                                previewSectionTotals(section).totals[f.name],
                                            ).toFixed(2)
                                        }}</span>
                                    </div>
                                </div>
                            </template>
                        </div>
                    </template>

                    <template v-else>
                        <div
                            v-for="(row, rowIdx) in section.sectionType !== 'list'
                                ? previewData[section.id]
                                : []"
                            :key="rowIdx"
                        >
                            <div
                                v-if="rowIdx > 0 && section.sectionType === 'repeating'"
                                class="flex items-center gap-2 px-4 pt-3"
                            >
                                <div class="flex-1 border-t border-dashed border-gray-200" />
                                <button
                                    type="button"
                                    class="text-xs text-gray-400 hover:text-red-500"
                                    @click="removePreviewRow(section.id, rowIdx)"
                                >
                                    {{ t("projects.app_builder.remove_row") }}
                                </button>
                            </div>
                            <div class="p-4 grid grid-cols-2 gap-3">
                                <div
                                    v-for="field in section.fields.filter(
                                        (f) =>
                                            f.visible &&
                                            !SYSTEM_FIELDS.includes(f.name) &&
                                            previewFieldVisible(f, row),
                                    )"
                                    :key="field.headerId"
                                    :class="
                                        field.columnWidth === 'full' ? 'col-span-2' : 'col-span-1'
                                    "
                                >
                                    <AppSectionFieldInput
                                        v-bind="previewInputProps"
                                        :field="field"
                                        :auto-number-text="previewAutoNumberText(section, field)"
                                        :model-value="previewData[section.id][rowIdx][field.name]"
                                        @update:model-value="
                                            onPreviewFieldInput(section, rowIdx, field, $event)
                                        "
                                    />
                                </div>
                            </div>
                        </div>

                        <div
                            v-if="section.sectionType === 'repeating'"
                            class="px-4 pb-4 flex flex-col gap-2"
                        >
                            <button
                                type="button"
                                class="text-xs text-indigo-500 border border-dashed border-indigo-200 rounded px-3 py-1.5 w-full hover:bg-indigo-50"
                                @click="addPreviewRow(section.id, section)"
                            >
                                + {{ t("projects.app_builder.add_row") }}
                            </button>
                            <template v-if="previewSectionTotals(section)">
                                <div class="totals-footer">
                                    <div
                                        v-for="f in previewSectionTotals(section).fields"
                                        :key="f.name"
                                        class="totals-row"
                                    >
                                        <span class="totals-label">{{ f.label || f.name }}</span>
                                        <span class="totals-value">{{
                                            Number(
                                                previewSectionTotals(section).totals[f.name],
                                            ).toFixed(2)
                                        }}</span>
                                    </div>
                                </div>
                            </template>
                        </div>
                    </template>
                </div>

                <div v-if="previewAggregatedTotals.length" class="invoice-totals-summary">
                    <div
                        v-for="(item, idx) in previewAggregatedTotals"
                        :key="item.label"
                        class="invoice-totals-row"
                        :class="{
                            'invoice-totals-row--total': idx === previewAggregatedTotals.length - 1,
                        }"
                    >
                        <span class="invoice-totals-label">{{ item.label }}</span>
                        <span class="invoice-totals-value">{{ item.value.toFixed(2) }}</span>
                    </div>
                </div>

                <div v-if="sections.length" class="pt-2">
                    <button
                        disabled
                        class="w-full rounded-md bg-indigo-600 opacity-60 py-2 text-sm font-medium text-white cursor-default"
                    >
                        {{ t("projects.app_builder.submit") }}
                    </button>
                </div>
            </div>
        </div>
    </div>
</template>

<script setup>
import { computed, onMounted, toRefs } from "vue";
import { t } from "@/i18n/index.js";
import { useAppBuilderColumnResize } from "@/composables/projects/useAppBuilderColumnResize";
import AppSectionFieldInput from "@/components/Projects/AppBuilder/AppSectionFieldInput.vue";
import { formatAutoNumberPreview, SYSTEM_FIELDS } from "@/utils/projects/appSectionSync";

const props = defineProps({
    app: {
        type: Object,
        required: true,
    },
    sections: {
        type: Array,
        default: () => [],
    },
    preview: {
        type: Object,
        required: true,
    },
    workspaceId: {
        type: String,
        required: true,
    },
    members: {
        type: Array,
        default: () => [],
    },
    tables: {
        type: Array,
        default: () => [],
    },
});

const {
    previewData,
    previewListData,
    previewFieldType,
    previewSectionTotals,
    previewFieldVisible,
    addPreviewRow,
    removePreviewRow,
    onPreviewLinkedFieldChange,
    previewAggregatedTotals,
    loadPreviewListSections,
    tableColumns,
    tableColumnWidth,
} = toRefs(props.preview);
const { startResize } = useAppBuilderColumnResize();

const previewInputProps = computed(() => ({
    token: props.app.public_token || "",
    workspaceId: props.workspaceId,
    members: props.members,
    linkTables: props.tables.map((table) => ({
        id: table.id,
        name: table.name,
        display_name: table.displayName,
    })),
}));

function previewAutoNumberText(section, field) {
    if (!section.autoNumberEnabled || field.name !== section.autoNumberField) return null;

    return formatAutoNumberPreview(section.autoNumberPrefix, section.autoNumberPadding);
}

// A single-select/multi-select field needs the add/remove link-sync
// onPreviewLinkedFieldChange does; every other field type is a plain
// in-place write to the preview row.
function onPreviewFieldInput(section, rowIdx, field, value) {
    const type = previewFieldType.value(field);

    if (type === "single-select" || type === "link") {
        onPreviewLinkedFieldChange.value(section, rowIdx, field, value);
    } else {
        previewData.value[section.id][rowIdx][field.name] = value;
    }
}

onMounted(() => loadPreviewListSections.value());
</script>

<style scoped>
.totals-footer {
    border-top: 1px solid #e5e7eb;
    padding-top: 0.5rem;
    padding-bottom: 0.5rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    align-items: flex-end;
}
.totals-row {
    display: flex;
    align-items: center;
    gap: 1rem;
    font-size: 0.8rem;
}
.totals-label {
    color: #6b7280;
    font-weight: 500;
}
.totals-value {
    color: #111827;
    font-weight: 600;
    min-width: 80px;
    text-align: right;
    font-variant-numeric: tabular-nums;
}
.invoice-totals-summary {
    border: 1px solid #e5e7eb;
    border-radius: 0.5rem;
    padding: 0.75rem 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.375rem;
    background: #f9fafb;
    margin-top: 0.5rem;
    margin-bottom: 0.75rem;
}
.invoice-totals-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-size: 0.85rem;
}
.invoice-totals-row--total {
    border-top: 1px solid #e5e7eb;
    padding-top: 0.375rem;
    margin-top: 0.125rem;
}
.invoice-totals-label {
    color: #6b7280;
    font-weight: 500;
}
.invoice-totals-value {
    color: #111827;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
}
.invoice-totals-row--total .invoice-totals-label,
.invoice-totals-row--total .invoice-totals-value {
    font-size: 0.95rem;
    color: #111827;
}

/* Repeating section table mode (preview) */
.rep-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.8rem;
}
.rep-table thead th {
    position: relative;
    padding: 0.3rem 0.25rem;
    text-align: left;
    font-size: 0.7rem;
    font-weight: 600;
    color: #6b7280;
    border-bottom: 1px solid #e5e7eb;
    white-space: nowrap;
}
.rep-th-resize-handle {
    position: absolute;
    inset: 0 0 0 auto;
    z-index: 10;
    display: flex;
    width: 8px;
    align-items: center;
    justify-content: center;
    cursor: col-resize;
    border: 0;
    background: transparent;
    padding: 0;
    outline: none;
}
.rep-th-resize-handle:hover .rep-th-resize-bar,
.rep-th-resize-handle:active .rep-th-resize-bar {
    opacity: 1;
}
.rep-th-resize-bar {
    height: calc(100% - 8px);
    width: 2px;
    border-radius: 9999px;
    background: #6366f1;
    opacity: 0;
    transition: opacity 0.15s;
}
/* The wrapper already has its own 1rem edge padding (matches the
   vertical form layout's fields container) — a first/last column's own
   side padding on top of that would double up the row's outer edge,
   unlike every column's inner edge, which still needs it to space
   columns apart. */
.rep-table thead th:first-child,
.rep-table tbody tr td:first-child {
    padding-left: 0;
}
.rep-table thead th:nth-last-child(2),
.rep-table tbody tr td:nth-last-child(2) {
    padding-right: 0;
}
.rep-table tbody tr td {
    padding: 0.25rem;
    vertical-align: middle;
    border-bottom: 1px solid #e5e7eb;
}
.rep-table-action-th {
    width: 28px;
}
.rep-table-action-td {
    width: 28px;
    text-align: center;
}
.rep-remove-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    height: 20px;
    border: none;
    background: transparent;
    color: #d1d5db;
    font-size: 1rem;
    cursor: pointer;
}
.rep-remove-btn:hover {
    color: #ef4444;
}
.rep-detail-row td {
    background: #f9fafb;
}
</style>
