<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="overflow-hidden rounded-lg border border-gray-200 bg-white shadow-sm">
        <div class="flex items-center gap-x-3 border-b border-gray-200 px-4 py-2">
            <Bars2Icon
                class="app-section-drag-handle h-4 w-4 shrink-0 cursor-grab text-gray-300"
                aria-hidden="true"
            />
            <span class="min-w-0 flex-1 truncate text-sm font-semibold text-gray-900">
                {{ section.tableName }}
            </span>
            <span
                v-if="section.workspaceId && section.workspaceId !== workspaceId"
                class="shrink-0 rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-500"
            >
                {{ section.workspaceName }}
            </span>
            <BaseSelect
                class="w-36 shrink-0"
                :model-value="section.permLevel || 0"
                :label="t('projects.app_builder.section.perm_label')"
                hide-label
                :options="permLevelOptions"
                @update:model-value="
                    emit('updateSection', section.id, { permLevel: Number($event) })
                "
            />
            <BaseSelect
                class="w-32 shrink-0"
                :model-value="section.sectionType"
                :label="t('projects.app_builder.section.type_label')"
                hide-label
                :options="sectionTypeOptions"
                :disabled="section.hasSubmissions"
                @update:model-value="emit('changeType', section.id, $event)"
            />
            <div class="flex shrink-0 items-center gap-x-1">
                <button
                    type="button"
                    class="rounded p-0.5 text-gray-400 hover:text-gray-600 disabled:cursor-default disabled:opacity-30"
                    :disabled="!canMoveUp"
                    :aria-label="t('projects.app_builder.section.move_up')"
                    @click="emit('move', section.id, -1)"
                >
                    <ChevronUpIcon class="h-4 w-4" aria-hidden="true" />
                </button>
                <button
                    type="button"
                    class="rounded p-0.5 text-gray-400 hover:text-gray-600 disabled:cursor-default disabled:opacity-30"
                    :disabled="!canMoveDown"
                    :aria-label="t('projects.app_builder.section.move_down')"
                    @click="emit('move', section.id, 1)"
                >
                    <ChevronDownIcon class="h-4 w-4" aria-hidden="true" />
                </button>
                <button
                    v-if="!section.hasSubmissions"
                    type="button"
                    class="rounded p-0.5 text-gray-400 hover:text-red-600"
                    :aria-label="t('projects.app_builder.section.remove')"
                    @click="emit('remove', section.id)"
                >
                    <XMarkIcon class="h-4 w-4" aria-hidden="true" />
                </button>
                <span v-else class="p-0.5">
                    <LockClosedIcon class="h-4 w-4 text-gray-300" aria-hidden="true" />
                    <span class="sr-only">{{ t("projects.app_builder.section.locked") }}</span>
                </span>
            </div>
        </div>

        <draggable
            v-if="section.fields.length"
            :model-value="section.fields"
            item-key="headerId"
            handle=".app-field-drag-handle"
            :force-fallback="true"
            @update:model-value="emit('updateSection', section.id, { fields: $event })"
        >
            <template #item="{ element: field }">
                <AppFieldRow
                    :field="field"
                    :section="section"
                    @update="emit('updateField', section.id, field.name, $event)"
                />
            </template>
        </draggable>
        <p v-else class="px-4 py-3 text-sm text-gray-500">
            {{ t("projects.app_builder.no_fields") }}
        </p>
    </div>
</template>

<script setup>
import { computed } from "vue";
import draggable from "vuedraggable";
import {
    Bars2Icon,
    ChevronDownIcon,
    ChevronUpIcon,
    LockClosedIcon,
    XMarkIcon,
} from "@heroicons/vue/24/outline";
import { t } from "@/i18n/index.js";
import BaseSelect from "@/components/BaseSelect.vue";
import AppFieldRow from "@/components/Projects/AppBuilder/AppFieldRow.vue";

defineProps({
    section: {
        type: Object,
        required: true,
    },
    workspaceId: {
        type: String,
        required: true,
    },
    canMoveUp: {
        type: Boolean,
        default: false,
    },
    canMoveDown: {
        type: Boolean,
        default: false,
    },
});

const emit = defineEmits(["updateSection", "updateField", "changeType", "move", "remove"]);

const permLevelOptions = computed(() => [
    { value: 0, label: t.value("projects.app_builder.perm.everyone") },
    { value: 1, label: t.value("projects.app_builder.perm.restricted") },
    { value: 2, label: t.value("projects.app_builder.perm.confidential") },
    ...[3, 4, 5].map((n) => ({
        value: n,
        label: t.value("projects.app_builder.perm.level_n", { n }),
    })),
]);

const sectionTypeOptions = computed(() =>
    ["form", "repeating", "list"].map((type) => ({
        value: type,
        label: t.value(`projects.app_builder.section_type.${type}`),
    })),
);
</script>
