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
                handle=".drag-handle"
                class="space-y-3"
                @update:model-value="emit('reorder', $event)"
            >
                <template #item="{ element: section, index }">
                    <SectionCard
                        v-bind="$attrs"
                        :section="section"
                        :app-workspace-id="workspaceId"
                        :can-move-up="index > 0"
                        :can-move-down="index < app.sections.length - 1"
                        :all-sections="app.sections"
                        :expand-field-request="fieldExpandRequest[section.id]"
                        :show-name-fill-error="!!nameFillErrors[section.id]"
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
import draggable from "vuedraggable";
import { ArrowLeftIcon } from "@heroicons/vue/24/outline";
import { t } from "@/i18n/index.js";
import AppTablesPanel from "@/components/Projects/AppBuilder/AppTablesPanel.vue";
import SectionCard from "@/components/Projects/AppBuilder/SectionCard.vue";

defineOptions({ inheritAttrs: false });

defineProps({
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

const emit = defineEmits(["addSection", "reorder"]);
</script>
