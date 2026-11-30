<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div
        v-if="cell && readOnlyText !== null"
        role="textbox"
        aria-readonly="true"
        :aria-label="formField.label"
        class="flex min-h-9 min-w-[60px] items-center truncate rounded-md bg-gray-50 px-2 py-1.5 text-sm text-gray-500 ring-1 ring-inset ring-gray-200"
    >
        {{ readOnlyText || "–" }}
    </div>
    <div v-else-if="cell && PLAIN_TYPES.includes(type)">
        <input
            :value="value ?? ''"
            :type="inputType"
            :step="type === 'decimal' ? '0.01' : undefined"
            :aria-label="formField.label"
            :aria-invalid="error ? 'true' : undefined"
            :aria-describedby="error ? errorId : undefined"
            :aria-required="formField.required ? 'true' : undefined"
            class="block w-full min-w-[60px] rounded-md border-0 px-2 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
            :class="error ? 'ring-red-600' : 'ring-gray-300'"
            :placeholder="formField.placeholder"
            @input="emit('update:modelValue', $event.target.value)"
        />
        <p v-if="error" :id="errorId" class="mt-1 text-xs text-red-600">{{ error }}</p>
    </div>
    <FormFieldInput
        v-else
        :field="formField"
        :model-value="value"
        :workspace-id="workspaceId"
        :rows-loader="rowsLoader"
        :uploader="uploader"
        :members="members"
        :link-tables="linkTables"
        :read-only-text="readOnlyText"
        :hide-label="cell"
        :error="error"
        @update:model-value="emit('update:modelValue', $event)"
    />
</template>

<script setup>
import { computed, useId } from "vue";
import appService from "@/services/appService";
import { t } from "@/i18n/index.js";
import { appRowsLoader } from "@/composables/projects/appRowsLoader";
import { appFieldLabel, appFormField } from "@/utils/projects/appSectionSync";
import { formFieldType, linkedTableId } from "@/utils/projects/forms";
import { formatCellValue } from "@/utils/projects/formulas";
import FormFieldInput from "@/components/Projects/Form/FormFieldInput.vue";

const PLAIN_TYPES = ["text", "url", "number", "decimal"];

const props = defineProps({
    field: { type: Object, required: true },
    modelValue: { type: [String, Number, Boolean, Object, Array], default: null },
    token: { type: String, default: "" },
    workspaceId: { type: String, default: "" },
    // Without it, as in the builder's preview, picked files stay on the screen.
    uploads: { type: Boolean, default: false },
    members: { type: Array, default: null },
    linkTables: { type: Array, default: () => [] },
    // An auto-number is filled in on submit, so the field shows this instead.
    autoNumberText: { type: String, default: null },
    cell: { type: Boolean, default: false },
    error: { type: String, default: "" },
    // A total the server works out from other sections on submit.
    aggregated: { type: Boolean, default: false },
});

const emit = defineEmits(["update:modelValue"]);

const errorId = `${useId()}-error`;

const formField = computed(() => ({
    ...appFormField(props.field),
    label: appFieldLabel(props.field, t.value),
}));

const type = computed(() => formFieldType(formField.value));

const inputType = computed(() => (type.value === "decimal" ? "number" : type.value));

const value = computed(() => (props.modelValue === "" ? null : props.modelValue));

// What a field the user may not change shows: a calculation as the grid
// rounds it, and a field the role may only read as its answer.
const readOnlyText = computed(() => {
    if (props.autoNumberText !== null) return props.autoNumberText;
    if (type.value === "calculated") return shownValue(props.modelValue, true);
    if (props.aggregated) return totalText(props.modelValue);
    if (props.field.read_only) return shownValue(props.modelValue, false);

    return null;
});

function totalText(v) {
    if (v === null || v === undefined || String(v).trim() === "") return "";

    const n = Number(v);

    if (!Number.isFinite(n)) return String(v);

    return type.value === "number" ? n.toFixed(0) : n.toFixed(2);
}

function shownValue(v, rounded) {
    if (v === null || v === undefined || v === "") return "";
    if (Array.isArray(v)) return v.map((item) => item?.name ?? item).join(", ");
    if (typeof v === "object") return v.name ?? "";
    if (rounded && String(v).trim() !== "" && Number.isFinite(Number(v))) {
        return formatCellValue(Number(v), { formula: props.field.formula });
    }

    return String(v);
}

const rowsLoader = computed(() =>
    ["single-select", "link"].includes(type.value)
        ? appRowsLoader(props.token, linkedTableId(formField.value), props.field.allowed_options)
        : null,
);

const uploader = computed(() =>
    props.uploads
        ? async (files) => (await appService.uploadPublicAppFiles(props.token, files)).data
        : null,
);
</script>
