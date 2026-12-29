<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="space-y-2">
        <BaseCheckbox
            :model-value="Boolean(rule)"
            :label="t('projects.app_builder.field.conditional_label')"
            :description="rule ? t('projects.app_builder.field.conditional_hint') : ''"
            @update:model-value="setEnabled"
        />
        <template v-if="rule">
            <BaseSelect
                v-if="conditions.length > 1"
                class="sm:w-1/3"
                :model-value="combinator"
                :label="t('projects.app_builder.field.condition_combinator_label')"
                :options="combinatorOptions"
                @update:model-value="emitConditions(conditions, $event)"
            />
            <div
                v-for="(condition, index) in conditions"
                :key="index"
                class="flex items-end gap-x-2"
            >
                <div class="grid min-w-0 flex-1 grid-cols-1 gap-2 sm:grid-cols-3">
                    <BaseSelect
                        :model-value="condition.triggerField"
                        :label="t('projects.form_view.field.condition_field_label')"
                        :options="triggerOptions"
                        :placeholder="t('projects.app_builder.field.condition_field_placeholder')"
                        @update:model-value="change(index, { triggerField: $event, value: '' })"
                    />
                    <BaseSelect
                        :model-value="condition.operator"
                        :label="t('projects.form_view.field.condition_operator_label')"
                        :options="operatorOptions"
                        @update:model-value="setOperator(index, $event)"
                    />
                    <FormConditionValueInput
                        v-if="trigger(condition)"
                        :key="condition.triggerField"
                        :model-value="condition.value"
                        :label="t('projects.form_view.field.condition_value_label')"
                        :field="appFormField(trigger(condition))"
                        :operator="condition.operator"
                        :workspace-id="workspaceId"
                        :table-id="tableId"
                        :by-name="appFieldType(trigger(condition)) === 'single-select'"
                        @update:model-value="change(index, { value: $event })"
                    />
                </div>
                <button
                    v-if="conditions.length > 1"
                    type="button"
                    class="mb-2 rounded p-0.5 text-gray-400 hover:text-gray-600"
                    :aria-label="t('projects.app_builder.field.condition_remove')"
                    @click="remove(index)"
                >
                    <XMarkIcon class="h-4 w-4" aria-hidden="true" />
                </button>
            </div>
            <BaseButton size="small" variant="secondary" :prepend-icon="PlusIcon" @click="add">
                {{ t("projects.app_builder.field.condition_add") }}
            </BaseButton>
        </template>
    </div>
</template>

<script setup>
import { computed } from "vue";
import { PlusIcon, XMarkIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import { appFieldType, appFormField } from "@/utils/projects/appSectionSync";
import { CONDITION_OPERATORS, conditionValueWidget } from "@/utils/projects/forms";
import BaseButton from "@/components/BaseButton.vue";
import BaseCheckbox from "@/components/BaseCheckbox.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import FormConditionValueInput from "@/components/Projects/Form/FormConditionValueInput.vue";

const EMPTY_CONDITION = { triggerField: "", operator: "equals", value: "" };

const props = defineProps({
    field: { type: Object, required: true },
    fields: { type: Array, default: () => [] },
    workspaceId: { type: String, required: true },
    tableId: { type: String, required: true },
});

const emit = defineEmits(["update"]);

const rule = computed(() => props.field.visibilityRule);

const combinator = computed(() => rule.value?.combinator || "and");

const conditions = computed(() => {
    if (!rule.value) return [];
    if (rule.value.conditions?.length) return rule.value.conditions;

    return [
        {
            triggerField: rule.value.triggerField || "",
            operator: rule.value.operator || "equals",
            value: rule.value.value || "",
        },
    ];
});

// A file is not in the row until the app is sent, so a condition on it
// would only ever see an empty value.
const triggers = computed(() =>
    props.fields.filter((f) => f.name !== props.field.name && appFieldType(f) !== "file"),
);

const triggerOptions = computed(() =>
    triggers.value.map((f) => ({ value: f.name, label: f.label || f.displayName || f.name })),
);

const operatorOptions = computed(() =>
    CONDITION_OPERATORS.map((op) => ({
        value: op,
        label: t.value(`projects.app_builder.field.condition_${op}`),
    })),
);

const combinatorOptions = computed(() => [
    { value: "and", label: t.value("projects.app_builder.field.condition_and") },
    { value: "or", label: t.value("projects.app_builder.field.condition_or") },
]);

function trigger(condition) {
    return triggers.value.find((f) => f.name === condition.triggerField);
}

// One condition is kept in the flat shape every rule had before AND/OR.
function emitConditions(list, join = combinator.value) {
    if (list.length === 0) emit("update", null);
    else if (list.length === 1) emit("update", { ...list[0] });
    else emit("update", { combinator: join, conditions: list });
}

function setEnabled(on) {
    emit("update", on ? { ...EMPTY_CONDITION } : null);
}

function change(index, patch) {
    emitConditions(conditions.value.map((c, i) => (i === index ? { ...c, ...patch } : c)));
}

// A value picked with one input, such as a row id, means nothing to another.
function setOperator(index, operator) {
    const condition = conditions.value[index];
    const field = appFormField(trigger(condition) || {});
    const kept =
        conditionValueWidget(field, operator) === conditionValueWidget(field, condition.operator);

    change(index, { operator, value: kept ? condition.value : "" });
}

function add() {
    emitConditions([...conditions.value, { ...EMPTY_CONDITION }]);
}

function remove(index) {
    emitConditions(conditions.value.filter((_, i) => i !== index));
}
</script>
