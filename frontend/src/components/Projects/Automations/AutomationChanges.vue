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
            <div class="flex justify-end">
                <BaseButton
                    type="button"
                    size="small"
                    variant="secondary"
                    :prepend-icon="ArrowPathIcon"
                    @click="load"
                >
                    {{ t("projects.automations.refresh") }}
                </BaseButton>
            </div>
        </template>

        <template #empty>
            {{ t("projects.automations.no_changes") }}
        </template>

        <template #created_at="{ item }">
            {{ getDateAndTime(item.created_at) }}
        </template>

        <template #who="{ item }">
            {{ item.user_id ? item.user_name : t("projects.automations.system") }}
        </template>

        <template #what="{ item }">
            {{ describe(item) }}
        </template>
    </DataTable>
</template>

<script setup>
import { computed, onMounted, ref } from "vue";
import { ArrowPathIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import BaseButton from "@/components/BaseButton.vue";
import DataTable from "@/components/DataTable.vue";
import useDateOperations from "@/composables/useDateOperations.js";
import automationService from "@/services/automationService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { automationReason } from "@/utils/projects/automationTexts.js";

const props = defineProps({
    workspaceId: { type: String, required: true },
    automation: { type: Object, required: true },
});

const limit = 25;
const { getDateAndTime } = useDateOperations();
const offset = ref(0);
const items = ref([]);
const total = ref(0);
const loading = ref(false);

const currentPage = computed(() => Math.floor(offset.value / limit) + 1);

const columns = computed(() => [
    { key: "created_at", label: t.value("projects.automations.time") },
    { key: "who", label: t.value("projects.automations.who") },
    { key: "what", label: t.value("projects.automations.what") },
]);

function describe(item) {
    const details = item.details || {};

    return t.value(`projects.automations.did_${item.action}`, {
        reason: automationReason(details.reason || ""),
        from: details.from || "—",
        channel: details.channel || "",
    });
}

async function load() {
    loading.value = true;

    try {
        const res = await automationService.activity(props.workspaceId, props.automation.id, {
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

function goToPage(page) {
    offset.value = (page - 1) * limit;
    load();
}

onMounted(load);
</script>
