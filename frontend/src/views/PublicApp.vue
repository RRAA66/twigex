<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="public-app-page">
        <div v-if="isLoading" class="state-center">
            <div
                class="animate-spin h-8 w-8 border-2 border-t-transparent rounded-full"
                :style="{ borderColor: accentColor, borderTopColor: 'transparent' }"
            />
        </div>

        <div v-else-if="error" class="state-center">
            <p class="text-lg font-semibold text-gray-700">{{ error }}</p>
        </div>

        <div v-else-if="submitted" class="state-center text-center px-4">
            <div class="p-4 rounded-2xl mb-4" :style="{ background: accentLight }">
                <CheckCircleIcon class="h-12 w-12 mx-auto" :style="{ color: accentColor }" />
            </div>
            <h2 class="text-xl font-semibold text-gray-900 mb-2">
                {{ t("projects.app_builder.public.success_title") }}
            </h2>
            <p class="text-sm text-gray-500">{{ successMessage }}</p>
            <button
                class="mt-6 px-4 py-2 rounded-md text-sm font-medium text-white"
                :style="{ background: accentColor }"
                @click="resetForm"
            >
                {{ t("projects.app_builder.public.submit_another") }}
            </button>
        </div>

        <template v-else-if="app">
            <div class="app-header" :style="{ background: accentColor }">
                <h1 class="text-base font-bold text-white m-0">{{ app.name }}</h1>
            </div>

            <div v-if="configChanged" class="mx-auto max-w-xl px-4 pt-4">
                <div
                    class="rounded-md bg-amber-50 border border-amber-200 px-4 py-3 text-sm text-amber-800"
                >
                    {{ t("projects.app_builder.public.config_changed") }}
                </div>
            </div>

            <div class="app-body">
                <form @submit.prevent="submitApp" class="flex flex-col gap-6">
                    <div class="honeypot-field" aria-hidden="true">
                        <label :for="honeypotId">{{
                            t("projects.app_builder.public.honeypot_label")
                        }}</label>
                        <input
                            :id="honeypotId"
                            v-model="honeypot"
                            type="text"
                            tabindex="-1"
                            autocomplete="off"
                        />
                    </div>
                    <div v-for="section in visibleSections" :key="section.id" class="section-card">
                        <div class="section-header">
                            <span
                                class="section-type-badge"
                                :class="sectionTypeBadgeClass(section.section_type)"
                            >
                                {{ t("projects.app_builder.section_type." + section.section_type) }}
                            </span>
                            <span class="text-sm font-semibold text-gray-800">{{
                                section.name
                            }}</span>
                        </div>

                        <!-- List section: searchable table with selection -->
                        <div v-if="section.section_type === 'list'">
                            <div
                                v-if="!listData[section.id]"
                                class="px-4 py-3 text-xs text-gray-400"
                            >
                                {{ t("projects.form_view.loading") }}
                            </div>
                            <div
                                v-else-if="!listData[section.id].rows?.length"
                                class="px-4 py-3 text-xs text-gray-400 italic"
                            >
                                {{ t("projects.app_builder.list_empty") }}
                            </div>
                            <div v-else>
                                <!-- Search + selected count -->
                                <div class="px-4 pb-2 flex items-center gap-2">
                                    <input
                                        v-model="listSearch[section.id]"
                                        type="text"
                                        :placeholder="t('projects.app_builder.list_search')"
                                        class="flex-1 text-xs rounded-md border border-gray-200 px-3 py-1.5 focus:outline-none focus:ring-1 focus:ring-indigo-400"
                                        @input="onListSearch(section.id)"
                                    />
                                    <span
                                        v-if="selectedLinks[section.id]?.size"
                                        class="flex-shrink-0 text-xs font-medium text-indigo-600 bg-indigo-50 rounded-full px-2 py-0.5"
                                    >
                                        {{ selectedLinks[section.id].size }}
                                        {{ t("projects.app_builder.list_selected") }}
                                    </span>
                                </div>
                                <!-- Scrollable table with sticky header -->
                                <div class="overflow-x-auto">
                                    <div class="max-h-64 overflow-y-auto">
                                        <table class="w-full text-sm">
                                            <thead
                                                class="bg-gray-50 border-b border-gray-100 sticky top-0 z-10"
                                            >
                                                <tr>
                                                    <th class="px-3 py-2 w-8"></th>
                                                    <th
                                                        v-for="col in listData[section.id].columns"
                                                        :key="col.key"
                                                        class="px-4 py-2 text-left text-xs font-medium text-gray-500 whitespace-nowrap"
                                                    >
                                                        {{ col.label || col.key }}
                                                    </th>
                                                </tr>
                                            </thead>
                                            <tbody class="divide-y divide-gray-50">
                                                <tr
                                                    v-for="row in filteredListRows(section.id)"
                                                    :key="row.id"
                                                    class="cursor-pointer transition-colors"
                                                    :class="
                                                        isLinked(section.id, row.id)
                                                            ? 'bg-indigo-50 hover:bg-indigo-100'
                                                            : 'hover:bg-gray-50'
                                                    "
                                                    @click="toggleLink(section.id, row.id)"
                                                >
                                                    <td class="px-3 py-2">
                                                        <input
                                                            type="checkbox"
                                                            :checked="isLinked(section.id, row.id)"
                                                            @click.stop="
                                                                toggleLink(section.id, row.id)
                                                            "
                                                            class="w-4 h-4 rounded accent-indigo-600"
                                                        />
                                                    </td>
                                                    <td
                                                        v-for="col in listData[section.id].columns"
                                                        :key="col.key"
                                                        class="px-4 py-2 text-xs"
                                                    >
                                                        <span
                                                            v-if="row[col.key]?.color"
                                                            class="inline-flex items-center px-1.5 py-0.5 text-white text-xs rounded-full shadow"
                                                            :style="{
                                                                backgroundColor: row[col.key].color,
                                                            }"
                                                        >
                                                            <span style="font-size: 12px">{{
                                                                row[col.key].name
                                                            }}</span>
                                                        </span>
                                                        <span
                                                            v-else-if="Array.isArray(row[col.key])"
                                                            class="flex flex-wrap gap-1"
                                                        >
                                                            <span
                                                                v-for="item in row[col.key]"
                                                                :key="item.id"
                                                                class="inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow bg-gray-100 text-gray-600"
                                                            >
                                                                <span class="mx-1">{{
                                                                    item.name
                                                                }}</span>
                                                            </span>
                                                        </span>
                                                        <span v-else class="text-gray-700">{{
                                                            formatListCell(row[col.key])
                                                        }}</span>
                                                    </td>
                                                </tr>
                                                <!-- Load more inside scroll area -->
                                                <tr
                                                    v-if="
                                                        listData[section.id].rows.length <
                                                        listData[section.id].total
                                                    "
                                                >
                                                    <td
                                                        :colspan="
                                                            listData[section.id].columns.length + 1
                                                        "
                                                        class="text-center py-3 border-t border-gray-100"
                                                    >
                                                        <button
                                                            @click.stop="loadMoreList(section.id)"
                                                            :disabled="listLoading[section.id]"
                                                            class="text-xs text-indigo-600 hover:text-indigo-800 font-medium disabled:opacity-50"
                                                        >
                                                            {{
                                                                listLoading[section.id]
                                                                    ? t(
                                                                          "projects.form_view.loading",
                                                                      )
                                                                    : t(
                                                                          "projects.app_builder.list_load_more",
                                                                      )
                                                            }}
                                                            ({{
                                                                listData[section.id].total -
                                                                listData[section.id].rows.length
                                                            }}
                                                            {{
                                                                t("projects.app_builder.list_more")
                                                            }})
                                                        </button>
                                                    </td>
                                                </tr>
                                            </tbody>
                                        </table>
                                    </div>
                                </div>
                            </div>
                        </div>

                        <!-- Form / repeating sections: editable rows -->
                        <template v-else>
                            <!-- TABLE MODE: repeating section rendered as compact inline table -->
                            <template
                                v-if="
                                    section.section_type === 'repeating' &&
                                    section.display_mode === 'table'
                                "
                            >
                                <div class="overflow-x-auto p-4">
                                    <table class="rep-table">
                                        <thead>
                                            <tr>
                                                <th
                                                    v-for="field in tableColumns(section)"
                                                    :key="field.id"
                                                    :style="
                                                        field.column_width
                                                            ? {
                                                                  width: field.column_width + 'px',
                                                                  minWidth:
                                                                      field.column_width + 'px',
                                                              }
                                                            : null
                                                    "
                                                >
                                                    {{ field.label || field.header_name }}
                                                    <span
                                                        v-if="field.required"
                                                        class="text-red-400 ml-0.5"
                                                        >*</span
                                                    >
                                                </th>
                                                <th class="rep-table-action-th"></th>
                                            </tr>
                                        </thead>
                                        <tbody
                                            v-for="(row, rowIdx) in formData[section.id]"
                                            :key="rowIdx"
                                        >
                                            <tr>
                                                <td
                                                    v-for="field in tableColumns(section)"
                                                    :key="field.id"
                                                    :style="
                                                        field.column_width
                                                            ? {
                                                                  width: field.column_width + 'px',
                                                                  minWidth:
                                                                      field.column_width + 'px',
                                                              }
                                                            : null
                                                    "
                                                >
                                                    <AppSectionFieldInput
                                                        v-if="isFieldVisible(field, row)"
                                                        :type="fieldType(field)"
                                                        :field="field"
                                                        :isAutoNumber="
                                                            field.header_name ===
                                                            section.auto_number_field
                                                        "
                                                        :autoNumberPlaceholder="
                                                            t(
                                                                'projects.app_builder.auto_number.placeholder',
                                                            )
                                                        "
                                                        :linkedId="linkedPickerTableId(field)"
                                                        :token="route.params.token"
                                                        :members="appMembers"
                                                        variant="cell"
                                                        inTable
                                                        :modelValue="
                                                            formData[section.id][rowIdx][
                                                                field.header_name
                                                            ]
                                                        "
                                                        @update:modelValue="
                                                            onFieldInput(
                                                                section,
                                                                rowIdx,
                                                                field,
                                                                $event,
                                                            )
                                                        "
                                                    />
                                                    <p
                                                        v-if="
                                                            fieldErrors[
                                                                `${section.id}.${rowIdx}.${field.header_name}`
                                                            ]
                                                        "
                                                        class="text-xs text-red-500 mt-0.5"
                                                    >
                                                        {{
                                                            fieldErrors[
                                                                `${section.id}.${rowIdx}.${field.header_name}`
                                                            ]
                                                        }}
                                                    </p>
                                                </td>
                                                <td class="rep-table-action-td">
                                                    <button
                                                        type="button"
                                                        @click="removeRow(section.id, rowIdx)"
                                                        class="rep-remove-btn"
                                                        :title="
                                                            t('projects.app_builder.remove_row')
                                                        "
                                                    >
                                                        ×
                                                    </button>
                                                </td>
                                            </tr>
                                            <!-- always-visible detail row for non-column fields -->
                                            <tr
                                                v-if="
                                                    section.fields.some(
                                                        (f) =>
                                                            f.visible &&
                                                            !SYSTEM_FIELDS.includes(
                                                                f.header_name,
                                                            ) &&
                                                            f.table_column === false,
                                                    )
                                                "
                                                class="rep-detail-row"
                                            >
                                                <td
                                                    :colspan="
                                                        section.fields.filter(
                                                            (f) =>
                                                                f.visible &&
                                                                !SYSTEM_FIELDS.includes(
                                                                    f.header_name,
                                                                ) &&
                                                                f.table_column !== false,
                                                        ).length + 1
                                                    "
                                                >
                                                    <div class="section-fields rep-detail-fields">
                                                        <div
                                                            v-for="field in section.fields.filter(
                                                                (f) =>
                                                                    f.visible &&
                                                                    !SYSTEM_FIELDS.includes(
                                                                        f.header_name,
                                                                    ) &&
                                                                    f.table_column === false &&
                                                                    isFieldVisible(f, row),
                                                            )"
                                                            :key="field.id"
                                                            :class="
                                                                field.column_position === 0
                                                                    ? 'col-span-2'
                                                                    : 'col-span-1'
                                                            "
                                                        >
                                                            <label class="field-label">{{
                                                                field.label || field.header_name
                                                            }}</label>
                                                            <div class="field-wrap">
                                                                <AppSectionFieldInput
                                                                    :type="fieldType(field)"
                                                                    :field="field"
                                                                    :isAutoNumber="
                                                                        field.header_name ===
                                                                        section.auto_number_field
                                                                    "
                                                                    :autoNumberPlaceholder="
                                                                        t(
                                                                            'projects.app_builder.auto_number.placeholder',
                                                                        )
                                                                    "
                                                                    :linkedId="
                                                                        linkedPickerTableId(field)
                                                                    "
                                                                    :token="route.params.token"
                                                                    :tables="app.link_tables || []"
                                                                    :members="appMembers"
                                                                    variant="block"
                                                                    inTable
                                                                    :modelValue="
                                                                        formData[section.id][
                                                                            rowIdx
                                                                        ][field.header_name]
                                                                    "
                                                                    @update:modelValue="
                                                                        onFieldInput(
                                                                            section,
                                                                            rowIdx,
                                                                            field,
                                                                            $event,
                                                                        )
                                                                    "
                                                                />
                                                            </div>
                                                        </div>
                                                    </div>
                                                </td>
                                            </tr>
                                        </tbody>
                                    </table>
                                </div>
                                <div class="px-4 pb-4 flex flex-col gap-2 mt-2">
                                    <button
                                        type="button"
                                        class="text-xs border border-dashed rounded px-3 py-1.5 w-full hover:opacity-80"
                                        :style="{ color: accentColor, borderColor: accentColor }"
                                        @click="addRow(section.id, section)"
                                    >
                                        + {{ t("projects.app_builder.add_row") }}
                                    </button>
                                    <template v-if="sectionTotals(section)">
                                        <div class="totals-footer">
                                            <div
                                                v-for="f in sectionTotals(section).fields"
                                                :key="f.header_name"
                                                class="totals-row"
                                            >
                                                <span class="totals-label">{{
                                                    f.label || f.header_name
                                                }}</span>
                                                <span class="totals-value">{{
                                                    Number(
                                                        sectionTotals(section).totals[
                                                            f.header_name
                                                        ],
                                                    ).toFixed(2)
                                                }}</span>
                                            </div>
                                        </div>
                                    </template>
                                </div>
                            </template>

                            <!-- VERTICAL MODE (default) -->
                            <template v-else>
                                <div v-for="(row, rowIdx) in formData[section.id]" :key="rowIdx">
                                    <div
                                        v-if="rowIdx > 0 && section.section_type === 'repeating'"
                                        class="flex items-center gap-2 px-4 pt-3"
                                    >
                                        <div
                                            class="flex-1 border-t border-dashed border-gray-200"
                                        />
                                        <button
                                            type="button"
                                            class="text-xs text-gray-400 hover:text-red-500 transition-colors"
                                            @click="removeRow(section.id, rowIdx)"
                                        >
                                            {{ t("projects.app_builder.remove_row") }}
                                        </button>
                                    </div>

                                    <div class="section-fields">
                                        <div
                                            v-for="field in section.fields.filter(
                                                (f) =>
                                                    f.visible &&
                                                    !SYSTEM_FIELDS.includes(f.header_name) &&
                                                    isFieldVisible(f, row),
                                            )"
                                            :key="field.id"
                                            :class="
                                                field.column_position === 0
                                                    ? 'col-span-2'
                                                    : 'col-span-1'
                                            "
                                        >
                                            <label class="field-label">
                                                {{ field.label || field.header_name }}
                                                <span
                                                    v-if="field.required"
                                                    class="text-red-400 ml-0.5"
                                                    >*</span
                                                >
                                            </label>

                                            <div class="field-wrap">
                                                <AppSectionFieldInput
                                                    :type="fieldType(field)"
                                                    :field="field"
                                                    :isAutoNumber="
                                                        field.header_name ===
                                                        section.auto_number_field
                                                    "
                                                    :autoNumberPlaceholder="
                                                        t(
                                                            'projects.app_builder.auto_number.generated_placeholder',
                                                        )
                                                    "
                                                    :linkedId="linkedPickerTableId(field)"
                                                    :token="route.params.token"
                                                    :tables="app.link_tables || []"
                                                    :members="appMembers"
                                                    variant="block"
                                                    :modelValue="
                                                        formData[section.id][rowIdx][
                                                            field.header_name
                                                        ]
                                                    "
                                                    @update:modelValue="
                                                        onFieldInput(section, rowIdx, field, $event)
                                                    "
                                                    @filesSelected="
                                                        (files) =>
                                                            handleFileChange(
                                                                section.id,
                                                                rowIdx,
                                                                field,
                                                                files,
                                                            )
                                                    "
                                                />
                                            </div>

                                            <p
                                                v-if="
                                                    fieldErrors[
                                                        `${section.id}.${rowIdx}.${field.header_name}`
                                                    ]
                                                "
                                                class="text-xs text-red-500 mt-1 pl-1"
                                            >
                                                {{
                                                    fieldErrors[
                                                        `${section.id}.${rowIdx}.${field.header_name}`
                                                    ]
                                                }}
                                            </p>
                                        </div>
                                    </div>
                                </div>

                                <div
                                    v-if="section.section_type === 'repeating'"
                                    class="px-4 pb-4 flex flex-col gap-2"
                                >
                                    <button
                                        type="button"
                                        class="text-xs border border-dashed rounded px-3 py-1.5 w-full hover:opacity-80"
                                        :style="{ color: accentColor, borderColor: accentColor }"
                                        @click="addRow(section.id, section)"
                                    >
                                        + {{ t("projects.app_builder.add_row") }}
                                    </button>
                                    <!-- Totals footer -->
                                    <template v-if="sectionTotals(section)">
                                        <div class="totals-footer">
                                            <div
                                                v-for="f in sectionTotals(section).fields"
                                                :key="f.header_name"
                                                class="totals-row"
                                            >
                                                <span class="totals-label">{{
                                                    f.label || f.header_name
                                                }}</span>
                                                <span class="totals-value">{{
                                                    Number(
                                                        sectionTotals(section).totals[
                                                            f.header_name
                                                        ],
                                                    ).toFixed(2)
                                                }}</span>
                                            </div>
                                        </div>
                                    </template>
                                </div> </template
                            ><!-- end vertical mode --> </template
                        ><!-- end form/repeating -->
                    </div>

                    <!-- Aggregated totals: driven entirely by aggregation_rules on the form section -->
                    <div v-if="aggregatedTotals.length" class="invoice-totals-summary">
                        <div
                            v-for="(item, idx) in aggregatedTotals"
                            :key="item.label"
                            class="invoice-totals-row"
                            :class="{
                                'invoice-totals-row--total': idx === aggregatedTotals.length - 1,
                            }"
                        >
                            <span class="invoice-totals-label">{{ item.label }}</span>
                            <span class="invoice-totals-value">{{ item.value.toFixed(2) }}</span>
                        </div>
                    </div>

                    <p
                        v-if="app.access_incomplete"
                        class="rounded-md border border-amber-200 bg-amber-50 px-3 py-2.5 text-sm text-amber-800"
                    >
                        {{ t("projects.app_builder.access_incomplete") }}
                    </p>
                    <button
                        v-else
                        type="submit"
                        :disabled="isSubmitting"
                        class="w-full rounded-md py-2.5 text-sm font-semibold text-white disabled:opacity-50"
                        :style="{ background: accentColor }"
                    >
                        {{
                            isSubmitting
                                ? t("projects.form_view.action.saving")
                                : t("projects.app_builder.submit")
                        }}
                    </button>
                </form>

                <MyAppSubmissions :token="route.params.token" />
            </div>
        </template>
    </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from "vue";
