<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <template v-if="widgetKind === 'none'"></template>

    <BaseSelect
        v-else-if="widgetKind === 'status'"
        size="sm"
        class="flex-1 min-w-0"
        :model-value="modelValue"
        @update:model-value="$emit('update:modelValue', $event)"
        :options="statusOptions"
    >
        <template #selected="{ option }">
            <span v-if="option" class="flex items-center gap-1.5">
                <span
                    class="h-2 w-2 rounded-full flex-shrink-0"
                    :class="getStatusStyle(option).class"
                    :style="getStatusStyle(option).style"
                />
                <span class="truncate">{{ option.label }}</span>
            </span>
        </template>
        <template #option="{ option }">
            <span class="flex items-center gap-1.5">
                <span
                    class="h-2 w-2 rounded-full flex-shrink-0"
                    :class="getStatusStyle(option).class"
                    :style="getStatusStyle(option).style"
                />
                <span class="truncate">{{ option.label }}</span>
            </span>
        </template>
    </BaseSelect>

    <div
        v-else-if="widgetKind === 'linked' || widgetKind === 'assignee'"
        class="relative flex-1 min-w-0"
        ref="reference"
    >
        <button
            type="button"
            @click.stop="toggleDropdown"
            :class="[
                'flex items-center justify-between gap-1 w-full text-left bg-white',
                inputClass,
            ]"
        >
            <span class="flex min-w-0 items-center gap-1.5">
                <span v-if="widgetKind === 'assignee' && modelValue" class="h-4 w-4 flex-shrink-0">
                    <UserAvatar :user-id="modelValue" :name="selectedLabel" />
                </span>
                <span class="block truncate">{{ selectedLabel || placeholder }}</span>
            </span>
            <ChevronUpDownIcon class="h-3.5 w-3.5 text-gray-400 flex-shrink-0" />
        </button>
        <Teleport to="body">
            <div
                v-if="open"
                ref="floating"
                :style="floatingStyles"
                class="z-50 min-w-[12rem] rounded-md bg-white py-1 text-xs shadow-lg ring-1 ring-black/10 focus:outline-none"
                @click.stop
            >
                <div class="px-1 pb-1">
                    <input
                        ref="searchInput"
                        v-model="search"
                        type="text"
                        :placeholder="t('projects.filter_row.search_placeholder')"
                        class="block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                    />
                </div>
                <div
                    v-if="loading && !options.length"
                    class="px-3 py-1.5 text-gray-400 cursor-default"
                >
                    {{ t("projects.filter_row.loading_options") }}
                </div>
                <div v-else class="max-h-48 overflow-y-auto" @scroll="onScroll">
                    <div
                        v-for="opt in options"
                        :key="opt.id"
                        @click="selectOption(opt)"
                        :class="[
                            'flex items-center gap-1.5 px-3 py-1.5 cursor-pointer truncate',
                            opt.id === modelValue
                                ? 'bg-indigo-600 text-white'
                                : 'text-gray-700 hover:bg-indigo-50',
                        ]"
                    >
                        <span v-if="widgetKind === 'assignee'" class="h-4 w-4 flex-shrink-0">
                            <UserAvatar :user-id="opt.id" :name="opt.name" />
                        </span>
                        <span class="truncate">{{ opt.name }}</span>
                    </div>
                </div>
            </div>
        </Teleport>
    </div>

    <BaseSelect
        v-else-if="widgetKind === 'checkbox'"
        size="sm"
        class="flex-1 min-w-0"
        :model-value="modelValue"
        @update:model-value="$emit('update:modelValue', $event)"
        :options="checkboxOptions"
    />

    <input
        v-else-if="widgetKind === 'date'"
        type="date"
        :value="modelValue"
        @input="$emit('update:modelValue', $event.target.value)"
        :class="inputClass"
    />

    <input
        v-else
        type="text"
        :value="modelValue"
        @input="$emit('update:modelValue', $event.target.value)"
        :placeholder="placeholder"
        :class="inputClass"
    />
</template>

<script setup>
import { ref, reactive, computed, watch, onMounted, onUnmounted, nextTick } from "vue";
import { ChevronUpDownIcon } from "@heroicons/vue/20/solid";
import { useFloating, offset, flip, shift } from "@floating-ui/vue";
import { autoUpdate } from "@floating-ui/dom";
import { t } from "@/i18n/index.js";
import BaseSelect from "@/components/BaseSelect.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { getStatusStyle } from "@/utils/projects/cells.js";
import workspaceService from "@/services/workspaceService";
import { useUserStore } from "@/store/user";
import { conditionValueWidgetKind } from "@/utils/projects/conditionValueWidget";

const userStore = useUserStore();

const props = defineProps({
    modelValue: { type: String, default: "" },
    fieldType: { type: String, default: "text" },
    linkedId: { type: String, default: "" },
    parentTableId: { type: String, default: "" },
    operator: { type: String, default: "equals" },
    workspaceId: { type: String, required: true },
    tableId: { type: String, default: "" },
    placeholder: { type: String, default: "" },
    // Matches BaseSelect's size="sm" tier exactly (py-1/text-xs, same ring
    // and focus colors) — this field always sits beside two sm BaseSelects
    // in a condition row, so it needs their height, not the larger dialog
    // tier's.
    inputClass: {
        type: String,
        default:
            "flex-1 min-w-0 rounded-md border-0 bg-white py-1 pl-2 pr-2 text-xs text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:outline-none focus:ring-2 focus:ring-indigo-600",
    },
});
const emit = defineEmits(["update:modelValue"]);

