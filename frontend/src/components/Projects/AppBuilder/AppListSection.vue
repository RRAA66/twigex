<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div v-if="!data" class="flex justify-center py-4">
        <BaseSpinner size="sm" :label="t('common.label.loading')" />
    </div>
    <p v-else-if="!data.rows?.length && !search" class="py-2 text-sm text-gray-500">
        {{ t("projects.app_builder.list_empty") }}
    </p>
    <div v-else class="space-y-3">
        <div class="flex items-center gap-x-2">
            <template v-if="searchable">
                <label :for="searchId" class="sr-only">{{ t("common.placeholder.search") }}</label>
                <input
                    :id="searchId"
                    v-model="search"
                    type="search"
                    :placeholder="t('projects.app_builder.list_search')"
                    class="block w-full rounded-md border-0 px-3 py-1.5 text-sm text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600"
                    @input="onSearch"
                />
            </template>
            <span
                v-if="selected?.size"
                class="shrink-0 rounded-full bg-indigo-50 px-2 py-0.5 text-xs font-medium text-indigo-700"
                role="status"
            >
                {{ t("projects.app_builder.list_selected_count", { count: selected.size }) }}
            </span>
        </div>

        <div class="max-h-64 overflow-auto rounded-lg ring-1 ring-gray-200">
            <table class="min-w-full divide-y divide-gray-200">
                <thead class="sticky top-0 z-10 bg-gray-50">
                    <tr>
                        <th scope="col" class="w-8 px-3 py-2">
                            <span class="sr-only">{{ t("projects.app_builder.list_select") }}</span>
                        </th>
                        <th
                            v-for="col in data.columns"
                            :key="col.key"
                            scope="col"
                            class="whitespace-nowrap px-3 py-2 text-left text-xs font-semibold text-gray-900"
                        >
                            {{ appFieldLabel({ header_name: col.key, label: col.label }, t) }}
                        </th>
                    </tr>
                </thead>
                <tbody class="divide-y divide-gray-200 bg-white">
                    <tr v-if="!data.rows?.length">
                        <td
                            :colspan="data.columns.length + 1"
                            class="px-3 py-2 text-sm text-gray-500"
                        >
                            {{ t("common.label.no_results") }}
                        </td>
                    </tr>
                    <tr
                        v-for="row in shownRows"
                        :key="row.id"
                        class="cursor-pointer"
                        :class="
                            isSelected(row)
                                ? 'bg-indigo-50 hover:bg-indigo-100'
                                : 'hover:bg-gray-50'
                        "
                        @click="toggle(row)"
                    >
                        <td class="px-3 py-2">
                            <input
                                type="checkbox"
                                :checked="isSelected(row)"
                                :disabled="disabled"
                                :aria-label="rowLabel(row)"
                                class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                                @click.stop="toggle(row)"
                            />
                        </td>
                        <td
                            v-for="col in data.columns"
                            :key="col.key"
                            class="whitespace-nowrap px-3 py-2 text-sm text-gray-700"
                        >
                            <span
                                v-if="row[col.key]?.color"
                                class="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium text-white"
                                :style="{ backgroundColor: row[col.key].color }"
                            >
                                {{ row[col.key].name }}
                            </span>
                            <span
                                v-else-if="Array.isArray(row[col.key])"
                                class="flex flex-wrap gap-1"
                            >
                                <span
                                    v-for="item in row[col.key]"
                                    :key="item.id"
                                    class="rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-700"
                                >
                                    {{ item.name }}
                                </span>
                            </span>
                            <template v-else>{{ formatListCell(row[col.key]) }}</template>
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>

        <BaseButton
            v-if="data.rows.length < data.total"
            type="button"
            size="small"
            variant="secondary"
            class="w-full justify-center"
            :is-loading="loading"
            @click="loadMore"
        >
            {{
                t("projects.app_builder.list_load_more_count", {
                    count: data.total - data.rows.length,
                })
            }}
        </BaseButton>
    </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, shallowReactive, useId } from "vue";
import { t } from "@/i18n/index.js";
import { appFieldLabel } from "@/utils/projects/appSectionSync";
import {
    formatListCell,
    usePublicAppListSection,
} from "@/composables/projects/usePublicAppListSection";
import BaseButton from "@/components/BaseButton.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";

const props = defineProps({
    token: { type: String, required: true },
    sectionId: { type: String, required: true },
    selected: { type: Set, default: null },
    disabled: { type: Boolean, default: false },
});

const emit = defineEmits(["toggle"]);

const { data, search, loading, load, loadMore, onSearch, stop } = usePublicAppListSection(
    () => props.token,
    () => props.sectionId,
);

const searchId = useId();

const searchable = computed(() => data.value?.columns?.some((col) => col.key === "name"));

// Ticked rows are only known from the pages they were ticked on, so they are
// kept here to stay in sight when a search or page change leaves them out.
const ticked = shallowReactive(new Map());

const shownRows = computed(() => {
    const listed = new Set(data.value.rows.map((row) => row.id));
    const hidden = [...ticked.values()].filter((row) => isSelected(row) && !listed.has(row.id));

    return [...hidden, ...data.value.rows];
});

function isSelected(row) {
    return props.selected?.has(row.id) ?? false;
}

function toggle(row) {
    if (props.disabled) return;

    ticked.set(row.id, row);
    emit("toggle", row.id);
}

function rowLabel(row) {
    return formatListCell(row.name) || t.value("projects.app_builder.list_select");
}

onMounted(() => {
    if (props.token) load();
});

onBeforeUnmount(stop);
</script>
