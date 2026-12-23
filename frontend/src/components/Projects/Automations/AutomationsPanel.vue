<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div>
        <AutomationBuilder
            v-if="editing"
            :workspace-id="workspaceId"
            :tables="tables"
            :automation="editing"
            @close="closeBuilder"
            @saved="onSaved"
        />

        <div v-else class="space-y-4">
            <div class="flex flex-wrap items-end justify-between gap-3">
                <div>
                    <h2 class="text-sm font-semibold text-gray-900">
                        {{ t("projects.automations.title") }}
                    </h2>
                    <p class="mt-1 text-sm text-gray-500">
                        {{ t("projects.automations.description") }}
                    </p>
                </div>
                <div class="flex items-center gap-3">
                    <label class="text-sm text-gray-700" for="automation-table-filter">
                        {{ t("projects.automations.table") }}
                    </label>
                    <select
                        id="automation-table-filter"
                        :value="tableFilter"
                        class="rounded-md border-0 py-1.5 pl-3 pr-8 text-sm text-gray-900 ring-1 ring-inset ring-gray-300 focus:ring-2 focus:ring-indigo-600"
                        @change="setTableFilter($event.target.value)"
                    >
                        <option value="">{{ t("projects.automations.all_tables") }}</option>
                        <option v-for="table in tables" :key="table.id" :value="table.id">
                            {{ tableTitle(table) }}
                        </option>
                    </select>
                    <button
                        type="button"
                        class="rounded-md bg-indigo-600 px-3 py-2 text-sm font-semibold text-white shadow-sm hover:bg-indigo-500"
                        @click="startNew"
                    >
                        {{ t("projects.automations.new") }}
                    </button>
                </div>
            </div>

            <div class="overflow-x-auto rounded-lg ring-1 ring-gray-200">
                <table class="min-w-full divide-y divide-gray-200 text-sm">
                    <thead class="bg-gray-50 text-left text-xs font-semibold text-gray-600">
                        <tr>
                            <th class="px-3 py-2">{{ t("projects.automations.name") }}</th>
                            <th class="px-3 py-2">{{ t("projects.automations.table") }}</th>
                            <th class="px-3 py-2">{{ t("projects.automations.trigger") }}</th>
                            <th class="px-3 py-2">{{ t("projects.automations.state") }}</th>
                            <th class="px-3 py-2">{{ t("projects.automations.owner") }}</th>
                            <th class="px-3 py-2">{{ t("projects.automations.last_run") }}</th>
                            <th class="px-3 py-2 text-right">
                                {{ t("projects.automations.runs_24h") }}
                            </th>
                            <th class="px-3 py-2 text-right">
                                {{ t("projects.automations.failures") }}
                            </th>
                            <th class="px-3 py-2"></th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-gray-100 bg-white">
                        <tr v-if="!loading && items.length === 0">
                            <td colspan="9" class="px-3 py-6 text-center text-gray-500">
                                {{ t("projects.automations.empty") }}
                            </td>
                        </tr>
                        <tr v-for="item in items" :key="item.id" class="hover:bg-gray-50">
                            <td class="px-3 py-2">
                                <button
                                    type="button"
                                    class="font-medium text-indigo-600 hover:underline"
                                    @click="open(item)"
                                >
                                    {{ item.name }}
                                </button>
                            </td>
                            <td class="px-3 py-2 text-gray-700">{{ item.table_name }}</td>
                            <td class="px-3 py-2 text-gray-700">{{ triggerLabel(item) }}</td>
                            <td class="px-3 py-2">
                                <AutomationStateBadge :state="item.state" />
                            </td>
                            <td class="px-3 py-2 text-gray-700">{{ item.owner_name }}</td>
                            <td class="px-3 py-2 text-gray-700">
                                <template v-if="item.last_run_at">
                                    <AutomationStateBadge :state="item.last_run_status" />
                                    <span class="ml-1 text-xs text-gray-500">
                                        {{ formatTime(item.last_run_at) }}
                                    </span>
                                </template>
                                <span v-else class="text-gray-400">—</span>
                            </td>
                            <td class="px-3 py-2 text-right text-gray-700">{{ item.runs_24h }}</td>
                            <td class="px-3 py-2 text-right text-gray-700">
                                {{ item.failed_24h }}
                            </td>
                            <td class="whitespace-nowrap px-3 py-2 text-right">
                                <button
                                    type="button"
                                    class="text-xs font-medium text-gray-600 hover:text-gray-900"
                                    @click="toggle(item)"
                                >
                                    {{
                                        item.state === "on"
                                            ? t("projects.automations.pause")
                                            : t("projects.automations.turn_on")
                                    }}
                                </button>
                                <button
                                    type="button"
                                    class="ml-3 text-xs font-medium text-red-600 hover:text-red-800"
                                    @click="remove(item)"
                                >
                                    {{ t("projects.automations.delete") }}
                                </button>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>

            <div class="flex items-center justify-between text-sm text-gray-600">
                <span>{{ t("projects.automations.count", { count: total }) }}</span>
                <div class="space-x-2">
                    <button
                        type="button"
                        class="rounded-md px-2 py-1 ring-1 ring-gray-300 disabled:opacity-40"
                        :disabled="offset === 0"
                        @click="page(-1)"
                    >
                        {{ t("projects.automations.previous") }}
                    </button>
                    <button
                        type="button"
                        class="rounded-md px-2 py-1 ring-1 ring-gray-300 disabled:opacity-40"
                        :disabled="offset + limit >= total"
                        @click="page(1)"
                    >
                        {{ t("projects.automations.next") }}
                    </button>
                </div>
            </div>
        </div>
    </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { t } from "@/i18n/index.js";