import { useRoute, useRouter } from "vue-router";
import { t } from "@/i18n/index.js";
import { CheckCircleIcon } from "@heroicons/vue/24/outline";
import appService from "@/services/appService";
import { initialize as initializeWs, close as closeWs, onProjectChange } from "@/js/websocket";
import {
    applyLinkedFieldChange,
    computeAggregatedTotals,
    computeSectionTotals,
    isFieldVisible,
    linkedPickerTableId,
    recomputeSectionCalcFields,
    resolveSectionFieldType,
    SYSTEM_FIELDS,
    syncCrossSectionAggregation,
    syncNameFill as syncSectionNameFill,
    tableColumns,
} from "@/utils/projects/appSectionSync";
import { usePublicAppSubmit } from "@/composables/projects/usePublicAppSubmit";
import { usePublicAppListSection } from "@/composables/projects/usePublicAppListSection";
import AppSectionFieldInput from "@/components/Projects/AppBuilder/AppSectionFieldInput.vue";
import MyAppSubmissions from "@/components/Projects/AppBuilder/MyAppSubmissions.vue";

const route = useRoute();
const router = useRouter();
const honeypotId = `app-hp-${Math.random().toString(36).slice(2)}`;

const {
    formData,
    fieldErrors,
    selectedLinks,
    isSubmitting,
    submitted,
    honeypot,
    initFormData: initAppFormData,
    resetForm: resetAppForm,
    addRow,
    removeRow,
    handleFileChange,
    toggleLink,
    isLinked,
    submitApp: submitAppData,
} = usePublicAppSubmit();

