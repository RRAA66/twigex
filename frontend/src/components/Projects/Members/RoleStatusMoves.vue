<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="mt-6">
        <h4 class="text-sm font-semibold text-gray-900 mb-1">
            {{ t("projects.create_role.status_moves.title") }}
        </h4>
        <p class="text-xs text-gray-500 mb-3">
            {{ t("projects.create_role.status_moves.description") }}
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
                            group.moves
                                .map(
                                    (m) =>
                                        `${statusName(group.tableId, m.from)} → ${statusName(group.tableId, m.to)}` +
                                        (m.locks ? " 🔒" : ""),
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
                        @click="update(setTableMoves(modelValue, group.tableId, []))"
                    >
                        {{ t("projects.create_role.row_rules.remove") }}
                    </button>
                </span>
            </li>
        </ul>
        <p v-else-if="!editor" class="mb-3 text-xs text-gray-400">
            {{ t("projects.create_role.status_moves.empty") }}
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
                v-for="(move, i) in editor.moves"
                :key="i"
                class="flex flex-wrap items-center gap-2 text-sm"
            >
                <select
                    v-model="move.from"
                    :aria-label="t('projects.create_role.status_moves.from_label')"
                    class="rounded-md border-gray-300 py-1 pl-2 pr-7 text-sm focus:border-indigo-600 focus:ring-indigo-600"
                >
                    <option value="">{{ t("projects.create_role.status_moves.any") }}</option>
                    <option
                        v-for="status in statusesByTable[editor.tableId] || []"
                        :key="status.id"
                        :value="status.id"
                    >
                        {{ status.name }}
                    </option>
                </select>
                <span class="text-gray-400">→</span>
                <select
                    v-model="move.to"
                    :aria-label="t('projects.create_role.status_moves.to_label')"
                    class="rounded-md border-gray-300 py-1 pl-2 pr-7 text-sm focus:border-indigo-600 focus:ring-indigo-600"
                >
                    <option
                        v-for="status in statusesByTable[editor.tableId] || []"
                        :key="status.id"
                        :value="status.id"
                    >
                        {{ status.name }}
                    </option>
                </select>
                <label class="flex items-center gap-1 text-xs text-gray-600">
                    <input
                        v-model="move.locks"
                        type="checkbox"
                        class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                    />
                    {{ t("projects.create_role.status_moves.locks") }}
                </label>
                <button
                    type="button"
                    class="text-xs font-medium text-gray-500 hover:text-gray-700"
                    @click="editor.moves.splice(i, 1)"
                >
                    {{ t("projects.create_role.row_rules.remove") }}
                </button>
            </div>

            <button
                v-if="editor.tableId"
                type="button"
                class="self-start text-sm font-medium text-indigo-600 hover:text-indigo-500"
                @click="addMove"
            >
                + {{ t("projects.create_role.status_moves.add_move") }}
            </button>

            <p v-if="editor.incomplete" role="alert" class="text-xs text-red-600">
                {{ t("projects.create_role.status_moves.incomplete") }}
            </p>

            <div class="flex justify-end gap-3">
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
            + {{ t("projects.create_role.status_moves.add") }}
        </button>
    </div>
</template>

<script setup>
import { computed, reactive, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { movesByTable, setTableMoves } from "@/utils/projects/roleStatusMoves";
import { tableDisplayNames } from "@/utils/projects/gridView";

const props = defineProps({
    workspaceId: { type: String, required: true },
    tables: { type: Array, required: true },
    modelValue: { type: Array, required: true },
});

const emit = defineEmits(["update:modelValue"]);

const alertStore = useAlertStore();

const groups = computed(() => movesByTable(props.modelValue));
const statusesByTable = reactive({});
const editor = ref(null);

function update(moves) {
    emit("update:modelValue", moves);
}

const tableNames = computed(() => tableDisplayNames(props.tables));

function tableName(tableId) {
    return tableNames.value[tableId] ?? tableId;
}

function statusName(tableId, statusId) {
    if (!statusId) return t.value("projects.create_role.status_moves.any");

    return (statusesByTable[tableId] || []).find((s) => s.id === statusId)?.name || statusId;
}

async function loadStatuses(tableId) {
    if (!tableId || statusesByTable[tableId]) return;

    try {
        const res = await workspaceService.getTableStatusesForRoleEditor(
            props.workspaceId,
            tableId,
        );

        statusesByTable[tableId] = res.data || [];
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }
}

function movesFor(tableId) {
    const existing = groups.value.find((g) => g.tableId === tableId);

    return existing ? existing.moves.map((m) => ({ ...m })) : [];
}

async function openEditor(tableId) {
    await loadStatuses(tableId);
    editor.value = { tableId, moves: movesFor(tableId) };
}

async function onTableChange() {
    await loadStatuses(editor.value.tableId);
    editor.value.moves = movesFor(editor.value.tableId);
}

function addMove() {
    const [first] = statusesByTable[editor.value.tableId] || [];

    editor.value.moves.push({ from: "", to: first?.id || "", locks: false });
}

function saveEditor() {
    const { tableId, moves } = editor.value;

    if (moves.some((m) => !m.to || m.from === m.to)) {
        editor.value.incomplete = true;

        return;
    }

    update(setTableMoves(props.modelValue, tableId, moves));
    editor.value = null;
}

watch(
    groups,
    async (current) => {
        for (const group of current) {
            await loadStatuses(group.tableId);
        }
    },
    { immediate: true },
);
</script>
