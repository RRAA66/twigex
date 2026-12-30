<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="mt-6">
        <h4 class="text-sm font-semibold text-gray-900 mb-1">
            {{ t("projects.create_role.field_access.title") }}
        </h4>
        <p class="text-xs text-gray-500 mb-3">
            {{ t("projects.create_role.field_access.description") }}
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
                        ·
                        {{
                            Object.entries(group.fields)
                                .map(
                                    ([field, access]) =>
                                        `${fieldLabel(group.tableId, field)}: ${accessLabel(access)}`,
                                )
                                .join(", ")
                        }}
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
                        @click="update(setTableFieldAccess(modelValue, group.tableId, {}))"
                    >
                        {{ t("projects.create_role.row_rules.remove") }}
                    </button>
                </span>
            </li>
        </ul>
        <p v-else-if="!editor" class="mb-3 text-xs text-gray-400">
            {{ t("projects.create_role.field_access.empty") }}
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

            <div
                v-if="editor.tableId"
                class="max-h-72 overflow-y-auto divide-y divide-gray-100 rounded-md border border-gray-200"
            >
                <div
                    v-for="field in fieldsByTable[editor.tableId] || []"
                    :key="field.name"
                    class="flex items-center justify-between gap-3 px-3 py-1.5 text-sm"
                >
                    <span class="truncate text-gray-900">{{ field.display_name }}</span>
                    <select
                        v-model="editor.access[field.name]"
                        :aria-label="field.display_name"
                        class="rounded-md border-gray-300 py-1 pl-2 pr-7 text-sm focus:border-indigo-600 focus:ring-indigo-600"
                        @change="applyEditor"
                    >
                        <option v-for="option in accessOptions" :key="option" :value="option">
                            {{ accessLabel(option) }}
                        </option>
                    </select>
                </div>
            </div>

            <div class="flex justify-end gap-3">
                <button
                    type="button"
                    class="text-sm font-semibold text-gray-900"
                    @click="cancelEditor"
                >
                    {{ t("projects.create_role.row_rules.cancel") }}
                </button>
                <button
                    type="button"
                    class="rounded-md bg-indigo-600 px-3 py-1.5 text-sm font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
                    :disabled="!editor.tableId"
                    @click="saveEditor"
                >
                    {{ t("projects.create_role.row_rules.done") }}
                </button>
            </div>
        </div>
        <button
            v-else
            type="button"
            class="text-sm font-medium text-indigo-600 hover:text-indigo-500"
            @click="openEditor(tables[0]?.id || '')"
        >
            + {{ t("projects.create_role.field_access.add") }}
        </button>
    </div>
</template>

<script setup>
import { computed, reactive, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { fieldAccessByTable, setTableFieldAccess } from "@/utils/projects/roleFieldAccess";
import { tableDisplayNames } from "@/utils/projects/gridView";

const props = defineProps({
    workspaceId: { type: String, required: true },
    tables: { type: Array, required: true },
    modelValue: { type: Array, required: true },
});

const emit = defineEmits(["update:modelValue"]);

const alertStore = useAlertStore();

const accessOptions = ["editable", "read_only", "hidden"];
const groups = computed(() => fieldAccessByTable(props.modelValue));
const fieldsByTable = reactive({});
const editor = ref(null);

function update(perms) {
    emit("update:modelValue", perms);
}

const tableNames = computed(() => tableDisplayNames(props.tables));

function tableName(tableId) {
    return tableNames.value[tableId] ?? tableId;
}

function fieldLabel(tableId, fieldName) {
    return (
        (fieldsByTable[tableId] || []).find((f) => f.name === fieldName)?.display_name || fieldName
    );
}

function accessLabel(access) {
    return t.value(`projects.create_role.field_access.${access}`);
}

async function loadFields(tableId) {
    if (!tableId || fieldsByTable[tableId]) return;

    try {
        const res = await workspaceService.getTableFieldsForRoleEditor(props.workspaceId, tableId);

        fieldsByTable[tableId] = res.data || [];
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }
}

function accessFor(tableId) {
    const existing = groups.value.find((g) => g.tableId === tableId)?.fields || {};
    const access = {};

    for (const field of fieldsByTable[tableId] || []) {
        access[field.name] = existing[field.name] || "editable";
    }

    return access;
}

async function openEditor(tableId) {
    await loadFields(tableId);

    if (tableId && !fieldsByTable[tableId]) return;

    editor.value = { tableId, access: accessFor(tableId), original: props.modelValue };
}

// Limits count at once, so a role saved before Done keeps them.
function applyEditor() {
    const { tableId, access } = editor.value;

    if (!fieldsByTable[tableId]) return;

    update(setTableFieldAccess(props.modelValue, tableId, access));
}

function cancelEditor() {
    if (editor.value.original !== props.modelValue) update(editor.value.original);

    editor.value = null;
}

async function onTableChange() {
    await loadFields(editor.value.tableId);
    editor.value.access = accessFor(editor.value.tableId);
}

function saveEditor() {
    const { tableId, access } = editor.value;

    // Saving without the table's fields would drop every limit it has.
    if (!fieldsByTable[tableId]) return;

    update(setTableFieldAccess(props.modelValue, tableId, access));
    editor.value = null;
}

// The server refuses a whole save that names a field or table since deleted.
function dropStaleLimits() {
    const kept = props.modelValue.filter((perm) => {
        if (props.tables.length && !props.tables.some((table) => table.id === perm.table_id)) {
            return false;
        }

        const fields = fieldsByTable[perm.table_id];

        return !fields || fields.some((field) => field.name === perm.field_name);
    });

    if (kept.length !== props.modelValue.length) update(kept);
}

watch(
    groups,
    async (current) => {
        for (const group of current) {
            await loadFields(group.tableId);
        }

        dropStaleLimits();
    },
    { immediate: true },
);
</script>