const {
    listData,
    listSearch,
    listLoading,
    loadListSection,
    loadMoreList: loadMoreListData,
    onListSearch: onListSearchInput,
    filteredListRows,
    formatListCell,
} = usePublicAppListSection();

const app = ref(null);
const isLoading = ref(true);
const error = ref(null);
const configChanged = ref(false);

const accentColor = computed(() => app.value?.accent_color || "#4F46E5");
const accentLight = computed(() => accentColor.value + "33");
const successMessage = computed(
    () => app.value?.success_message || t.value("projects.app_builder.public.success_desc"),
);
const appMembers = computed(() =>
    (app.value?.members || []).map((m) => m.user_info).filter((m) => m?.id),
);

const visibleSections = computed(() =>
    (app.value?.sections || []).filter((s) => s.fields?.some((f) => f.visible)),
);

// Returns [{label, value}] for each aggregation rule on the form section, skipping zeros.
const aggregatedTotals = computed(() =>
    computeAggregatedTotals(formData, app.value?.sections || []),
);

function fieldType(field) {
    return resolveSectionFieldType(field);
}

function recomputeCalcFields(sectionId, section) {
    recomputeSectionCalcFields(formData, sectionId, section);
}

function onLinkedFieldChange(section, rowIdx, field, newValue) {
    applyLinkedFieldChange(formData, section, rowIdx, field, newValue);
}

