<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="preview-linked-field">
        <!-- Selected value display -->
        <div class="preview-linked-display" @click="open = true">
            <template v-if="hasValue">
                <!-- Single-select: one colored pill (same as GridView status/single chip) -->
                <template v-if="singleSelect">
                    <button
                        class="linked-chip flex items-center px-1.5 py-0.5 text-white text-xs rounded-full shadow"
                        :class="chipStyle(singleItem).class"
                        :style="chipStyle(singleItem).style"
                        type="button"
                    >
                        <span class="mx-1">{{ singleItem?.name || "…" }}</span>
                    </button>
                </template>
                <!-- Multi-select: gray chips like GridView value-item -->
                <template v-else>
                    <div
                        v-for="(item, i) in multiItems"
                        :key="i"
                        class="linked-chip flex items-center px-1.5 py-0.5 text-xs rounded-full shadow bg-custom-gray text-gray-600"
                    >
                        <span class="mx-1">{{
                            item?.name || t("projects.form_view.preview_linked.unnamed_item")
                        }}</span>
                    </div>
                </template>
            </template>
            <span v-else class="preview-linked-placeholder">
                {{
                    singleSelect
                        ? t("projects.form_view.preview_linked.select_option_placeholder")
                        : t("projects.form_view.preview_linked.select_options_placeholder")
                }}
            </span>
            <svg
                class="preview-linked-chevron"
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

        <!-- Dialog -->
        <Suspense>
            <template #default>
                <div v-if="open">
                    <LinkedTableDialog
                        :open="open"
                        @close="open = false"
                        :linkedID="header?.linked_id || ''"
                        :editItemLink="{}"
                        :singleSelect="singleSelect"
                        :field="header?.name || ''"
                        :parentTableID="
                            header?.single_select ? header?.linked_id : header?.parent_table_id
                        "
                        :currentLocalTableID="''"
                        :linkedItemsForCheckbox="[]"
                        :isAtFirstLinkedLevel="true"
                        :formMode="formMode"
                        @updateSelectedItem="onSelect"
                    />
                </div>
            </template>
        </Suspense>
    </div>
</template>

<script setup>
import { ref, computed } from "vue";
import { t } from "@/i18n/index.js";
import LinkedTableDialog from "@/components/Projects/LinkedTableDialog.vue";

const props = defineProps({
    header: { type: Object, default: null },
    singleSelect: { type: Boolean, default: true },
    modelValue: { type: [Object, Array], default: null },
    formMode: { type: Boolean, default: false },
});

const emit = defineEmits(["update:modelValue"]);

const open = ref(false);

const hasValue = computed(() => {
    if (!props.modelValue) return false;
    if (Array.isArray(props.modelValue)) return props.modelValue.length > 0;
    return true;
});

const singleItem = computed(() => {
    if (!props.modelValue) return null;
    if (Array.isArray(props.modelValue)) return props.modelValue[0] || null;
    return props.modelValue;
});

const multiItems = computed(() => {
    if (!props.modelValue) return [];
    if (Array.isArray(props.modelValue)) return props.modelValue.filter(Boolean);
    return [props.modelValue];
});

// Same logic as GridView getStatusStyle. Supports bg-* Tailwind classes or raw hex colors.
function chipStyle(item) {
    const color = item?.color || "";
    if (!color) return { class: "bg-blue-500", style: {} };
    if (typeof color === "string" && color.startsWith("bg-")) {
        return { class: color, style: {} };
    }
    return {
        class: "focus:outline-none focus:ring-1 focus:ring-offset-0",
        style: { backgroundColor: color, "--tw-ring-color": color },
    };
}

function onSelect(linkedItem) {
    const selected = linkedItem.selectedItems?.filter(Boolean) || [];
    if (props.singleSelect) {
        emit("update:modelValue", selected[0] || null);
    } else {
        emit("update:modelValue", selected);
    }
    open.value = false;
}
</script>

<style scoped>
.preview-linked-field {
    position: relative;
    width: 100%;
}

.preview-linked-display {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
    padding: 6px 4px;
    border-bottom: 1px solid #dadce0;
    cursor: pointer;
    min-height: 36px;
}

.preview-linked-display:hover {
    border-bottom-color: #9ca3af;
}

.linked-chip {
    cursor: pointer;
    white-space: nowrap;
}

.preview-linked-placeholder {
    font-size: 0.9rem;
    color: #9aa0a6;
    flex: 1;
}

.preview-linked-chevron {
    width: 14px;
    height: 14px;
    color: #9ca3af;
    margin-left: auto;
    flex-shrink: 0;
}
</style>
