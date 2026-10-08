<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="flp-wrap" ref="wrapRef">
        <div class="flp-display" @click="toggleOpen">
            <template v-if="singleSelect">
                <span
                    v-if="displaySingle"
                    class="flp-tag"
                    :style="
                        displaySingle.color
                            ? { background: displaySingle.color + '22', color: displaySingle.color }
                            : {}
                    "
                >
                    {{ displaySingle.name }}
                </span>
                <span v-else class="flp-placeholder">{{
                    placeholder || t("projects.form_view.placeholder.select_option")
                }}</span>
            </template>
            <template v-else>
                <span
                    v-for="item in displayMulti"
                    :key="item.id"
                    class="flp-tag"
                    :style="item.color ? { background: item.color + '22', color: item.color } : {}"
                    >{{ item.name }}</span
                >
                <span v-if="displayMulti.length === 0" class="flp-placeholder">{{
                    placeholder || t("projects.form_view.placeholder.select_options")
                }}</span>
            </template>
            <svg
                class="flp-chevron"
                xmlns="http://www.w3.org/2000/svg"
                fill="none"
                viewBox="0 0 24 24"
                stroke-width="1.5"
                stroke="currentColor"
            >
                <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="m19.5 8.25-7.5 7.5-7.5-7.5"
                />
            </svg>
        </div>

        <div v-if="open" class="flp-dropdown" :class="{ 'flp-dropdown--up': openUpward }">
            <input
                v-model="search"
                class="flp-search"
                :placeholder="t('projects.form_view.placeholder.search')"
                @click.stop
                autofocus
            />
            <div class="flp-options">
                <div
                    v-for="item in filtered"
                    :key="item.id"
                    class="flp-option"
                    :class="{ 'flp-option--selected': isSelected(item.id) }"
                    @click.stop="toggle(item)"
                >
                    <span
                        class="flp-option-dot"
                        v-if="item.color"
                        :style="{ background: item.color }"
                    ></span>
                    <span>{{ item.name }}</span>
                    <span v-if="isSelected(item.id)" class="flp-checkmark">✓</span>
                </div>
                <div v-if="filtered.length === 0" class="flp-empty">
                    {{ t("projects.form_view.no_options_found") }}
                </div>
            </div>
        </div>
    </div>
</template>

<script setup>
import { ref, computed, onMounted, watch } from "vue";
import { useWorkspaceStore } from "@/store/workspaces";
import workspaceService from "@/services/workspaceService";
import { t } from "@/i18n/index.js";
import { useAlertStore } from "@/store/alerts";
import { useClickOutside } from "@/composables/projects/useClickOutside";
import { usePopoverPlacement } from "@/composables/projects/usePopoverPlacement";
import { normalizeLinkedSelection } from "@/utils/projects/forms";

const props = defineProps({
    // header object from allHeaders. Needs .linked_id and .parent_table_id.
    header: { type: Object, default: null },
    singleSelect: { type: Boolean, default: true },
    modelValue: { type: [Object, Array], default: null },
    placeholder: { type: String, default: "" },
    // workspaceId needed if we have to load table data
    workspaceId: { type: String, default: "" },
});

const emit = defineEmits(["update:modelValue"]);

const workspaceStore = useWorkspaceStore();
const alertStore = useAlertStore();
const open = ref(false);
const search = ref("");
const options = ref([]);
const wrapRef = ref(null);

const { openUpward, updatePlacement } = usePopoverPlacement(wrapRef, 260);

useClickOutside(wrapRef, () => {
    open.value = false;
});

// Resolve the linked table ID. For single-select: linked_id, for link fields: parent_table_id.
const linkedTableId = computed(() => {
    if (!props.header) return "";

    return props.header.linked_id || props.header.parent_table_id || "";
});

