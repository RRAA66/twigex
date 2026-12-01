<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="overflow-hidden rounded-lg border border-gray-200 bg-white shadow-sm">
        <div class="flex items-center gap-x-3 border-b border-gray-200 px-4 py-2">
            <Bars2Icon
                class="app-section-drag-handle h-4 w-4 shrink-0 cursor-grab text-gray-300"
                aria-hidden="true"
            />
            <div class="flex min-w-0 flex-1 items-baseline gap-x-2">
                <input
                    type="text"
                    maxlength="255"
                    class="min-w-0 flex-1 truncate rounded border-0 bg-transparent px-1 py-0.5 text-sm font-semibold text-gray-900 hover:bg-gray-50 focus:bg-white focus:ring-2 focus:ring-inset focus:ring-indigo-600"
                    :value="section.title ?? section.tableName"
                    :placeholder="section.tableName"
                    :aria-label="t('projects.app_builder.section.title_label')"
                    @input="emit('updateSection', section.id, { title: $event.target.value })"
                />
                <span v-if="renamed" class="shrink-0 truncate text-xs text-gray-400">
                    {{ section.tableName }}
                </span>
            </div>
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

        <AppSectionOptions
            :section="section"
            @update="emit('updateSection', section.id, $event)"
            @apply-view="emit('applyView', section.id, $event)"
        />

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
                    :sections="sections"
                    :workspace-id="workspaceId"
                    :agg-options="aggOptions"
                    :expand="expandField === field.name"
                    :name-fill-error="nameFillError"
                    @update="emit('updateField', section.id, field.name, $event)"
                    @update-section="emit('updateSection', section.id, $event)"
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
import AppSectionOptions from "@/components/Projects/AppBuilder/AppSectionOptions.vue";

const props = defineProps({
    section: {
        type: Object,
        required: true,
    },
    sections: {
        type: Array,
        default: () => [],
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
    expandField: {
        type: String,
        default: "",
    },
    nameFillError: {
        type: Boolean,
        default: false,
    },
    // The calculation fields of each repeating section's table, by table id.
    calcFieldsByTable: {
        type: Object,
        default: () => ({}),
    },
});

const emit = defineEmits([
    "updateSection",
    "updateField",
    "changeType",
    "move",
    "remove",
    "applyView",
]);

const renamed = computed(() => {
    const title = (props.section.title || "").trim();

    return title !== "" && title !== props.section.tableName;
});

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

const aggOptions = computed(() => {
    const options = [{ value: "", label: t.value("projects.app_builder.none_option") }];

    for (const sec of props.sections) {
        if (sec.sectionType !== "repeating") continue;

        for (const f of props.calcFieldsByTable[sec.tableId] || []) {
            options.push({
                value: `${sec.id}::${f.name}`,
                label: `${sec.tableName || sec.name} → ${f.display_name || f.name}`,
            });
        }
    }

    return options;
});
</script>