import automationService from "@/services/automationService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import AutomationBuilder from "./AutomationBuilder.vue";
import AutomationStateBadge from "./AutomationStateBadge.vue";

const props = defineProps({
    workspaceId: { type: String, required: true },
});

const route = useRoute();
const router = useRouter();
const limit = 20;

const tables = ref([]);
const items = ref([]);
const total = ref(0);
const offset = ref(0);
const loading = ref(false);
const editing = ref(null);

const tableFilter = computed(() => route.query.table || "");

function tableTitle(table) {
    return table.display_name?.Valid && table.display_name.String?.trim()
        ? table.display_name.String
        : table.name;
}

function triggerLabel(item) {
    return item.trigger_type === "row.created"
        ? t.value("projects.automations.trigger_created")
        : t.value("projects.automations.trigger_field_changed");
}

function formatTime(unix) {
    return new Date(unix * 1000).toLocaleString();
}

async function load() {
    loading.value = true;

    try {
        const res = await automationService.list(props.workspaceId, {
            table: tableFilter.value,
            offset: offset.value,
            limit,
        });

        items.value = res.data.items || [];
        total.value = res.data.total || 0;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    } finally {
        loading.value = false;
    }
}

function setTableFilter(table) {
    offset.value = 0;
    router.replace({ query: { ...route.query, table: table || undefined } });
}

function page(step) {
    offset.value = Math.max(0, offset.value + step * limit);
    load();
}

function startNew() {
    editing.value = {
        name: "",
        scope_type: "table",
        scope_id: tableFilter.value || tables.value[0]?.id || "",
        trigger_type: "row.created",
        trigger_config: {},
        conditions: { flatFilters: [], groups: [] },
        actions: [{ type: "chat.post", config: { channel_id: "", template: "" } }],
        state: "draft",
    };
}

function open(item) {
    editing.value = item;
}

function closeBuilder() {
    editing.value = null;
    load();
}

function onSaved(saved) {
    editing.value = saved;
}

async function toggle(item) {
    try {
        await automationService.setState(
            props.workspaceId,
            item.id,
            item.state === "on" ? "paused" : "on",
        );
        load();
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

async function remove(item) {
    if (!window.confirm(t.value("projects.automations.delete_confirm", { name: item.name }))) {
        return;
    }

    try {
        await automationService.remove(props.workspaceId, item.id);
        load();
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

watch(tableFilter, load);

onMounted(async () => {
    load();

    try {
        const res = await workspaceService.getWorkspaceTables(props.workspaceId, "nav");

        tables.value = (res.data || []).filter((table) => !table.linked && !table.single_select);
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
});
</script>
