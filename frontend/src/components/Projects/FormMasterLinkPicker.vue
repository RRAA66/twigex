<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="ml-wrap" ref="wrapRef">
        <div class="ml-display" @click="toggleOpen">
            <span v-if="modelValue" class="ml-tag">
                {{ tableNames[modelValue] || modelValue }}
            </span>
            <span v-else class="ml-placeholder">{{
                placeholder || t("projects.form_view.placeholder.select_table")
            }}</span>
            <svg
                class="ml-chevron"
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
        <div v-if="open" class="ml-dropdown" :class="{ 'ml-dropdown--up': openUpward }">
            <div
                v-for="tbl in tables"
                :key="tbl.id"
                class="ml-option"
                :class="{ 'ml-option--selected': modelValue === tbl.id }"
                @click="select(tbl.id)"
            >
                {{ tableNames[tbl.id] }}
                <span v-if="modelValue === tbl.id" class="ml-check">✓</span>
            </div>
            <div v-if="tables.length === 0" class="ml-empty">
                {{ t("projects.form_view.no_tables_available") }}
            </div>
        </div>
    </div>
</template>

<script setup>
import { ref, computed } from "vue";
import { t } from "@/i18n/index.js";
import { useConditionalClickOutside } from "@/composables/useClickOutside";
import { usePopoverPlacement } from "@/composables/projects/usePopoverPlacement";
import { tableDisplayNames } from "@/utils/projects/gridView";

const props = defineProps({
    modelValue: { type: String, default: "" },
    tables: { type: Array, default: () => [] },
    placeholder: { type: String, default: "" },
});

const emit = defineEmits(["update:modelValue"]);

const open = ref(false);
const wrapRef = ref(null);

const { openUpward, updatePlacement } = usePopoverPlacement(wrapRef, 220);

useConditionalClickOutside(wrapRef, open, () => {
    open.value = false;
});

const tableNames = computed(() => tableDisplayNames(props.tables));

function toggleOpen() {
    open.value = !open.value;
    if (open.value) updatePlacement();
}

function select(id) {
    emit("update:modelValue", id);
    open.value = false;
}
</script>

<style scoped>
.ml-wrap {
    position: relative;
    width: 100%;
}

.ml-display {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    padding: 6px 10px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    cursor: pointer;
    min-height: 34px;
    line-height: 1;
    background: #fff;
}
.ml-display:hover {
    border-color: #9ca3af;
}
.ml-placeholder {
    font-size: 0.875rem;
    color: #9aa0a6;
    flex: 1;
}
.ml-tag {
    font-size: 0.75rem;
    background: #e0e7ff;
    color: #3730a3;
    padding: 2px 10px;
    border-radius: 999px;
    font-weight: 500;
}
.ml-chevron {
    width: 14px;
    height: 14px;
    color: #9ca3af;
    margin-left: auto;
    flex-shrink: 0;
}
.ml-dropdown {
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
    width: 100%;
    max-height: 220px;
    overflow-y: auto;
    padding: 4px 0;
}
.ml-dropdown--up {
    top: auto;
    bottom: calc(100% + 4px);
}
.ml-option {
    display: flex;
    align-items: center;
    padding: 7px 12px;
    cursor: pointer;
    font-size: 0.875rem;
    color: #374151;
}
.ml-option:hover {
    background: #f9fafb;
}
.ml-option--selected {
    background: #eff6ff;
}
.ml-check {
    margin-left: auto;
    color: #3b82f6;
    font-size: 0.8rem;
}
.ml-empty {
    padding: 10px 12px;
    font-size: 0.85rem;
    color: #9ca3af;
}
</style>
