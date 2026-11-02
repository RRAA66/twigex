<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="ffi-wrap">
        <!-- checkbox -->
        <label v-if="type === 'checkbox'" class="ffi-checkbox-label">
            <input type="checkbox" v-model="localValue" class="ffi-checkbox" />
            <span>{{ field.placeholder || t("projects.form_view.placeholder.yes") }}</span>
        </label>

        <!-- date -->
        <FormDatePicker
            v-else-if="type === 'date'"
            v-model="localValue"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.pick_date')"
            :confirmLabel="t('common.button.add')"
        />

        <!-- color -->
        <input
            v-else-if="type === 'color'"
            type="color"
            v-model="localValue"
            class="ffi-color-input"
        />

        <!-- calculated: read-only, value comes from the caller's own formula evaluation -->
        <div v-else-if="type === 'calculated'" class="ffi-calc-display">
            {{ localValue || "—" }}
        </div>

        <!-- number -->
        <input
            v-else-if="type === 'number'"
            type="number"
            v-model="localValue"
            class="block w-full rounded-md border-0 px-3 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.number')"
        />

        <!-- decimal -->
        <input
            v-else-if="type === 'decimal'"
            type="number"
            step="0.01"
            v-model="localValue"
            class="block w-full rounded-md border-0 px-3 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.decimal')"
        />

        <!-- url -->
        <input
            v-else-if="type === 'url'"
            type="url"
            v-model="localValue"
            class="block w-full rounded-md border-0 px-3 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.url')"
        />

        <!-- single-select linked -->
        <PublicLinkedPicker
            v-else-if="type === 'single-select'"
            :token="token"
            :linkedId="linkedId"
            :singleSelect="true"
            v-model="localValue"
        />

        <!-- multi-select linked -->
        <PublicLinkedPicker
            v-else-if="type === 'multi-select'"
            :token="token"
            :linkedId="parentTableId"
            :singleSelect="false"
            v-model="localValue"
        />

        <!-- assignee -->
        <FormMemberPicker
            v-else-if="type === 'assignee'"
            :workspaceId="workspaceId"
            :members="members"
            v-model="localValue"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.select_person')"
        />

        <!-- file -->
        <template v-else-if="type === 'file'">
            <label class="ffi-file-label">
                <input type="file" multiple class="ffi-file-input" @change="handleFileChange" />
                <span class="ffi-file-btn">{{ t("projects.form_view.action.choose_files") }}</span>
            </label>
            <div v-if="fileNames.length" class="ffi-file-list">
                <span v-for="(name, i) in fileNames" :key="i" class="ffi-file-tag">{{ name }}</span>
            </div>
        </template>

        <!-- text / default -->
        <input
            v-else
            type="text"
            v-model="localValue"
            class="block w-full rounded-md border-0 px-3 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.your_answer')"
        />
    </div>
</template>

<script setup>
import { ref, computed } from "vue";
import { t } from "@/i18n/index.js";
import PublicLinkedPicker from "@/components/Projects/PublicLinkedPicker.vue";
import FormMemberPicker from "@/components/Projects/FormMemberPicker.vue";
import FormDatePicker from "@/components/Projects/FormDatePicker.vue";

const props = defineProps({
    // Already-resolved field-rendering bucket, e.g. "checkbox", "date",
    // "single-select" — the caller computes this (fieldInputType/fieldType),
    // this component just renders by it.
    type: { type: String, required: true },
    // Field definition, read-only here: .placeholder / .required etc.
    field: { type: Object, required: true },
    modelValue: { type: [String, Number, Boolean, Object, Array], default: null },
    token: { type: String, default: "" },
    // Already-resolved linked-table ids (parent resolves any header/field
    // fallback chain before passing these down).
    linkedId: { type: String, default: "" },
    parentTableId: { type: String, default: "" },
    workspaceId: { type: String, default: "" },
    members: { type: Array, default: null },
});

const emit = defineEmits(["update:modelValue", "filesSelected"]);

const fileNames = ref([]);

const localValue = computed({
    get: () => props.modelValue,
    set: (v) => emit("update:modelValue", v),
});

function handleFileChange(event) {
    const files = Array.from(event.target.files || []);

    fileNames.value = files.map((f) => f.name);
    emit("filesSelected", files);
}
</script>

<style scoped>
.ffi-wrap {
    position: relative;
    width: 100%;
}

.ffi-checkbox-label {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 0.9rem;
    color: #202124;
    cursor: pointer;
    padding: 6px 4px;
}

.ffi-checkbox {
    width: 16px;
    height: 16px;
    accent-color: var(--accent, #4f46e5);
    cursor: pointer;
}

.ffi-color-input {
    width: 48px;
    height: 36px;
    border: 1px solid #dadce0;
    border-radius: 6px;
    padding: 2px;
    cursor: pointer;
}

.ffi-calc-display {
    width: 100%;
    padding: 6px 10px;
    font-size: 0.875rem;
    color: #6b7280;
    background: #f9fafb;
    border: 1px solid #e5e7eb;
    border-radius: 6px;
    box-sizing: border-box;
}

.ffi-file-label {
    display: inline-flex;
    align-items: center;
    cursor: default;
}

.ffi-file-input {
    display: none;
}

.ffi-file-btn {
    padding: 6px 16px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    font-size: 0.875rem;
    color: #374151;
    background: #f9fafb;
    cursor: pointer;
    transition: background 0.15s;
}

.ffi-file-btn:hover {
    background: #f3f4f6;
}

.ffi-file-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
}

.ffi-file-tag {
    padding: 2px 10px;
    background: #ede9fe;
    color: #4f46e5;
    border-radius: 12px;
    font-size: 0.8rem;
}
</style>
