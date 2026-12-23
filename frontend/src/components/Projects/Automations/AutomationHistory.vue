<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="space-y-3">
        <div class="flex items-center gap-3">
            <label class="text-sm text-gray-700" for="automation-run-status">
                {{ t("projects.automations.status") }}
            </label>
            <select
                id="automation-run-status"
                v-model="status"
                class="rounded-md border-0 py-1.5 pl-3 pr-8 text-sm ring-1 ring-inset ring-gray-300"
            >
                <option value="">{{ t("projects.automations.all_statuses") }}</option>
                <option v-for="s in statuses" :key="s" :value="s">
                    {{ t(`projects.automations.status_${s}`) }}
                </option>
            </select>
            <button type="button" class="text-sm text-indigo-600 hover:underline" @click="load">
                {{ t("projects.automations.refresh") }}
            </button>
        </div>

        <div class="overflow-x-auto rounded-lg ring-1 ring-gray-200">
            <table class="min-w-full divide-y divide-gray-200 text-sm">
                <thead class="bg-gray-50 text-left text-xs font-semibold text-gray-600">
                    <tr>
                        <th class="px-3 py-2">{{ t("projects.automations.time") }}</th>
                        <th class="px-3 py-2">{{ t("projects.automations.status") }}</th>
                        <th class="px-3 py-2">{{ t("projects.automations.row") }}</th>
                        <th class="px-3 py-2 text-right">
                            {{ t("projects.automations.attempts") }}
                        </th>
                        <th class="px-3 py-2">{{ t("projects.automations.details") }}</th>
                    </tr>
                </thead>
                <tbody class="divide-y divide-gray-100 bg-white">
                    <tr v-if="!items.length">
                        <td colspan="5" class="px-3 py-6 text-center text-gray-500">
                            {{ t("projects.automations.no_runs") }}
                        </td>
                    </tr>
                    <tr v-for="run in items" :key="run.id" class="align-top">
                        <td class="whitespace-nowrap px-3 py-2 text-gray-700">
                            {{ new Date(run.created_at * 1000).toLocaleString() }}
                        </td>
                        <td class="px-3 py-2"><AutomationStateBadge :state="run.status" /></td>
                        <td class="px-3 py-2 text-gray-700">
                            {{
                                run.rows_count > 1
                                    ? t("projects.automations.rows_count", {
                                          count: run.rows_count,
                                      })
                                    : run.row_name || run.row_id
                            }}
                        </td>
                        <td class="px-3 py-2 text-right text-gray-700">{{ run.attempt }}</td>
                        <td class="max-w-md px-3 py-2 text-gray-600">
                            <p v-if="run.error" class="text-xs">{{ run.error }}</p>
                            <p
                                v-for="(step, i) in run.steps || []"
                                :key="i"
                                class="truncate text-xs"
                                :title="step.output"
                            >
                                {{ step.output }}
                            </p>
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>

        <div class="flex items-center justify-between text-sm text-gray-600">
            <span>{{ t("projects.automations.runs_total", { count: total }) }}</span>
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
</template>

<script setup>
import { onMounted, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import automationService from "@/services/automationService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import AutomationStateBadge from "./AutomationStateBadge.vue";

const props = defineProps({
    workspaceId: { type: String, required: true },
    automation: { type: Object, required: true },
});

const statuses = ["done", "skipped", "failed", "queued"];
const limit = 25;
const status = ref("");
const offset = ref(0);
const items = ref([]);
const total = ref(0);

async function load() {
    try {
        const res = await automationService.runs(props.workspaceId, props.automation.id, {
            status: status.value,
            offset: offset.value,
            limit,
        });

        items.value = res.data.items || [];
        total.value = res.data.total || 0;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

function page(step) {
    offset.value = Math.max(0, offset.value + step * limit);
    load();
}

watch(status, () => {
    offset.value = 0;
    load();
});

onMounted(load);
</script>