// A single-select/multi-select field needs the fetch-from-field sync
// onLinkedFieldChange does; every other field type is a plain in-place
// write to the row.
function onFieldInput(section, rowIdx, field, value) {
    const type = fieldType(field);

    if (type === "single-select" || type === "multi-select") {
        onLinkedFieldChange(section, rowIdx, field, value);
    } else {
        formData[section.id][rowIdx][field.header_name] = value;
    }
}

// Cross-section sync: sum repeating rows → write totals into form section hidden fields
function crossSectionSync() {
    syncCrossSectionAggregation(formData, app.value?.sections || []);
}

// If 'name' is hidden and a name_fill is configured, copy the source field value into 'name'.
function syncNameFill() {
    syncSectionNameFill(formData, app.value?.sections || []);
}

// Recompute every section's calc fields whenever formData changes
watch(
    formData,
    () => {
        for (const section of app.value?.sections || []) {
            if (section.section_type !== "form" && section.section_type !== "repeating") continue;
            recomputeCalcFields(section.id, section);
        }

        crossSectionSync();
        syncNameFill();
    },
    { deep: true },
);

// ---- Totals for a repeating section ----

function sectionTotals(section) {
    return computeSectionTotals(formData, section);
}

function sectionTypeBadgeClass(type) {
    return (
        { form: "badge-form", repeating: "badge-repeating", list: "badge-list" }[type] ||
        "badge-list"
    );
}

