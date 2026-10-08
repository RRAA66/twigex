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
import { ref, computed, watch } from "vue";
import formService from "@/services/formService";
import { t } from "@/i18n/index.js";
import { useClickOutside } from "@/composables/projects/useClickOutside";
import { usePopoverPlacement } from "@/composables/projects/usePopoverPlacement";
import { normalizeLinkedSelection } from "@/utils/projects/forms";

const LIMIT = 50;

const props = defineProps({
    token: { type: String, required: true },
    linkedId: { type: String, required: true },
    singleSelect: { type: Boolean, default: true },
    modelValue: { type: [Object, Array], default: null },
});

const emit = defineEmits(["update:modelValue"]);

const open = ref(false);
const search = ref("");
const loading = ref(false);
const loadError = ref(false);
const items = ref([]);
const total = ref(0);
const page = ref(1);
const root = ref(null);
let searchVersion = 0;
let searchTimer = null;

const { openUpward, updatePlacement } = usePopoverPlacement(root, 280);

useClickOutside(root, () => {
    open.value = false;
});

const selectedItems = computed(() => normalizeLinkedSelection(props.modelValue).multiple);

const hasValue = computed(() => !normalizeLinkedSelection(props.modelValue).isEmpty);

const singleLabel = computed(() => normalizeLinkedSelection(props.modelValue).single?.name || "");

function isSelected(id) {
    return selectedItems.value.some((i) => i.id === id);
}

async function fetchPage(targetPage) {
    if (!props.linkedId) return;
    const version = ++searchVersion;

    loading.value = true;
    loadError.value = false;
    try {
        const res = await formService.getPublicLinkedItems(
            props.token,
            props.linkedId,
            targetPage,
            LIMIT,
            search.value,
        );

        if (version !== searchVersion) return; // a newer search/open superseded this request
        const data = res.data || { items: [], total: 0 };

        items.value = targetPage === 1 ? data.items : [...items.value, ...data.items];
        total.value = data.total;
        page.value = targetPage;
    } catch {
        if (version !== searchVersion) return;
        items.value = [];
        total.value = 0;
        loadError.value = true;
    } finally {
        if (version === searchVersion) loading.value = false;
    }
}

function loadMore() {
    fetchPage(page.value + 1);
}

watch(search, () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => fetchPage(1), 250);
});

function toggle() {
    open.value = !open.value;
    if (open.value) {
        updatePlacement();
        if (!items.value.length) fetchPage(1);
    }
}

function select(item) {
    if (props.singleSelect) {
        emit("update:modelValue", props.modelValue?.id === item.id ? null : item);
        open.value = false;
    } else {
        const current = Array.isArray(props.modelValue) ? [...props.modelValue] : [];
        const idx = current.findIndex((i) => i.id === item.id);

        if (idx === -1) {
            emit("update:modelValue", [...current, item]);
        } else {
            current.splice(idx, 1);
            emit("update:modelValue", current);
        }
    }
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
    min-height: 36px;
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
    font-size: 0.9rem;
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