// Load options from the store (tables already loaded) or fetch if needed
async function loadOptions() {
    if (!linkedTableId.value) return;
    const tables = workspaceStore.getWorkspaceTables || [];
    const table = tables.find((t) => t.id === linkedTableId.value);

    if (table?.data?.length > 0) {
        options.value = table.data.map((row) => ({
            id: row.id,
            name: row.name || row.id,
            color: row.color || null,
        }));

        return;
    }

    // Not in store, fetch from API.
    if (!props.workspaceId) return;
    try {
        const res = await workspaceService.getWorkspaceTables(props.workspaceId, "all");
        const fetched = (res.data || []).find((t) => t.id === linkedTableId.value);

        options.value = (fetched?.data || []).map((row) => ({
            id: row.id,
            name: row.name || row.id,
            color: row.color || null,
        }));
    } catch {
        alertStore.showError(t.value("projects.form_view.error.linked_options_load_failed"));
    }
}

const filtered = computed(() => {
    const q = search.value.toLowerCase();

    if (!q) return options.value;

    return options.value.filter((o) => o.name.toLowerCase().includes(q));
});

// Normalise current value to an array of IDs for easy lookup
const selectedIds = computed(() => normalizeLinkedSelection(props.modelValue).ids);

const displaySingle = computed(() =>
    selectedIds.value.length > 0
        ? options.value.find((o) => o.id === selectedIds.value[0]) || null
        : null,
);

const displayMulti = computed(() => options.value.filter((o) => selectedIds.value.includes(o.id)));

function isSelected(id) {
    return selectedIds.value.includes(id);
}

function toggle(item) {
    if (props.singleSelect) {
        emit("update:modelValue", isSelected(item.id) ? null : { id: item.id, name: item.name });
        open.value = false;
        search.value = "";
    } else {
        const current = Array.isArray(props.modelValue) ? [...props.modelValue] : [];
        const idx = current.findIndex((i) => (typeof i === "object" ? i.id : i) === item.id);

        if (idx >= 0) {
            current.splice(idx, 1);
        } else {
            current.push({ id: item.id, name: item.name });
        }

        emit("update:modelValue", current);
    }
}

function toggleOpen() {
    open.value = !open.value;
    if (open.value) updatePlacement();
}

onMounted(() => {
    loadOptions();
});

watch(() => props.header, loadOptions);
</script>

<style scoped>
.flp-wrap {
    position: relative;
    width: 100%;
}

.flp-display {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    padding: 6px 4px;
    border-bottom: 1px solid #dadce0;
    cursor: pointer;
    min-height: 36px;
}

.flp-display:hover {
    border-bottom-color: #9ca3af;
}

.flp-placeholder {
    font-size: 0.9rem;
    color: #9aa0a6;
    flex: 1;
}

.flp-tag {
    font-size: 0.8rem;
    background: #e0e7ff;
    color: #3730a3;
    padding: 2px 10px;
    border-radius: 12px;
    font-weight: 500;
}

.flp-chevron {
    width: 14px;
    height: 14px;
    color: #9ca3af;
    margin-left: auto;
    flex-shrink: 0;
}

.flp-dropdown {
    position: absolute;
    top: calc(100% + 4px);
    bottom: auto;
    left: 0;
    z-index: 100;
    background: #fff;
    border: 1px solid #e5e7eb;
    border-radius: 8px;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.1);
    min-width: 200px;
    max-width: 340px;
    width: 100%;
}

.flp-dropdown--up {
    top: auto;
    bottom: calc(100% + 4px);
}

.flp-search {
    width: 100%;
    box-sizing: border-box;
    padding: 8px 10px;
    border: none;
    border-bottom: 1px solid #f3f4f6;
    font-size: 0.85rem;
    outline: none;
    border-radius: 8px 8px 0 0;
}

.flp-options {
    max-height: 220px;
    overflow-y: auto;
    padding: 4px 0;
}

.flp-option {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
    cursor: pointer;
    font-size: 0.875rem;
}

.flp-option:hover {
    background: #f9fafb;
}

.flp-option--selected {
    background: #eff6ff;
}

.flp-option-dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex-shrink: 0;
}

.flp-checkmark {
    margin-left: auto;
    color: #3b82f6;
    font-size: 0.8rem;
}

.flp-empty {
    padding: 10px 12px;
    font-size: 0.85rem;
    color: #9ca3af;
}
</style>
