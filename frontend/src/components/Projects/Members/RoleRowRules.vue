<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="mt-6">
        <h4 class="text-sm font-semibold text-gray-900 mb-1">
            {{ t("projects.create_role.row_rules.title") }}
        </h4>
        <p class="text-xs text-gray-500 mb-3">
            {{ t("projects.create_role.row_rules.description") }}
        </p>

        <ul
            v-if="groups.length"
            class="mb-3 divide-y divide-gray-100 rounded-md border border-gray-200"
        >
            <li
                v-for="group in groups"
                :key="group.tableId"
                class="flex items-center justify-between gap-3 px-3 py-2 text-sm"
            >
                <span class="min-w-0 truncate">
                    <span class="font-medium text-gray-900">{{ tableName(group.tableId) }}</span>
                    <span class="text-gray-500">
                        · {{ fieldLabel(group.tableId, group.field) }}:
                        {{ group.recordIds.map((id) => names[id] || id).join(", ") }}
                    </span>
                </span>
                <span class="flex shrink-0 gap-3">
                    <button
                        type="button"
                        class="text-xs font-medium text-indigo-600 hover:text-indigo-500"
                        @click="openEditor(group.tableId)"
                    >
                        {{ t("projects.create_role.row_rules.edit") }}
                    </button>
                    <button
                        type="button"
                        class="text-xs font-medium text-gray-500 hover:text-gray-700"
                        @click="update(setTableRule(modelValue, group.tableId, group.field, []))"
                    >
                        {{ t("projects.create_role.row_rules.remove") }}
                    </button>
                </span>
            </li>
        </ul>
        <p v-else-if="!editor" class="mb-3 text-xs text-gray-400">
            {{ t("projects.create_role.row_rules.empty") }}
        </p>

        <div v-if="editor" class="flex flex-col gap-3 rounded-md border border-gray-200 p-3">
            <label class="flex flex-col gap-1 text-xs font-medium text-gray-600">
                {{ t("projects.create_role.row_rules.table") }}
                <select
                    v-model="editor.tableId"
                    class="rounded-md border-gray-300 py-1.5 text-sm focus:border-indigo-600 focus:ring-indigo-600"
                    @change="onTableChange"
                >
                    <option v-for="table in tables" :key="table.id" :value="table.id">
                        {{ tableName(table.id) }}
                    </option>
                </select>
            </label>

            <label
                v-if="editor.tableId"
                class="flex flex-col gap-1 text-xs font-medium text-gray-600"
            >
                {{ t("projects.create_role.row_rules.field") }}
                <select
                    v-model="editor.field"
                    class="rounded-md border-gray-300 py-1.5 text-sm focus:border-indigo-600 focus:ring-indigo-600"
                    @change="onFieldChange"
                >
                    <option :value="OWN_RECORDS">
                        {{ t("projects.create_role.row_rules.records_of_table") }}
                    </option>
                    <option
                        v-for="field in fieldsByTable[editor.tableId] || []"
                        :key="field.name"
                        :value="field.name"
                    >
                        {{ field.display_name }}
                    </option>
                </select>
            </label>

            <template v-if="editor.field">
                <input
                    v-model="editor.search"
                    type="search"
                    :aria-label="t('projects.create_role.row_rules.search')"
                    class="rounded-md border-gray-300 py-1.5 text-sm focus:border-indigo-600 focus:ring-indigo-600"
                    :placeholder="t('projects.create_role.row_rules.search')"
                    @input="searchRecords"
                />
                <div class="max-h-48 overflow-y-auto rounded-md border border-gray-200">
                    <label
                        v-for="record in editor.results"
                        :key="record.id"
                        class="flex cursor-pointer items-center gap-2 px-3 py-1.5 text-sm hover:bg-gray-50"
                    >
                        <input
                            type="checkbox"
                            class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                            :checked="editor.selected.includes(record.id)"
                            @change="toggleRecord(record.id)"
                        />
                        <span class="truncate text-gray-900">{{ record.name || record.id }}</span>
                    </label>
                    <div v-if="editor.hasMore" class="px-3 py-1">
                        <BaseButton
                            type="button"
                            size="small"
                            variant="secondary"
                            class="w-full"
                            :is-loading="editor.loadingMore"
                            @click="loadMoreRecords"
                        >
                            {{ t("projects.kanban_view.load_more") }}
                        </BaseButton>
                    </div>
                </div>
            </template>

            <div class="flex items-center justify-between">
                <span class="text-xs text-gray-500">
                    {{
                        t("projects.create_role.row_rules.selected", {
                            count: editor.selected.length,
                        })
                    }}
                </span>
                <span class="flex gap-3">
                    <button
                        type="button"
                        class="text-sm font-semibold text-gray-900"
                        @click="editor = null"
                    >
                        {{ t("projects.create_role.row_rules.cancel") }}
                    </button>
                    <button
                        type="button"
                        class="rounded-md bg-indigo-600 px-3 py-1.5 text-sm font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
                        :disabled="!editor.field"
                        @click="saveEditor"
                    >
                        {{ t("projects.create_role.row_rules.done") }}
                    </button>
                </span>
            </div>
        </div>
        <button
            v-else
            type="button"
            class="text-sm font-medium text-indigo-600 hover:text-indigo-500"
            @click="openEditor(tables[0]?.id || '')"
        >
            + {{ t("projects.create_role.row_rules.add") }}
        </button>
    </div>
</template>