function initFormData() {
    initAppFormData(app.value?.sections || []);
}

function resetForm() {
    resetAppForm(app.value?.sections || []);
}

function loadMoreList(sectionId) {
    loadMoreListData(route.params.token, sectionId);
}

function onListSearch(sectionId) {
    onListSearchInput(route.params.token, sectionId);
}

async function submitApp() {
    await submitAppData(route.params.token, visibleSections.value);
}

// Public app pages require a login now (see loadPublicApp on the backend),
// so this page's viewer is a real workspace member and can share the same
// WebSocket connection/hub as the rest of the app instead of its own.
async function onAppConfigChanged() {
    configChanged.value = true;
    const res = await appService.getPublicApp(route.params.token);

    if (res?.data) {
        app.value = res.data;
        for (const section of app.value.sections || []) {
            if (!(section.id in formData)) {
                initAppFormData([section]);
            }

            if (section.section_type === "list" && !listData[section.id]) {
                loadListSection(route.params.token, section.id);
            }
        }
    }
}

let stopProjectChange = null;

onMounted(async () => {
    try {
        const res = await appService.getPublicApp(route.params.token);

        app.value = res?.data;
        initFormData();
        for (const s of app.value?.sections || []) {
            if (s.section_type === "list") {
                loadListSection(route.params.token, s.id);
            }
        }

        initializeWs({ chat: false });
        stopProjectChange = onProjectChange((change) => {
            if (
                change.type === "APP_CONFIG_CHANGED" &&
                change.workspace_id === app.value?.workspace_id
            ) {
                onAppConfigChanged();
            }
        });
    } catch (err) {
        if (err?.response?.status === 401) {
            router.replace({ name: "login", query: { redirect: route.fullPath } });

            return;
        }

        error.value = t.value("projects.app_builder.public.not_found");
    } finally {
        isLoading.value = false;
    }
});

