<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="plp" ref="root">
        <!-- Selected display -->
        <div class="plp-display" @click="toggle">
            <template v-if="hasValue">
                <div v-if="singleSelect">
                    <span class="plp-chip plp-chip--single">{{ singleLabel }}</span>
                </div>
                <div v-else class="plp-chips">
                    <span v-for="item in selectedItems" :key="item.id" class="plp-chip">{{
                        item.name
                    }}</span>
                </div>
            </template>
            <span v-else class="plp-placeholder">{{
                singleSelect
                    ? t("projects.form_view.placeholder.select_option")
                    : t("projects.form_view.placeholder.select_options")
            }}</span>
            <svg
                class="plp-chevron"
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

        <!-- Dropdown -->
        <div v-if="open" class="plp-dropdown" :class="{ 'plp-dropdown--up': openUpward }">
            <input
                v-model="search"
                class="plp-search"
                :placeholder="t('projects.form_view.placeholder.search')"
                @click.stop
            />
            <div v-if="loading && page === 1" class="plp-state">
                {{ t("projects.form_view.loading") }}
            </div>
            <div v-else-if="loadError" class="plp-state">
                {{ t("projects.form_view.error.linked_options_load_failed") }}
            </div>
            <div v-else-if="items.length === 0" class="plp-state">
                {{ t("projects.form_view.no_options") }}
            </div>
            <template v-else>
                <div
                    v-for="item in items"
                    :key="item.id"
                    class="plp-option"
                    :class="{ 'plp-option--selected': isSelected(item.id) }"
                    @click.stop="select(item)"
                >
                    <span class="plp-option-name">{{ item.name }}</span>
                    <svg
                        v-if="isSelected(item.id)"
                        class="plp-check"
                        xmlns="http://www.w3.org/2000/svg"
                        fill="none"
                        viewBox="0 0 24 24"
                        stroke-width="2"
                        stroke="currentColor"
                    >
                        <path
                            stroke-linecap="round"
                            stroke-linejoin="round"
                            d="m4.5 12.75 6 6 9-13.5"
                        />
                    </svg>
                </div>
                <button
                    v-if="items.length < total"
                    type="button"
                    class="plp-load-more"
                    :disabled="loading"
                    @click.stop="loadMore"
                >
                    {{
                        loading
                            ? t("projects.form_view.loading")
                            : t("projects.form_view.load_more")
                    }}
                </button>
            </template>
        </div>
    </div>
</template>

<script setup>
import { ref } from "vue";
import formService from "@/services/formService";
import { t } from "@/i18n/index.js";
import { useConditionalClickOutside } from "@/composables/useClickOutside";
import { usePopoverPlacement } from "@/composables/projects/usePopoverPlacement";
import { useLinkedPickerData } from "@/composables/projects/useLinkedPickerData";

const props = defineProps({
    token: { type: String, required: true },
    linkedId: { type: String, required: true },
    singleSelect: { type: Boolean, default: true },
    modelValue: { type: [Object, Array], default: null },
});

const emit = defineEmits(["update:modelValue"]);

const open = ref(false);
const loadError = ref(false);
const root = ref(null);

// formService's own argument order differs from the canonical
// (token, linkedId, search, page, limit) useLinkedPickerData calls with.
function fetchItems(token, linkedId, search, page, limit) {
    return formService.getPublicLinkedItems(token, linkedId, page, limit, search);
}

const {
    search,
    loading,
    items,
    total,
    page,
    selectedItems,
    hasValue,
    singleLabel,
    isSelected,
    fetchPage,
    select: selectItem,
} = useLinkedPickerData(props, emit, fetchItems, {
    allowDeselectSingle: true,
    searchDebounceMs: 250,
    onFetchStart: () => {
        loadError.value = false;
    },
    onFetchError: () => {
        loadError.value = true;
    },
});

const { openUpward, updatePlacement } = usePopoverPlacement(root, 280);

useConditionalClickOutside(root, open, () => {
    open.value = false;
});

function loadMore() {
    fetchPage(page.value + 1, true);
}

function toggle() {
    open.value = !open.value;
    if (open.value) {
        updatePlacement();
        if (!items.value.length) fetchPage(1);
    }
}

function select(item) {
    selectItem(item);
    if (props.singleSelect) open.value = false;
}
</script>

<style scoped>
.plp {
    position: relative;
    width: 100%;
}

.plp-display {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
    padding: 6px 10px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    cursor: pointer;
    min-height: 34px;
    line-height: 1;
    background: #fff;
}

.plp-display:hover {
    border-color: #9ca3af;
}

.plp-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
}

.plp-chip {
    display: inline-flex;
    align-items: center;
    padding: 2px 8px;
    border-radius: 999px;
    font-size: 0.75rem;
    background: #e5e7eb;
    color: #374151;
}

.plp-chip--single {
    background: #4f46e5;
    color: #fff;
}

.plp-placeholder {
    font-size: 0.875rem;
    color: #9aa0a6;
    flex: 1;
}

.plp-chevron {
    width: 14px;
    height: 14px;
    color: #9ca3af;
    margin-left: auto;
    flex-shrink: 0;
}

.plp-dropdown {
    position: absolute;
    top: calc(100% + 4px);
    bottom: auto;
    left: 0;
    right: 0;
    background: #fff;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.1);
    z-index: 9999;
    max-height: 240px;
    overflow-y: auto;
}

.plp-dropdown--up {
    top: auto;
    bottom: calc(100% + 4px);
}

.plp-search {
    width: 100%;
    border: none;
    border-bottom: 1px solid #f3f4f6;
    padding: 8px 12px;
    font-size: 0.875rem;
    outline: none;
    box-sizing: border-box;
}

.plp-state {
    padding: 12px;
    font-size: 0.875rem;
    color: #9ca3af;
    text-align: center;
}

.plp-load-more {
    display: block;
    width: 100%;
    padding: 8px 12px;
    border: none;
    background: none;
    font-size: 0.8125rem;
    color: #4f46e5;
    cursor: pointer;
    text-align: center;
}

.plp-load-more:hover {
    background: #f9fafb;
}

.plp-load-more:disabled {
    opacity: 0.5;
    cursor: default;
}

.plp-option {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    cursor: pointer;
    font-size: 0.875rem;
    color: #111;
}

.plp-option:hover {
    background: #f9fafb;
}

.plp-option--selected {
    background: #eff6ff;
}

.plp-option-name {
    flex: 1;
}

.plp-check {
    width: 14px;
    height: 14px;
    color: #4f46e5;
    flex-shrink: 0;
}
</style>
