<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="flex min-h-0 flex-1">
        <AppTablesPanel
            :tables="tables"
            :added-table-ids="app.sections.map((s) => s.tableId)"
            :loading="loadingTables"
            @add="emit('addSection', $event)"
        />

        <div class="flex-1 space-y-3 overflow-y-auto p-6">
            <draggable
                v-if="app.sections.length"
                :model-value="app.sections"
                item-key="id"
                handle=".app-section-drag-handle"
                :force-fallback="true"
                class="space-y-3"
                @update:model-value="emit('reorder', $event)"
            >
                <template #item="{ element: section, index }">
                    <AppSectionCard
                        :section="section"
                        :sections="app.sections"
                        :workspace-id="workspaceId"
                        :can-move-up="index > 0"
                        :can-move-down="index < app.sections.length - 1"
                        :expand-field="fieldExpandRequest[section.id]"
                        :name-fill-error="!!nameFillErrors[section.id]"
                        :calc-fields-by-table="calcFieldsByTable"
                        @update-section="(...args) => emit('updateSection', ...args)"
                        @update-field="(...args) => emit('updateField', ...args)"
                        @change-type="(...args) => emit('changeType', ...args)"
                        @move="(...args) => emit('move', ...args)"
                        @remove="emit('remove', $event)"
                        @apply-view="(...args) => emit('applyView', ...args)"
                    />
                </template>
            </draggable>
            <div v-else class="flex flex-col items-center gap-y-2 py-20 text-center">
                <ArrowLeftIcon class="h-8 w-8 text-gray-400" aria-hidden="true" />
                <p class="text-sm text-gray-500">
                    {{ t("projects.app_builder.add_section_hint") }}
                </p>
            </div>
        </div>
    </div>
</template>

<script setup>
import { reactive, watch } from "vue";
import draggable from "vuedraggable";
import { ArrowLeftIcon } from "@heroicons/vue/24/outline";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import AppTablesPanel from "@/components/Projects/AppBuilder/AppTablesPanel.vue";
import AppSectionCard from "@/components/Projects/AppBuilder/AppSectionCard.vue";

const props = defineProps({
    app: {
        type: Object,
        required: true,
    },
    workspaceId: {
        type: String,
        required: true,
    },
    tables: {
        type: Array,
        default: () => [],
    },
    loadingTables: {
        type: Boolean,
        default: false,
    },
    fieldExpandRequest: {
        type: Object,
        default: () => ({}),
    },
    nameFillErrors: {
        type: Object,
        default: () => ({}),
    },
});

const emit = defineEmits([
    "addSection",
    "reorder",
    "updateSection",
    "updateField",
    "changeType",
    "move",
    "remove",
    "applyView",
]);

const alertStore = useAlertStore();

const calcFieldsByTable = reactive({});

// One request per table however many form sections offer its totals; a
// failed one is forgotten so the next change asks again.
const calcFieldLoads = new Set();

async function loadCalcFields(section) {
    const tableId = section.tableId;

    if (calcFieldLoads.has(tableId)) return;
    calcFieldLoads.add(tableId);
    try {
        const { data } = await appService.getTableFieldsForApp(
            section.workspaceId || props.workspaceId,
            tableId,
        );

        calcFieldsByTable[tableId] = (data || []).filter((f) => f.field_type === "calculations");
    } catch (err) {
        calcFieldLoads.delete(tableId);
        alertStore.showError(extractErrorMessage(err));
    }
}

// Only a form section's fields can total up a repeating section.
watch(
    () => props.app.sections.map((s) => `${s.id}:${s.sectionType}:${s.tableId}`).join(),
    () => {
        if (!props.app.sections.some((s) => s.sectionType === "form")) return;

        for (const section of props.app.sections) {
            if (section.sectionType === "repeating" && section.tableId) loadCalcFields(section);
        }
    },
    { immediate: true },
);
</script>