onUnmounted(() => {
    stopProjectChange?.();
    closeWs();
});
</script>

<style scoped>
.honeypot-field {
    position: absolute;
    left: -9999px;
    width: 1px;
    height: 1px;
    overflow: hidden;
}

.public-app-page {
    height: 100%;
    overflow-y: auto;
    background: #f5f5f7;
    display: flex;
    flex-direction: column;
}

.state-center {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-height: 100vh;
}

.app-header {
    padding: 0.75rem 1rem;
    text-align: center;
    display: block;
    width: 100%;
}
.app-header h1,
.app-header p {
    margin: 0;
}

.app-body {
    max-width: 42rem;
    width: 100%;
    margin: 0 auto;
    padding: 2rem 1rem;
}

.section-card {
    background: #fff;
    border-radius: 0.75rem;
    border: 1px solid #e5e7eb;
    position: relative;
}

.section-header {
    padding: 0.75rem 1rem;
    border-bottom: 1px solid #f3f4f6;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    border-radius: 0.75rem 0.75rem 0 0;
    overflow: hidden;
}

.section-type-badge {
    font-size: 0.7rem;
    font-weight: 500;
    padding: 0.125rem 0.5rem;
    border-radius: 9999px;
}
.badge-form {
    background: #e0e7ff;
    color: #3730a3;
}
.badge-repeating {
    background: #fef3c7;
    color: #92400e;
}
.badge-list {
    background: #f3f4f6;
    color: #4b5563;
}

