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
            <div v-if="loading" class="plp-state">{{ t("projects.form_view.loading") }}</div>
            <div v-else-if="loadError" class="plp-state">
                {{ t("projects.form_view.error.linked_options_load_failed") }}
            </div>
            <div v-else-if="filtered.length === 0" class="plp-state">
                {{ t("projects.form_view.no_options") }}
            </div>
            <div
                v-for="item in filtered"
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
        </div>
    </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from "vue";
import formService from "@/services/formService";
import { t } from "@/i18n/index.js";

const props = defineProps({
    token: { type: String, required: true },
    linkedId: { type: String, required: true },
    singleSelect: { type: Boolean, default: true },
    modelValue: { type: [Object, Array], default: null },
});

const emit = defineEmits(["update:modelValue"]);

const open = ref(false);
const openUpward = ref(false);
const search = ref("");
const loading = ref(false);
const loadError = ref(false);
const items = ref([]);
const root = ref(null);

const filtered = computed(() => {
    const q = search.value.toLowerCase();
    return q ? items.value.filter((i) => i.name.toLowerCase().includes(q)) : items.value;
});

const selectedItems = computed(() => {
    if (!props.modelValue) return [];
    if (Array.isArray(props.modelValue)) return props.modelValue.filter(Boolean);
    return [props.modelValue];
});

const hasValue = computed(() => selectedItems.value.length > 0);

const singleLabel = computed(() => selectedItems.value[0]?.name || "");

function isSelected(id) {
    return selectedItems.value.some((i) => i.id === id);
}

async function load() {
    if (items.value.length || !props.linkedId) return;
    loading.value = true;
    loadError.value = false;
    try {
        const res = await formService.getPublicLinkedItems(props.token, props.linkedId);
        items.value = res.data || [];
    } catch {
        items.value = [];
        loadError.value = true;
    } finally {
        loading.value = false;
    }
}

function toggle() {
    open.value = !open.value;
    if (open.value) {
        const rect = root.value?.getBoundingClientRect();
        openUpward.value = rect ? rect.bottom + 280 > window.innerHeight : false;
        load();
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

function onClickOutside(e) {
    if (root.value && !root.value.contains(e.target)) open.value = false;
}

onMounted(() => document.addEventListener("mousedown", onClickOutside));
onUnmounted(() => document.removeEventListener("mousedown", onClickOutside));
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
