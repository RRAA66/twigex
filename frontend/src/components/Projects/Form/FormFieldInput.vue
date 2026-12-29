<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div :class="halfWidth ? 'col-span-2 sm:col-span-1' : 'col-span-2'">
        <label
            v-if="!labelledBySelect"
            :id="labelId"
            :for="id"
            :class="hideLabel ? 'sr-only' : 'mb-1 block text-xs font-medium text-gray-600'"
        >
            {{ label }}
            <span v-if="asksAnswer" class="text-red-500">*</span>
        </label>
        <p
            v-if="field.description && !labelledBySelect"
            :id="descriptionId"
            :class="hideLabel ? 'sr-only' : 'mb-1 text-xs text-gray-400'"
        >
            {{ field.description }}
        </p>

        <div
            v-if="field.read_only"
            :id="id"
            role="textbox"
            aria-readonly="true"
            :aria-labelledby="labelId"
            class="flex min-h-9 items-center rounded-md bg-gray-50 px-3 py-1.5 text-sm ring-1 ring-inset ring-gray-200"
        >
            <span v-if="type === 'master-link'" class="truncate text-gray-900">
                {{ tableName(field.default_value) }}
            </span>
            <FormSubmissionValue v-else :field="field" :value="readOnlyValue" />
        </div>
        <div
            v-else-if="type === 'calculated' || readOnlyText !== null"
            :id="id"
            role="textbox"
            aria-readonly="true"
            :aria-labelledby="labelId"
            aria-live="polite"
            class="flex min-h-9 items-center rounded-md bg-gray-50 px-3 py-1.5 text-sm text-gray-900 ring-1 ring-inset ring-gray-200"
        >
            {{ (readOnlyText ?? formCalculatedAnswer(field, answers, fields)) || "–" }}
        </div>
        <div v-else-if="type === 'checkbox'" class="flex items-center gap-x-2">
            <input
                :id="id"
                type="checkbox"
                :checked="Boolean(modelValue)"
                v-bind="aria"
                class="h-4 w-4 rounded text-indigo-600 focus:ring-indigo-600"
                :class="error ? 'border-red-600' : 'border-gray-300'"
                @change="update($event.target.checked)"
            />
            <label :for="id" class="text-sm text-gray-900">
                {{ field.placeholder || t("projects.form_view.placeholder.yes") }}
            </label>
        </div>
        <DatePickerField
            v-else-if="type === 'date'"
            :id="id"
            :model-value="modelValue || ''"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.pick_date')"
            :error="Boolean(error)"
            @update:model-value="update"
        />
        <div v-else-if="type === 'color'" class="flex items-center gap-x-2">
            <input
                :id="id"
                type="color"
                :value="modelValue || '#000000'"
                v-bind="aria"
                class="h-9 w-16 cursor-pointer rounded-md border bg-white p-1"
                :class="[
                    error ? 'border-red-600' : 'border-gray-300',
                    { 'opacity-30': !modelValue },
                ]"
                @input="update($event.target.value)"
            />
            <span class="text-sm" :class="modelValue ? 'text-gray-900' : 'text-gray-400'">
                {{
                    modelValue || field.placeholder || t("projects.form_view.placeholder.no_color")
                }}
            </span>
            <button
                v-if="modelValue"
                type="button"
                class="text-sm font-medium text-indigo-600 hover:text-indigo-500"
                @click="update('')"
            >
                {{ t("common.button.clear") }}
            </button>
        </div>
        <FormLinkedPicker
            v-else-if="type === 'single-select' || type === 'link'"
            :id="id"
            :model-value="singleLink ? modelValue?.[0] || null : modelValue"
            :token="token"
            :table-id="linkedTableId(field)"
            :multiple="type === 'link' && !singleLink"
            :loader="rowsLoader"
            :placeholder="
                field.placeholder ||
                t(
                    type === 'link' && !singleLink
                        ? 'projects.form_view.placeholder.select_options'
                        : 'projects.form_view.placeholder.select_option',
                )
            "
            :error="Boolean(error)"
            :aria-labelledby="labelId"
            v-bind="aria"
            @update:model-value="singleLink ? update($event ? [$event] : []) : update($event)"
        />
        <FormPersonPicker
            v-else-if="type === 'assignee'"
            :id="id"
            :model-value="modelValue || ''"
            :workspace-id="workspaceId"
            :members="members"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.select_person')"
            :error="Boolean(error)"
            :aria-labelledby="labelId"
            v-bind="aria"
            @update:model-value="update"
        />
        <BaseSelect
            v-else-if="type === 'master-link'"
            :model-value="modelValue || ''"
            :options="tableOptions"
            :label="label"
            label-class="mb-1 block text-xs font-medium text-gray-600"
            :hide-label="hideLabel"
            :error="Boolean(error)"
            :placeholder="field.placeholder || t('projects.form_view.placeholder.select_table')"
            @update:model-value="update"
        >
            <template #label>
                {{ label }}
                <span v-if="field.required" class="text-red-500">*</span>
            </template>
        </BaseSelect>
        <FormFileInput
            v-else-if="type === 'file'"
            :id="id"
            :model-value="modelValue"
            :token="token"
            :uploader="uploader"
            :aria-describedby="aria['aria-describedby']"
            :aria-invalid="aria['aria-invalid']"
            @update:model-value="update"
        />
        <input
            v-else
            :id="id"
            :value="modelValue ?? ''"
            :type="inputType"
            :inputmode="type === 'number' ? 'numeric' : undefined"
            :step="type === 'decimal' ? '0.01' : undefined"
            :maxlength="formFieldMaxLength(field)"
            v-bind="aria"
            class="block w-full rounded-md border-0 px-3 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
            :class="shownError ? 'ring-red-600' : 'ring-gray-300'"
            :placeholder="field.placeholder || t(placeholderKey)"
            @input="onInput"
        />
        <p
            v-if="field.description && labelledBySelect"
            :id="descriptionId"
            class="mt-1 text-xs text-gray-400"
        >
            {{ field.description }}
        </p>

        <p v-if="shownError" :id="errorId" class="mt-1 text-xs text-red-600">{{ shownError }}</p>
    </div>