.section-fields {
    padding: 1rem;
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
}

.field-label {
    display: block;
    font-size: 0.75rem;
    font-weight: 500;
    color: #4b5563;
    margin-bottom: 0.25rem;
}

.field-wrap {
    width: 100%;
}

.field-input {
    display: block;
    width: 100%;
    border-radius: 0.375rem;
    border: 1px solid #d1d5db;
    padding: 0.375rem 0.75rem;
    font-size: 0.875rem;
    color: #111827;
    outline: none;
    box-sizing: border-box;
}
.field-input:focus {
    border-color: #6366f1;
    box-shadow: 0 0 0 1px #6366f1;
}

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
}

.invoice-totals-summary {
    border: 1px solid #e5e7eb;
    border-radius: 0.5rem;
    padding: 0.75rem 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.375rem;
    background: #f9fafb;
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

/* Repeating section: table mode */
.rep-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.8rem;
}
.rep-table thead th {
    padding: 0.35rem;
    text-align: left;
    font-size: 0.7rem;
    font-weight: 600;
    color: #6b7280;
    border-bottom: 1px solid #e5e7eb;
    white-space: nowrap;
}
.rep-table tbody tr td {
    padding: 0.25rem 0.35rem 0.35rem;
    vertical-align: middle;
    border-bottom: 1px solid #e5e7eb;
}
/* The wrapper already has its own 1rem edge padding (matches
   .section-fields) — a first/last column's own side padding on top of
   that would double up the row's outer edge, unlike every column's
   inner edge, which still needs it to space columns apart. */
.rep-table thead th:first-child,
.rep-table tbody tr td:first-child {
    padding-left: 0;
}
.rep-table thead th:nth-last-child(2),
.rep-table tbody tr td:nth-last-child(2) {
    padding-right: 0;
}
.rep-table tbody tr:last-child td {
    border-bottom: none;
}
.rep-table-action-th {
    width: 28px;
}
.rep-table-action-td {
    width: 28px;
    text-align: center;
    white-space: nowrap;
}
.rep-remove-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    height: 20px;
    border-radius: 4px;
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
    padding: 0.75rem 1rem 1rem;
    border-top: 1px solid #e5e7eb;
}
.rep-detail-fields {
    padding: 0 !important;
}

/* Force AppLinkedPicker to stay on one line inside table cells */
.rep-table td :deep(.plp) {
    min-width: 80px;
}
.rep-table td :deep(.plp-display) {
    flex-wrap: nowrap;
}
.rep-table td :deep(.plp-placeholder) {
    font-size: 13px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}
</style>
