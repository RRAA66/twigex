<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <DataTable
        :columns="columns"
        :items="items"
        :loading="loading"
        :total-items="total"
        :current-page="currentPage"
        :items-per-page="limit"
        @update:current-page="goToPage"
    >
        <template #toolbar>
            <div class="flex flex-wrap items-end gap-3">
                <BaseSelect
                    v-model="status"
                    class="w-44"
                    :options="statusOptions"
                    :label="t('projects.automations.status')"
                    label-class="mb-1 block text-xs font-medium text-gray-600"
                />
                <BaseButton
                    type="button"
                    size="small"
                    variant="secondary"
                    class="ml-auto"
                    :prepend-icon="ArrowPathIcon"
                    @click="load"
                >
                    {{ t("projects.automations.refresh") }}
                </BaseButton>
            </div>
        </template>

        <template #empty>
            {{ t("projects.automations.no_runs") }}
        </template>

        <template #created_at="{ item }">
            {{ getDateAndTime(item.created_at) }}
        </template>

        <template #status="{ item }">
            <AutomationStateBadge :state="item.status" />
        </template>

        <template #row="{ item }">
            {{
                item.rows_count > 1
                    ? t("projects.automations.rows_count", { count: item.rows_count })
                    : item.row_name || item.row_id
            }}
        </template>

        <template #details="{ item }">
            <div class="max-w-md">
                <p v-if="item.error" class="truncate" :title="automationRunReason(item.error)">
                    {{ automationRunReason(item.error) }}
                </p>
                <button
                    v-if="item.status === 'failed' && automation.state === 'on'"
                    type="button"
                    class="text-xs font-medium text-indigo-600 hover:text-indigo-500"
                    :disabled="retrying === item.id"
                    @click="retry(item)"
                >
                    {{ t("projects.automations.retry") }}
                </button>
                <template v-for="(step, i) in item.steps || []" :key="i">
                    <p class="truncate" :title="step.output">{{ step.output }}</p>
                    <RouterLink
                        v-if="step.post_id && item.channel_name"
                        :to="{ name: 'chat', params: { chatId: step.channel_id } }"
                        class="text-xs font-medium text-indigo-600 hover:text-indigo-500"
                    >
                        {{
                            t("projects.automations.open_channel", {
                                channel: item.channel_name,
                            })
                        }}
                    </RouterLink>
                    <ul v-if="step.reasons?.length" class="text-xs text-gray-600">
                        <li v-for="(reason, j) in step.reasons" :key="j">
                            {{ automationWhy(reason) }}
                        </li>
                    </ul>
                    <ul v-if="step.receivers?.length" class="text-xs text-gray-600">
                        <li v-for="(receiver, j) in step.receivers" :key="j">
                            {{ receiverText(receiver) }}
                        </li>
                    </ul>
                </template>
            </div>
        </template>
    </DataTable>
</template>

<script setup>
import { computed, onMounted, ref, watch } from "vue";
import { ArrowPathIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import BaseButton from "@/components/BaseButton.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import DataTable from "@/components/DataTable.vue";
import useDateOperations from "@/composables/useDateOperations.js";
import automationService from "@/services/automationService";
import { useAlertStore } from "@/store/alerts";
import { automationRunReason, automationWhy } from "@/utils/projects/automationTexts.js";
import { extractErrorMessage } from "@/utils/errors";
import AutomationStateBadge from "./AutomationStateBadge.vue";

const props = defineProps({
    workspaceId: { type: String, required: true },
    automation: { type: Object, required: true },
});

const statuses = ["done", "skipped", "failed", "queued", "test"];
const limit = 25;
const { getDateAndTime } = useDateOperations();
const status = ref("");
const offset = ref(0);
const items = ref([]);
const total = ref(0);
const loading = ref(false);
const retrying = ref("");

const currentPage = computed(() => Math.floor(offset.value / limit) + 1);

const statusOptions = computed(() => [
    { value: "", label: t.value("projects.automations.all_statuses") },
    ...statuses.map((s) => ({ value: s, label: t.value(`projects.automations.status_${s}`) })),
]);

const columns = computed(() => [
    { key: "created_at", label: t.value("projects.automations.time") },
    { key: "status", label: t.value("projects.automations.status") },
    { key: "row", label: t.value("projects.automations.row") },
    { key: "attempt", label: t.value("projects.automations.attempts"), align: "right" },
    { key: "details", label: t.value("projects.automations.details") },
]);

async function load() {
    loading.value = true;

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
    } finally {
        loading.value = false;
    }
}

async function retry(run) {
    retrying.value = run.id;

    try {
        await automationService.retryRun(props.workspaceId, props.automation.id, run.id);
        useAlertStore().showSuccess(t.value("projects.automations.retry_queued"));
        await load();
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    } finally {
        retrying.value = "";
    }
}

// receiverText says how a person's message went; a reason about the person
// themselves already names them.
function receiverText(receiver) {
    const name = receiver.name || t.value("projects.automations.receiver_hidden");

    if (receiver.status === "done") {
        return `${name}: ${t.value("projects.automations.receiver_sent")}`;
    }

    const why = automationWhy(receiver.reason);

    if (why && receiver.user_id && receiver.reason.user_id === receiver.user_id) {
        return why;
    }

    return `${name}: ${why || automationRunReason(receiver.error) || receiver.status}`;
}

function goToPage(page) {
    offset.value = (page - 1) * limit;
    load();
}

watch(status, () => {
    offset.value = 0;
    load();
});

onMounted(load);
</script>
