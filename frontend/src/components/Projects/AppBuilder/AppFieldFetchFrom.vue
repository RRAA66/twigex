<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div>
        <div class="grid grid-cols-2 items-end gap-3">
            <BaseSelect
                :model-value="field.fetchFromField || ''"
                :label="t('projects.app_builder.field.fetch_from_label')"
                :options="pickerOptions"
                @update:model-value="choosePicker"
            />
            <div v-if="loading" class="flex h-9 items-center">
                <BaseSpinner size="sm" class="text-indigo-600" :label="t('common.label.loading')" />
            </div>
            <BaseSelect
                v-else
                :model-value="field.fetchFromCol || ''"
                :label="t('projects.app_builder.field.fetch_column_label')"
                :options="columnOptions"
                :disabled="!field.fetchFromField"
                @update:model-value="
                    emit('update', {
                        fetchFromField: field.fetchFromField || '',
                        fetchFromCol: $event,
                    })
                "
            />
        </div>
        <p class="mt-1 text-xs text-gray-500">
            {{ t("projects.app_builder.field.fetch_from_hint") }}
        </p>
    </div>
</template>

<script setup>
import { computed, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import BaseSelect from "@/components/BaseSelect.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";

const props = defineProps({
    field: {
        type: Object,
        required: true,
    },
    pickers: {
        type: Array,
        default: () => [],
    },
    workspaceId: {
        type: String,
        required: true,
    },
});

const emit = defineEmits(["update"]);

const alertStore = useAlertStore();

const columns = ref([]);
const loading = ref(false);

let loadRequest = 0;

const pickerOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.field.picker_field_placeholder") },
    ...props.pickers.map((p) => ({ value: p.name, label: p.label || p.name })),
]);

const columnOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.field.column_placeholder") },
    ...columns.value.map((col) => ({ value: col.name, label: col.display_name || col.name })),
]);

async function loadColumns(pickerName) {
    const request = ++loadRequest;
    const picker = props.pickers.find((p) => p.name === pickerName);
    const tableId = picker?.parentTableId || picker?.linkedId;

    columns.value = [];
    if (!tableId) return;

    loading.value = true;
    try {
        const { data } = await appService.getTableFieldsForApp(props.workspaceId, tableId);

        if (request === loadRequest) columns.value = data || [];
    } catch (err) {
        if (request === loadRequest) alertStore.showError(extractErrorMessage(err));
    } finally {
        if (request === loadRequest) loading.value = false;
    }
}

function choosePicker(pickerName) {
    emit("update", { fetchFromField: pickerName, fetchFromCol: "" });
}

watch(() => props.field.fetchFromField, loadColumns, { immediate: true });
</script>