</template>

<script setup>
import { computed, ref, useId } from "vue";
import { t } from "@/i18n/index.js";
import {
    formCalculatedAnswer,
    formFieldLabel,
    formFieldMaxLength,
    formFieldType,
    isWholeNumberText,
    linkedTableId,
} from "@/utils/projects/forms";
import BaseSelect from "@/components/BaseSelect.vue";
import DatePickerField from "@/components/DatePicker/DatePickerField.vue";
import FormFileInput from "@/components/Projects/Form/FormFileInput.vue";
import FormLinkedPicker from "@/components/Projects/Form/FormLinkedPicker.vue";
import FormPersonPicker from "@/components/Projects/Form/FormPersonPicker.vue";
import FormSubmissionValue from "@/components/Projects/Form/FormSubmissionValue.vue";

const PLACEHOLDER_KEYS = {
    number: "projects.form_view.placeholder.number",
    decimal: "projects.form_view.placeholder.decimal",
    url: "projects.form_view.placeholder.url",
};

const props = defineProps({
    field: { type: Object, required: true },
    modelValue: { type: [String, Number, Boolean, Object, Array], default: null },
    token: { type: String, default: "" },
    workspaceId: { type: String, default: "" },
    // Lists a linked field's options in place of the form link, as the
    // builder does for a default.
    rowsLoader: { type: Function, default: null },
    uploader: { type: Function, default: null },
    members: { type: Array, default: null },
    // A value worked out by the caller, shown in place of an input.
    readOnlyText: { type: String, default: null },
    // In a table the column heading names the field.
    hideLabel: { type: Boolean, default: false },
    answers: { type: Object, default: () => ({}) },
    // The form's fields, which an advanced formula names.
    fields: { type: Array, default: () => [] },
    linkTables: { type: Array, default: () => [] },
    error: { type: String, default: "" },
});

const emit = defineEmits(["update:modelValue"]);

const id = useId();
const descriptionId = `${id}-description`;
const errorId = `${id}-error`;
const labelId = `${id}-label`;

const type = computed(() => formFieldType(props.field));

const label = computed(() => formFieldLabel(props.field, t.value));

// A link kept to one row is picked as one, while its answer stays a list.
const singleLink = computed(() => type.value === "link" && Boolean(props.field.single_link));

// Set while the last key or paste into a whole number field was refused.
const refusedDecimal = ref(false);

const shownError = computed(() =>
    refusedDecimal.value ? t.value("projects.form_view.error.whole_number_only") : props.error,
);

// BaseSelect labels its own button.
// A read-only field is filled by its default, so it asks nothing of the user.
const asksAnswer = computed(() => props.field.required && !props.field.read_only);

const labelledBySelect = computed(() => type.value === "master-link" && !props.field.read_only);

const aria = computed(() => {
    const describedBy = [];

    if (props.field.description) describedBy.push(descriptionId);
    if (shownError.value) describedBy.push(errorId);

    return {
        "aria-describedby": describedBy.join(" ") || undefined,
        "aria-invalid": shownError.value ? "true" : undefined,
        "aria-required": asksAnswer.value ? "true" : undefined,
    };
});

const halfWidth = computed(() => ["left", "right"].includes(props.field.column_position));

// A whole number is typed as text, so what is typed can be seen and kept to digits.
const inputType = computed(() => ({ decimal: "number", url: "url" })[type.value] || "text");

const placeholderKey = computed(
    () => PLACEHOLDER_KEYS[type.value] || "projects.form_view.placeholder.your_answer",
);

// The empty first option lets an answer be taken back.
const tableOptions = computed(() => [
    { value: "", label: t.value("projects.form_view.placeholder.select_table") },
    ...props.linkTables.map((table) => ({
        value: table.id,
        label: table.display_name || table.name,
    })),
]);

const readOnlyValue = computed(() => {
    if (type.value === "link") return props.field.default_items || [];
    if (type.value === "single-select") return props.field.default_items?.[0] ?? null;

    return props.field.default_value;
});

function tableName(id) {
    const table = props.linkTables.find((t) => t.id === id);

    return table?.display_name || table?.name || "";
}

function update(value) {
    emit("update:modelValue", value);
}

function onInput(event) {
    if (type.value !== "number") {
        update(event.target.value);

        return;
    }

    const typed = event.target.value;

    refusedDecimal.value = !isWholeNumberText(typed);
    if (!refusedDecimal.value) {
        update(typed);

        return;
    }

    // The whole key or paste is undone, as dropping part of it would turn 1.5 into 15.
    const before = String(props.modelValue ?? "");
    const caret = Math.max(0, event.target.selectionStart - (typed.length - before.length));

    event.target.value = before;
    event.target.setSelectionRange?.(caret, caret);
}
</script>