<script setup>
import { computed, reactive, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import workspaceService from "@/services/workspaceService";
import { useLatestRequest } from "@/composables/useLatestRequest";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import BaseButton from "@/components/BaseButton.vue";
import { rulesByTable, setTableRule } from "@/utils/projects/roleRowRules";
import { tableDisplayNames } from "@/utils/projects/gridView";

const props = defineProps({
    workspaceId: { type: String, required: true },
    tables: { type: Array, required: true },
    modelValue: { type: Array, required: true },
});

const emit = defineEmits(["update:modelValue"]);

const alertStore = useAlertStore();

// A rule without a field limits the records of its own table; the editor
// needs a value of its own for that choice, as "" means none is chosen.
const OWN_RECORDS = "__own_records__";

// The most ids rows-lite takes in one request.
const MAX_IDS_PER_REQUEST = 200;
const PAGE_SIZE = 50;

const groups = computed(() => rulesByTable(props.modelValue));
const fieldsByTable = reactive({});
const names = reactive({});
const editor = ref(null);
let searchTimer = null;
const searchRequest = useLatestRequest();
let searchIsCurrent = () => true;

function update(rules) {
    emit("update:modelValue", rules);
}

const tableNames = computed(() => tableDisplayNames(props.tables));

function tableName(tableId) {
    return tableNames.value[tableId] ?? tableId;
}

function fieldOf(tableId, fieldName) {
    if (fieldName === "" || fieldName === OWN_RECORDS) {
        return {
            name: "",
            display_name: t.value("projects.create_role.row_rules.records_of_table"),
            linked_table_id: tableId,
        };
    }

    return (fieldsByTable[tableId] || []).find((f) => f.name === fieldName);
}

function fieldLabel(tableId, fieldName) {
    return fieldOf(tableId, fieldName)?.display_name || fieldName;
}

async function loadFields(tableId) {
    if (!tableId || fieldsByTable[tableId]) return;

    try {
        const res = await workspaceService.getTableLinkFieldsForRoleEditor(
            props.workspaceId,
            tableId,
        );

        fieldsByTable[tableId] = res.data || [];
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }
}

async function loadRecords(linkedTableId, params) {
    try {
        const res = await workspaceService.getLinkedRecordsLite(
            props.workspaceId,
            linkedTableId,
            params,
        );
        const records = res.data || [];

        for (const record of records) {
            names[record.id] = record.name;
        }

        return records;
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));

        return [];
    }
}

async function loadGroupLabels() {
    for (const group of groups.value) {
        await loadFields(group.tableId);

        const field = fieldOf(group.tableId, group.field);
        const missing = group.recordIds.filter((id) => !(id in names));

        if (!field) continue;
        for (let i = 0; i < missing.length; i += MAX_IDS_PER_REQUEST) {
            const ids = missing.slice(i, i + MAX_IDS_PER_REQUEST);

            await loadRecords(field.linked_table_id, { ids: ids.join(",") });
        }
    }
}

async function openEditor(tableId) {
    const existing = groups.value.find((g) => g.tableId === tableId);

    editor.value = {
        tableId,
        field: existing && existing.field ? existing.field : OWN_RECORDS,
        selected: existing ? [...existing.recordIds] : [],
        search: "",
        results: [],
        hasMore: false,
        loadingMore: false,
    };

    await loadFields(tableId);
    await searchRecords();
}

async function onTableChange() {
    editor.value.field = OWN_RECORDS;
    editor.value.selected = [];
    editor.value.results = [];
    editor.value.hasMore = false;
    await loadFields(editor.value.tableId);
    await searchRecords();
}

async function onFieldChange() {
    editor.value.selected = [];
    await searchRecords();
}

function searchRecords() {
    clearTimeout(searchTimer);

    const { isCurrent } = searchRequest.start();

    searchIsCurrent = isCurrent;

    return new Promise((resolve) => {
        searchTimer = setTimeout(async () => {
            const current = editor.value;
            const field = current && fieldOf(current.tableId, current.field);

            if (field) {
                const page = await loadPage(current, field, 0);

                if (isCurrent()) {
                    current.results = page.records;
                    current.hasMore = page.hasMore;
                }
            }

            resolve();
        }, 250);
    });
}

// One record past the page tells whether a further page exists.
async function loadPage(current, field, offset) {
    const records = await loadRecords(field.linked_table_id, {
        q: current.search,
        limit: PAGE_SIZE + 1,
        offset,
    });

    return { records: records.slice(0, PAGE_SIZE), hasMore: records.length > PAGE_SIZE };
}

async function loadMoreRecords() {
    const current = editor.value;
    const field = fieldOf(current.tableId, current.field);
    const isCurrent = searchIsCurrent;

    if (!field || current.loadingMore) return;

    current.loadingMore = true;

    const page = await loadPage(current, field, current.results.length);

    current.loadingMore = false;
    if (!isCurrent() || editor.value !== current) return;

    const shown = new Set(current.results.map((record) => record.id));

    current.results.push(...page.records.filter((record) => !shown.has(record.id)));
    current.hasMore = page.hasMore;
}

function toggleRecord(id) {
    const selected = editor.value.selected;
    const i = selected.indexOf(id);

    if (i === -1) selected.push(id);
    else selected.splice(i, 1);
}

function saveEditor() {
    const { tableId, field, selected } = editor.value;

    update(setTableRule(props.modelValue, tableId, field === OWN_RECORDS ? "" : field, selected));
    editor.value = null;
}

watch(groups, loadGroupLabels, { immediate: true });
</script>