const widgetKind = computed(() =>
    conditionValueWidgetKind(props.fieldType, props.operator, props.linkedId, props.parentTableId),
);

const checkboxOptions = computed(() => [
    { value: "true", label: t.value("projects.filter_row.yes") },
    { value: "false", label: t.value("projects.filter_row.no") },
]);

// Status options: the field's own table always resolves its one built-in
// "status" column, cached per table so re-opening the same section's
// conditions doesn't refetch.
const statusCache = {};
const statusOptions = ref([]);

async function loadStatusOptions() {
    if (!props.tableId) return;
    if (statusCache[props.tableId]) {
        statusOptions.value = statusCache[props.tableId];

        return;
    }

    try {
        const res = await workspaceService.getTableStatusTypes(props.workspaceId, props.tableId);
        const opts = (res?.data?.options || []).map((o) => ({
            value: o.id,
            label: o.name,
            color: o.color,
        }));

        statusCache[props.tableId] = opts;
        statusOptions.value = opts;
    } catch {
        statusOptions.value = [];
    }
}

watch(
    () => [widgetKind.value, props.tableId],
    () => {
        if (widgetKind.value === "status") loadStatusOptions();
    },
    { immediate: true },
);

// Linked-record picker: the field's own target table, resolved the same way
// SubmitPublicApp resolves it server-side — parentTableId is the real data
// table; linkedId is only the junction row's id, kept as a fallback.
const linkedTableId = computed(() => props.parentTableId || props.linkedId);

const reference = ref(null);
const floating = ref(null);
const open = ref(false);
const search = ref("");
const options = ref([]);
const loading = ref(false);
const hasMore = ref(true);
const searchInput = ref(null);
const resolvedNames = reactive({});
const PAGE_SIZE = 50;
let requestSeq = 0;

const { floatingStyles } = useFloating(reference, floating, {
    strategy: "fixed",
    placement: "bottom-start",
    middleware: [offset(2), flip({ padding: 8 }), shift({ padding: 8 })],
    whileElementsMounted: autoUpdate,
});

// Switching which field a condition is about must not leave the previous
// field's loaded dropdown options (e.g. a list of people) showing under the
// new field's picker (e.g. a list of customers) — reset on every field
// switch, not just when the dropdown is reopened.
watch([widgetKind, linkedTableId], () => {
    open.value = false;
    search.value = "";
    options.value = [];
    hasMore.value = true;
    for (const key of Object.keys(resolvedNames)) delete resolvedNames[key];
});

const selectedLabel = computed(() => {
    if (!props.modelValue) return "";

    return resolvedNames[props.modelValue] || props.modelValue;
});

async function fetchPage(offset) {
    if (widgetKind.value === "assignee") {
        const res = await workspaceService.searchWorkspaceMembers(
            props.workspaceId,
            search.value.trim(),
            PAGE_SIZE,
            offset,
        );

        return (res.data || []).map((u) => ({ id: u.id, name: `${u.name} ${u.lastname}`.trim() }));
    }

    if (!linkedTableId.value) return [];
    const res = await workspaceService.getLinkedRecordsLite(
        props.workspaceId,
        linkedTableId.value,
        {
            q: search.value.trim(),
            limit: PAGE_SIZE,
            offset,
        },
    );

    return res.data || [];
}

async function loadPage(reset) {
    if (widgetKind.value === "linked" && !linkedTableId.value) return;
    if (!reset && (loading.value || !hasMore.value)) return;
    const seq = ++requestSeq;

    if (reset) {
        options.value = [];
        hasMore.value = true;
    }

    loading.value = true;
    try {
        const page = await fetchPage(options.value.length);

        if (seq !== requestSeq) return;
        for (const row of page) resolvedNames[row.id] = row.name;
        options.value = [...options.value, ...page];
        hasMore.value = page.length === PAGE_SIZE;
    } catch {
        // Leave whatever page was already loaded.
    } finally {
        if (seq === requestSeq) loading.value = false;
    }
}

function toggleDropdown() {
    if (open.value) {
        open.value = false;

        return;
    }

    open.value = true;
    search.value = "";
    if (!options.value.length) loadPage(true);
    nextTick(() => searchInput.value?.focus());
}

function selectOption(opt) {
    resolvedNames[opt.id] = opt.name;
    emit("update:modelValue", opt.id);
    open.value = false;
}

function onScroll(e) {
    if (e.target.scrollTop + e.target.clientHeight >= e.target.scrollHeight - 80) {
        loadPage(false);
    }
}

function closeOnOutsideClick() {
    open.value = false;
}

onMounted(() => document.addEventListener("click", closeOnOutsideClick));
onUnmounted(() => document.removeEventListener("click", closeOnOutsideClick));

let searchTimer = null;

watch(search, () => {
    if (!open.value) return;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => loadPage(true), 250);
});
onUnmounted(() => clearTimeout(searchTimer));

// Resolve an already-stored value's display name (editing an existing
// condition) without waiting for the dropdown to be opened.
watch(
    () => [widgetKind.value, props.modelValue, linkedTableId.value],
    async ([kind, value, tableId]) => {
        if (!value || resolvedNames[value]) return;

        if (kind === "assignee") {
            const u = userStore.getUserById(value);

            if (u) resolvedNames[value] = `${u.name} ${u.lastname}`.trim();

            return;
        }

        if (kind !== "linked" || !tableId) return;
        try {
            const res = await workspaceService.getLinkedRecordsLite(props.workspaceId, tableId, {
                ids: value,
            });
            const row = (res.data || [])[0];

            if (row) resolvedNames[value] = row.name;
        } catch {
            // The raw id stays as the label.
        }
    },
    { immediate: true },
);
</script>
