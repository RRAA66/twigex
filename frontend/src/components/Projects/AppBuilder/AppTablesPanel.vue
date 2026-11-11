<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <aside class="w-60 shrink-0 space-y-4 overflow-y-auto border-r border-gray-200 bg-white p-4">
        <h3
            class="border-b border-gray-100 pb-2 text-xs font-semibold uppercase tracking-wide text-gray-500"
        >
            {{ t("projects.app_builder.workspace_tables") }}
        </h3>

        <div v-if="loading" class="flex justify-center py-6">
            <BaseSpinner size="sm" class="text-indigo-600" :label="t('common.label.loading')" />
        </div>

        <p v-else-if="!groups.length" class="text-sm text-gray-500">
            {{ t("projects.app_builder.no_tables") }}
        </p>

        <div v-for="(group, index) in groups" :key="group.name">
            <button
                type="button"
                class="flex w-full items-center gap-x-1.5 rounded py-1 text-left text-xs font-semibold uppercase tracking-wide text-gray-500 hover:text-gray-700 focus:outline-none focus-visible:ring-2 focus-visible:ring-indigo-600"
                :aria-expanded="expanded.has(group.name)"
                :aria-controls="`${id}-group-${index}`"
                @click="toggleGroup(group.name)"
            >
                <ChevronRightIcon
                    :class="[
                        'h-3 w-3 shrink-0 text-gray-400 transition-transform',
                        expanded.has(group.name) ? 'rotate-90' : '',
                    ]"
                    aria-hidden="true"
                />
                <span class="truncate">{{ group.name }}</span>
            </button>
            <ul v-show="expanded.has(group.name)" :id="`${id}-group-${index}`" class="mt-1">
                <li v-for="table in group.tables" :key="table.id">
                    <button
                        type="button"
                        :disabled="isAdded(table.id)"
                        :class="[
                            'flex w-full items-center gap-x-2 rounded-md px-2 py-1.5 text-left text-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-indigo-600',
                            isAdded(table.id)
                                ? 'cursor-default text-gray-300'
                                : 'text-gray-700 hover:bg-indigo-50 hover:text-indigo-700',
                        ]"
                        @click="emit('add', table)"
                    >
                        <TableCellsIcon
                            :class="[
                                'h-4 w-4 shrink-0',
                                isAdded(table.id) ? 'text-gray-300' : 'text-indigo-400',
                            ]"
                            aria-hidden="true"
                        />
                        <span class="min-w-0 flex-1 truncate">
                            {{ table.displayName || table.name }}
                        </span>
                        <CheckIcon
                            v-if="isAdded(table.id)"
                            class="h-4 w-4 shrink-0 text-indigo-400"
                            aria-hidden="true"
                        />
                        <PlusIcon v-else class="h-4 w-4 shrink-0" aria-hidden="true" />
                    </button>
                </li>
            </ul>
        </div>
    </aside>
</template>

<script setup>
import { computed, ref, useId, watch } from "vue";
import { ChevronRightIcon, TableCellsIcon } from "@heroicons/vue/24/outline";
import { CheckIcon, PlusIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import BaseSpinner from "@/components/BaseSpinner.vue";

const props = defineProps({
    tables: {
        type: Array,
        default: () => [],
    },
    addedTableIds: {
        type: Array,
        default: () => [],
    },
    loading: {
        type: Boolean,
        default: false,
    },
});

const emit = defineEmits(["add"]);

const id = useId();

const expanded = ref(new Set());

// Linked and single-select tables only exist to feed pickers, so an app
// cannot be built on them.
const groups = computed(() => {
    const byWorkspace = {};

    for (const table of props.tables) {
        if (table.linked || table.singleSelect) continue;

        const name = table.workspaceName || t.value("projects.app_builder.workspace_default_name");

        (byWorkspace[name] ||= []).push(table);
    }

    return Object.entries(byWorkspace).map(([name, tables]) => ({ name, tables }));
});

function isAdded(tableId) {
    return props.addedTableIds.includes(tableId);
}

function toggleGroup(name) {
    const next = new Set(expanded.value);

    if (next.has(name)) next.delete(name);
    else next.add(name);

    expanded.value = next;
}

watch(
    groups,
    (list) => {
        if (list.length && !expanded.value.size) {
            expanded.value = new Set(list.map((g) => g.name));
        }
    },
    { immediate: true },
);
</script>
