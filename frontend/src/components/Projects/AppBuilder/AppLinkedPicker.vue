<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="plp" ref="root">
        <div class="plp-display" ref="displayEl" @click="toggle">
            <template v-if="hasValue">
                <div v-if="singleSelect" class="flex items-center">
                    <span
                        class="flex items-center px-1.5 py-0.5 text-white text-xs rounded-full shadow"
                        :style="
                            selectedItems[0]?.color
                                ? { backgroundColor: selectedItems[0].color }
                                : { backgroundColor: '#4f46e5' }
                        "
                    >
                        <span style="font-size: 12px">{{ singleLabel }}</span>
                    </span>
                </div>
                <div v-else class="plp-chips">
                    <span
                        v-for="item in selectedItems"
                        :key="item.id"
                        class="flex items-center px-1.5 py-0.5 text-xs rounded-full shadow bg-gray-100 text-gray-600"
                    >
                        <span class="mx-1">{{ item.name }}</span>
                    </span>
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

        <Teleport to="body">
            <div v-if="open" ref="dropdownEl" class="plp-dropdown" :style="style">
                <input
                    v-model="search"
                    class="plp-search"
                    :placeholder="t('projects.form_view.placeholder.search')"
                    @click.stop
                />
                <div v-if="loading" class="plp-state">{{ t("projects.form_view.loading") }}</div>
                <div v-else-if="!items.length" class="plp-state">
                    {{ t("projects.form_view.no_options") }}
                </div>
                <RecycleScroller
                    v-else
                    :items="items"
                    :item-size="ITEM_SIZE"
                    :buffer="120"
                    key-field="id"
                    v-slot="{ item }"
                    :style="{ height: listHeight + 'px' }"
                    class="plp-list"
                    @scroll="onScroll"
                >
                    <div
                        class="plp-option"
                        :class="{ 'plp-option--selected': isSelected(item.id) }"
                        :style="{ height: ITEM_SIZE + 'px' }"
                        @click.stop="select(item)"
                    >
                        <span
                            v-if="item.color"
                            class="plp-color-dot"
                            :style="{ background: item.color }"
                        />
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
                </RecycleScroller>
                <div v-if="loadingMore" class="plp-state">
                    {{ t("projects.form_view.loading") }}
                </div>
            </div>
        </Teleport>
    </div>
</template>

<script setup>
import { ref, computed } from "vue";
import { RecycleScroller } from "vue-virtual-scroller";
import "vue-virtual-scroller/dist/vue-virtual-scroller.css";
import appService from "@/services/appService";
import { t } from "@/i18n/index.js";
import { useConditionalClickOutside } from "@/composables/useClickOutside";
import { useAnchoredPopup } from "@/composables/useAnchoredPopup";
import { useLinkedPickerData } from "@/composables/projects/useLinkedPickerData";

const ITEM_SIZE = 36;
const MAX_LIST_HEIGHT = 200;

const props = defineProps({
    token: { type: String, required: true },
    linkedId: { type: String, required: true },
    singleSelect: { type: Boolean, default: true },
    modelValue: { type: [Object, Array], default: null },
});

const emit = defineEmits(["update:modelValue"]);

const open = ref(false);
const root = ref(null);
const displayEl = ref(null);

const {
    search,
    loading,
    loadingMore,
    items,
    page,
    hasMore,
    selectedItems,
    hasValue,
    singleLabel,
    isSelected,
    fetchPage,
    select: selectItem,
} = useLinkedPickerData(props, emit, appService.getPublicLinkedItems);

const { floating: dropdownEl, floatingStyles: style } = useAnchoredPopup({
    placement: "bottom-start",
    matchWidth: true,
    anchor: displayEl,
});

useConditionalClickOutside([root, dropdownEl], open, () => {
    open.value = false;
});

const listHeight = computed(() => Math.min(items.value.length * ITEM_SIZE, MAX_LIST_HEIGHT));

function onScroll(e) {
    if (!hasMore.value || loadingMore.value) return;
    const el = e.target;

    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 20) {
        fetchPage(page.value + 1, true);
    }
}

function toggle() {
    open.value = !open.value;
    if (open.value && !items.value.length) fetchPage(1, false);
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
    background: #fff;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.1);
    z-index: 9999;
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

.plp-list {
    overflow-y: auto;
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
    padding: 0 12px;
    cursor: pointer;
    font-size: 0.875rem;
    color: #111;
    box-sizing: border-box;
}
.plp-option:hover {
    background: #f9fafb;
}
.plp-option--selected {
    background: #eff6ff;
}
.plp-option-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.plp-check {
    width: 14px;
    height: 14px;
    color: #4f46e5;
    flex-shrink: 0;
}
.plp-color-dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex-shrink: 0;
    margin-right: 6px;
}
</style>
