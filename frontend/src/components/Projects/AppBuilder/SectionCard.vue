<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="bg-white border border-gray-200 rounded-lg shadow-sm">
        <div class="flex items-center justify-between px-4 py-3 border-b border-gray-100">
            <div class="flex items-center gap-2 min-w-0">
                <span
                    class="drag-handle cursor-grab active:cursor-grabbing text-gray-300 hover:text-gray-500 flex-shrink-0 select-none"
                    :title="t('projects.app_builder.drag_to_reorder')"
                    >⠿</span
                >
                <TableCellsIcon class="h-4 w-4 text-indigo-500 flex-shrink-0" />

                <span class="text-sm font-semibold text-gray-900 truncate">{{
                    section.tableName
                }}</span>
                <span
                    v-if="section.workspaceId && section.workspaceId !== appWorkspaceId"
                    class="shrink-0 text-xs text-gray-400 bg-gray-100 rounded px-1.5 py-0.5"
                    >{{ section.workspaceName }}</span
                >
            </div>
            <div class="flex items-center gap-1.5 flex-shrink-0">
                <BaseSelect
                    size="sm"
                    :model-value="section.permLevel || 0"
                    @update:model-value="$emit('perm-change', section.id, Number($event))"
                    :options="permLevelOptions"
                />

                <BaseSelect
                    size="sm"
                    :model-value="section.sectionType"
                    @update:model-value="$emit('type-change', section.id, $event)"
                    :options="sectionTypeOptions"
                    :disabled="section.hasSubmissions"
                />

                <button
                    @click="$emit('move', section.id, -1)"
                    :disabled="!canMoveUp"
                    class="p-1 rounded hover:bg-gray-100 text-gray-400 hover:text-gray-600 disabled:opacity-30 disabled:cursor-default"
                >
                    <ChevronUpIcon class="h-3.5 w-3.5" />
                </button>
                <button
                    @click="$emit('move', section.id, 1)"
                    :disabled="!canMoveDown"
                    class="p-1 rounded hover:bg-gray-100 text-gray-400 hover:text-gray-600 disabled:opacity-30 disabled:cursor-default"
                >
                    <ChevronDownIcon class="h-3.5 w-3.5" />
                </button>
                <button
                    v-if="!section.hasSubmissions"
                    @click="$emit('remove', section.id)"
                    class="p-1 rounded hover:bg-red-50 text-gray-400 hover:text-red-500 transition-colors"
                >
                    <XMarkIcon class="h-4 w-4" />
                </button>
                <LockClosedIcon
                    v-else
                    class="h-4 w-4 text-gray-300 flex-shrink-0"
                    aria-hidden="true"
                />
            </div>
        </div>

        <div
            class="px-4 py-1.5 bg-gray-50 border-b border-gray-100 flex items-center justify-between gap-3"
        >
            <span class="text-xs text-gray-400">
                <span v-if="section.sectionType === 'form'">{{
                    t("projects.app_builder.section_type.form_desc")
                }}</span>
                <span v-else-if="section.sectionType === 'repeating'">{{
                    t("projects.app_builder.section_type.repeating_desc")
                }}</span>
                <span v-else>{{ t("projects.app_builder.section_type.list_desc") }}</span>
            </span>
            <BaseSelect
                size="sm"
                v-if="section.views && section.views.length"
                :model-value="''"
                @update:model-value="onViewSelect($event)"
                :options="viewOptions"
                class="flex-shrink-0"
            />
        </div>

        <!-- Display mode: repeating sections only -->
        <div
            v-if="section.sectionType === 'repeating'"
            class="px-4 py-2 border-t border-gray-50 bg-gray-50/50"
        >
            <div class="flex items-center gap-2">
                <span class="text-xs font-medium text-gray-500 flex-shrink-0">{{
                    t("projects.app_builder.auto_number.layout")
                }}</span>
                <button
                    @click="emit('display-mode-change', section.id, 'vertical')"
                    class="text-xs px-2 py-0.5 rounded border transition-colors"
                    :class="
                        (section.displayMode || 'vertical') === 'vertical'
                            ? 'border-indigo-600 bg-indigo-50 text-indigo-600'
                            : 'border-gray-200 bg-white text-gray-500 hover:border-gray-300'
                    "
                >
                    {{ t("projects.app_builder.auto_number.vertical") }}
                </button>
                <button
                    @click="emit('display-mode-change', section.id, 'table')"
                    class="text-xs px-2 py-0.5 rounded border transition-colors"
                    :class="
                        section.displayMode === 'table'
                            ? 'border-indigo-600 bg-indigo-50 text-indigo-600'
                            : 'border-gray-200 bg-white text-gray-500 hover:border-gray-300'
                    "
                >
                    {{ t("projects.app_builder.auto_number.table") }}
                </button>
            </div>
        </div>

        <!-- Auto-number: section-level config, form sections only -->
        <div
            v-if="section.sectionType === 'form'"
            class="px-4 py-2 border-t border-gray-50 bg-gray-50/50"
        >
            <div class="flex items-center gap-2 flex-wrap">
                <label class="flex items-center gap-1.5 cursor-pointer flex-shrink-0">
                    <input
                        type="checkbox"
                        :checked="section.autoNumberEnabled"
                        @change="onAutoNumberChange('enabled', $event.target.checked)"
                        class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                    />
                    <span class="text-xs font-medium text-gray-500">{{
                        t("projects.app_builder.auto_number.enabled")
                    }}</span>
                </label>
                <template v-if="section.autoNumberEnabled">
                    <BaseSelect
                        size="sm"
                        :model-value="section.autoNumberField || ''"
                        @update:model-value="onAutoNumberChange('field', $event)"
                        :options="autoNumberFieldOptions"
                    />
                    <input
                        type="text"
                        :value="section.autoNumberPrefix || ''"
                        @input="onAutoNumberChange('prefix', $event.target.value)"
                        :placeholder="t('projects.app_builder.auto_number.prefix_placeholder')"
                        class="text-xs border border-gray-200 rounded px-1.5 py-0.5 w-24 bg-white focus:outline-none focus:ring-2 focus:ring-indigo-600"
                    />
                    <BaseSelect
                        size="sm"
                        :model-value="section.autoNumberPadding || 4"
                        @update:model-value="onAutoNumberChange('padding', Number($event))"
                        :options="autoNumberPaddingOptions"
                    />
                    <span v-if="section.autoNumberField" class="text-xs text-gray-400"
                        >→
                        {{
                            formatAutoNumberPreview(
                                section.autoNumberPrefix,
                                section.autoNumberPadding,
                            )
                        }}</span
                    >
                </template>
            </div>
        </div>

        <draggable
            v-if="section.fields.length"
            :list="section.fields"
            item-key="headerId"
            handle=".field-drag-handle"
            tag="ul"
            class="divide-y divide-gray-50"
        >
            <template #item="{ element: field }">
                <li>
                    <div
                        class="flex items-center justify-between gap-3 px-4 py-2 cursor-pointer hover:bg-gray-50 select-none"
                        @click="toggleExpanded(field.headerId)"
                    >
                        <span
                            class="field-drag-handle cursor-grab active:cursor-grabbing text-gray-300 hover:text-gray-500 select-none flex-shrink-0"
                            :title="t('projects.app_builder.drag_to_reorder')"
                            @click.stop
                            >⠿</span
                        >
                        <div class="flex items-center gap-2 min-w-0 flex-1">
                            <ChevronRightIcon
                                class="h-3 w-3 text-gray-300 flex-shrink-0 transition-transform"
                                :class="{ 'rotate-90': expandedField === field.headerId }"
                            />

                            <span
                                class="text-sm truncate"
                                :class="
                                    field.visible ? 'text-gray-700' : 'text-gray-300 line-through'
                                "
                            >
                                {{ field.label || field.name }}
                            </span>
                            <span v-if="field.required" class="text-red-400 text-xs flex-shrink-0"
                                >*</span
                            >
                            <span
                                v-if="field.columnWidth !== 'full'"
                                class="text-xs text-indigo-400 flex-shrink-0"
                            >
                                {{
                                    field.columnWidth === "left"
                                        ? t("projects.app_builder.field.col_left_short")
                                        : t("projects.app_builder.field.col_right_short")
                                }}
                            </span>
                        </div>
                        <button
                            @click.stop="$emit('toggle-field', section.id, field.headerId)"
                            :class="[
                                'relative inline-flex h-4 w-7 flex-shrink-0 rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                                field.visible ? 'bg-indigo-600' : 'bg-gray-200',
                            ]"
                        >
                            <span
                                :class="[
                                    field.visible ? 'translate-x-3' : 'translate-x-0',
                                    'pointer-events-none inline-block h-3 w-3 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                                ]"
                            />
                        </button>
                    </div>

                    <div
                        v-if="expandedField === field.headerId"
                        class="px-4 pb-3 pt-3 bg-indigo-50/40 border-t border-indigo-100"
                    >
                        <div class="grid grid-cols-2 gap-2">
                            <div class="col-span-2">
                                <label class="block text-xs font-medium text-gray-500 mb-0.5">{{
                                    t("projects.app_builder.field.label")
                                }}</label>
                                <input
                                    :value="field.label"
                                    @input="
                                        $emit('update-field', section.id, field.headerId, {
                                            label: $event.target.value,
                                        })
                                    "
                                    class="w-full text-xs border border-gray-200 rounded px-2 py-1 focus:outline-none focus:ring-2 focus:ring-indigo-600 bg-white"
                                    :placeholder="field.name"
                                />
                            </div>
                            <div class="col-span-2">
                                <label class="block text-xs font-medium text-gray-500 mb-0.5">{{
                                    t("projects.app_builder.field.placeholder")
                                }}</label>
                                <input
                                    :value="field.placeholder"
                                    @input="
                                        $emit('update-field', section.id, field.headerId, {
                                            placeholder: $event.target.value,
                                        })
                                    "
                                    class="w-full text-xs border border-gray-200 rounded px-2 py-1 focus:outline-none focus:ring-2 focus:ring-indigo-600 bg-white"
                                />
                            </div>
                            <div>
                                <label class="block text-xs font-medium text-gray-500 mb-0.5">{{
                                    t("projects.app_builder.field.column")
                                }}</label>
                                <BaseSelect
                                    size="sm"
                                    :model-value="field.columnWidth"
                                    @update:model-value="
                                        $emit('update-field', section.id, field.headerId, {
                                            columnWidth: $event,
                                        })
                                    "
                                    :options="columnOptions"
                                />
                            </div>
                            <div class="flex items-end pb-0.5">
                                <label
                                    class="flex items-center gap-1.5 cursor-pointer text-xs text-gray-600"
                                >
                                    <input
                                        type="checkbox"
                                        :checked="
                                            field.required ||
                                            (field.name === 'name' && field.visible)
                                        "
                                        :disabled="field.name === 'name'"
                                        @change="
                                            $emit('update-field', section.id, field.headerId, {
                                                required: $event.target.checked,
                                            })
                                        "
                                        class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600 disabled:opacity-50"
                                    />
                                    {{ t("projects.app_builder.field.required") }}
                                </label>
                            </div>
                            <div
                                v-if="
                                    section.sectionType === 'repeating' &&
                                    section.displayMode === 'table'
                                "
                                class="col-span-2 flex items-center gap-1.5"
                            >
                                <input
                                    type="checkbox"
                                    :id="`tc-${field.headerId}`"
                                    :checked="field.tableColumn !== false"
                                    @change="
                                        emit(
                                            'table-column-change',
                                            section.id,
                                            field.name,
                                            $event.target.checked,
                                        )
                                    "
                                    class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                                />
                                <label
                                    :for="`tc-${field.headerId}`"
                                    class="text-xs text-gray-600 cursor-pointer"
                                    >{{ t("projects.app_builder.field.table_column") }}</label
                                >
                                <span class="text-xs text-gray-400">{{
                                    t("projects.app_builder.field.table_column_hint")
                                }}</span>
                            </div>
                            <div v-if="field.name === 'name' && !field.visible" class="col-span-2">
                                <label class="block text-xs font-medium text-gray-500 mb-0.5">{{
                                    t("projects.app_builder.field.name_fill_label")
                                }}</label>
                                <BaseSelect
                                    size="sm"
                                    :model-value="currentNameFill"
                                    @update:model-value="onNameFillChange($event)"
                                    :options="nameFillOptions"
                                />
                                <p class="mt-1 text-xs text-gray-400">
                                    {{ t("projects.app_builder.field.name_fill_hint") }}
                                </p>
                                <p
                                    v-if="props.showNameFillError && !currentNameFill"
                                    class="mt-1 text-xs text-red-500"
                                >
                                    {{ t("projects.app_builder.field.name_fill_error") }}
                                </p>
                            </div>
                            <div
                                v-if="props.section.sectionType === 'form' && field.name !== 'name'"
                                class="col-span-2"
                            >
                                <label class="block text-xs font-medium text-gray-500 mb-0.5">{{
                                    t("projects.app_builder.field.agg_label")
                                }}</label>
                                <BaseSelect
                                    size="sm"
                                    :model-value="currentAggRule(field.name)"
                                    @update:model-value="onAggRuleChange(field.name, $event)"
                                    :options="aggOptions"
                                />
                                <BaseSelect
                                    size="sm"
                                    v-if="currentAggRule(field.name)"
                                    class="mt-1"
                                    :model-value="currentAggOp(field.name)"
                                    @update:model-value="onAggOpChange(field.name, $event)"
                                    :options="aggOpOptions"
                                />
                                <p class="mt-1 text-xs text-gray-400">
                                    {{ t("projects.app_builder.field.agg_hint") }}
                                </p>
                            </div>

                            <div
                                v-if="
                                    !(field.fieldType === 'linked' || field.linkedId) &&
                                    field.name !== 'name'
                                "
                                class="col-span-2"
                            >
                                <label class="block text-xs font-medium text-gray-500 mb-0.5">{{
                                    t("projects.app_builder.field.fetch_from_label")
                                }}</label>
                                <div
                                    v-if="linkedFieldsLoading[field.fetchFromField]"
                                    class="text-xs text-gray-400 py-1"
                                >
                                    {{ t("projects.app_builder.field.loading_columns") }}
                                </div>
                                <template v-else>
                                    <div class="flex items-center gap-1">
                                        <BaseSelect
                                            size="sm"
                                            class="flex-1"
                                            :model-value="field.fetchFromField || ''"
                                            @update:model-value="
                                                onFetchFromFieldChange(field, $event)
                                            "
                                            :options="[
                                                {
                                                    value: '',
                                                    label: t(
                                                        'projects.app_builder.field.picker_field_placeholder',
                                                    ),
                                                },
                                                ...linkedFieldsInSection.map((lf) => ({
                                                    value: lf.name,
                                                    label: lf.label || lf.name,
                                                })),
                                            ]"
                                        />
                                        <span class="text-xs text-gray-400 flex-shrink-0">›</span>
                                        <BaseSelect
                                            size="sm"
                                            class="flex-1"
                                            :model-value="field.fetchFromCol || ''"
                                            @update:model-value="
                                                onFetchFromColChange(field, $event)
                                            "
                                            :disabled="!field.fetchFromField"
                                            :options="[
                                                {
                                                    value: '',
                                                    label: t(
                                                        'projects.app_builder.field.column_placeholder',
                                                    ),
                                                },
                                                ...(
                                                    linkedTableFields[field.fetchFromField] || []
                                                ).map((col) => ({
                                                    value: col.name,
                                                    label: col.display_name || col.name,
                                                })),
                                            ]"
                                        />
                                    </div>
                                    <p class="mt-1 text-xs text-gray-400">
                                        {{ t("projects.app_builder.field.fetch_from_hint") }}
                                    </p>
                                </template>
                            </div>

                            <div v-if="field.name !== 'name'" class="col-span-2">
                                <label
                                    class="flex items-center gap-1.5 cursor-pointer text-xs text-gray-600"
                                >
                                    <input
                                        type="checkbox"
                                        :checked="!!field.visibilityRule"
                                        @change="onVisibilityToggle(field, $event.target.checked)"
                                        class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                                    />
                                    {{ t("projects.app_builder.field.conditional_label") }}
                                </label>
                                <div v-if="field.visibilityRule" class="mt-1 space-y-1">
                                    <template
                                        v-for="(cond, condIndex) in ruleConditions(field)"
                                        :key="condIndex"
                                    >
                                        <div
                                            v-if="condIndex > 0"
                                            class="flex items-center gap-1 py-0.5"
                                        >
                                            <div class="flex-1 border-t border-gray-100" />
                                            <BaseSelect
                                                size="sm"
                                                class="w-20 flex-shrink-0"
                                                :model-value="ruleCombinator(field)"
                                                @update:model-value="
                                                    onCombinatorChange(field, $event)
                                                "
                                                :options="combinatorOptions"
                                            />
                                            <div class="flex-1 border-t border-gray-100" />
                                        </div>
                                        <div class="flex items-center gap-1">
                                            <BaseSelect
                                                size="sm"
                                                class="flex-1 min-w-0"
                                                :model-value="cond.triggerField || ''"
                                                @update:model-value="
                                                    onConditionChange(field, condIndex, {
                                                        triggerField: $event,
                                                        value: '',
                                                    })
                                                "
                                                :options="[
                                                    {
                                                        value: '',
                                                        label: t(
                                                            'projects.app_builder.field.condition_field_placeholder',
                                                        ),
                                                    },
                                                    ...conditionTriggerFields(field).map((of_) => ({
                                                        value: of_.name,
                                                        label: of_.label || of_.name,
                                                    })),
                                                ]"
                                            />
                                            <BaseSelect
                                                size="sm"
                                                class="w-32 flex-shrink-0"
                                                :model-value="cond.operator || 'equals'"
                                                @update:model-value="
                                                    onConditionChange(field, condIndex, {
                                                        operator: $event,
                                                    })
                                                "
                                                :options="visibilityOperatorOptions"
                                            />
                                            <ConditionValueInput
                                                v-if="
                                                    !['is_empty', 'is_not_empty'].includes(
                                                        cond.operator,
                                                    )
                                                "
                                                :model-value="cond.value"
                                                @update:model-value="
                                                    onConditionChange(field, condIndex, {
                                                        value: $event,
                                                    })
                                                "
                                                :field-type="
                                                    triggerFieldByName(field, cond.triggerField)
                                                        ?.fieldType
                                                "
                                                :linked-id="
                                                    triggerFieldByName(field, cond.triggerField)
                                                        ?.linkedId
                                                "
                                                :parent-table-id="
                                                    triggerFieldByName(field, cond.triggerField)
                                                        ?.parentTableId
                                                "
                                                :operator="cond.operator || 'equals'"
                                                :workspace-id="
                                                    section.workspace_id ||
                                                    section.workspaceId ||
                                                    appWorkspaceId
                                                "
                                                :table-id="section.tableId"
                                                :placeholder="
                                                    t(
                                                        'projects.app_builder.field.condition_value_placeholder',
                                                    )
                                                "
                                            />
                                            <button
                                                v-if="ruleConditions(field).length > 1"
                                                type="button"
                                                @click="removeCondition(field, condIndex)"
                                                class="shrink-0 p-1 text-gray-400 hover:text-red-500"
                                                :title="
                                                    t('projects.app_builder.field.condition_remove')
                                                "
                                            >
                                                <XMarkIcon class="h-3.5 w-3.5" />
                                            </button>
                                        </div>
                                    </template>
                                    <button
                                        type="button"
                                        @click="addCondition(field)"
                                        class="text-xs text-indigo-600 hover:text-indigo-800"
                                    >
                                        + {{ t("projects.app_builder.field.condition_add") }}
                                    </button>
                                </div>
                                <p class="mt-1 text-xs text-gray-400">
                                    {{ t("projects.app_builder.field.conditional_hint") }}
                                </p>
                            </div>
                        </div>
                    </div>
                </li>
            </template>
        </draggable>
        <ul v-else class="divide-y divide-gray-50">
            <li class="px-4 py-3 text-xs text-gray-400 italic">
                {{ t("projects.app_builder.no_fields") }}
            </li>
        </ul>
    </div>
</template>

<script setup>
import { ref, computed, reactive, watch } from "vue";
import draggable from "vuedraggable";
import appService from "@/services/appService";
import { t } from "@/i18n/index.js";
import BaseSelect from "@/components/BaseSelect.vue";
import ConditionValueInput from "@/components/Projects/ConditionValueInput.vue";
import { formatAutoNumberPreview } from "@/utils/projects/appSectionSync";
import {
    TableCellsIcon,
    XMarkIcon,
    ChevronUpIcon,
    ChevronDownIcon,
    ChevronRightIcon,
    LockClosedIcon,
} from "@heroicons/vue/24/outline";

const props = defineProps({
    section: { type: Object, required: true },
    canMoveUp: { type: Boolean, default: false },
    canMoveDown: { type: Boolean, default: false },
    appWorkspaceId: { type: String, default: "" },
    allSections: { type: Array, default: () => [] },
    expandFieldRequest: { type: String, default: null },
    showNameFillError: { type: Boolean, default: false },
});
const emit = defineEmits([
    "remove",
    "type-change",
    "perm-change",
    "toggle-field",
    "update-field",
    "move",
    "apply-view",
    "name-fill-change",
    "agg-rule-change",
    "fetch-from-change",
    "auto-number-change",
    "display-mode-change",
    "table-column-change",
    "name-fill-error-clear",
]);

const expandedField = ref(null);

watch(
    () => props.expandFieldRequest,
    (val) => {
        if (val) expandedField.value = val;
    },
);

const permLevelOptions = computed(() => [
    { value: 0, label: t.value("projects.app_builder.perm.everyone") },
    { value: 1, label: t.value("projects.app_builder.perm.restricted") },
    { value: 2, label: t.value("projects.app_builder.perm.confidential") },
    { value: 3, label: t.value("projects.app_builder.perm.level_n", { n: 3 }) },
    { value: 4, label: t.value("projects.app_builder.perm.level_n", { n: 4 }) },
    { value: 5, label: t.value("projects.app_builder.perm.level_n", { n: 5 }) },
]);

const sectionTypeOptions = computed(() => [
    { value: "form", label: t.value("projects.app_builder.section_type.form") },
    { value: "repeating", label: t.value("projects.app_builder.section_type.repeating") },
    { value: "list", label: t.value("projects.app_builder.section_type.list") },
]);

const columnOptions = computed(() => [
    { value: "full", label: t.value("projects.app_builder.field.col_full") },
    { value: "left", label: t.value("projects.app_builder.field.col_left") },
    { value: "right", label: t.value("projects.app_builder.field.col_right") },
]);

const viewOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.view_inherit_placeholder") },
    ...(props.section.views || []).map((v) => ({ value: v.id, label: v.name })),
]);

const autoNumberFieldOptions = computed(() => [
    { value: "", label: t.value("projects.app_builder.auto_number.field_placeholder") },
    ...autoNumberTextFields.value.map((f) => ({ value: f.name, label: f.label || f.name })),
]);

const autoNumberPaddingOptions = computed(() =>
    [3, 4, 5, 6].map((n) => ({
        value: n,
        label: t.value("projects.app_builder.auto_number.digits", { n }),
    })),
);

// Options for "Fill name from" picker: all fields from all sections, grouped by section label.
const nameFillOptions = computed(() => {
    const opts = [{ value: "", label: t.value("projects.app_builder.none_option") }];

    for (const sec of props.allSections) {
        for (const f of sec.fields || []) {
            if (sec.id === props.section.id && f.name === "name") continue;
            opts.push({
                value: `${sec.id}::${f.name}`,
                label: `${sec.tableName || sec.name} → ${f.label || f.name}`,
            });
        }
    }

    return opts;
});

const currentNameFill = computed(() => {
    const sid = props.section.nameFillSectionId || "";
    const fld = props.section.nameFillField || "";

    return sid && fld ? `${sid}::${fld}` : "";
});

function onNameFillChange(val) {
    if (!val) {
        emit("name-fill-change", props.section.id, "", "");

        return;
    }

    emit("name-fill-error-clear", props.section.id);
    const [secId, field] = val.split("::");

    emit("name-fill-change", props.section.id, secId, field);
}

// Aggregation: load calculation fields for each repeating section from the workspace table.
const repeatingCalcFields = reactive({}); // sectionId -> [{name, display_name}]

watch(
    () => props.allSections,
    async (sections) => {
        for (const sec of sections || []) {
            if (sec.sectionType !== "repeating" || repeatingCalcFields[sec.id] || !sec.tableId)
                continue;
            try {
                const res = await appService.getTableFieldsForApp(
                    props.appWorkspaceId,
                    sec.tableId,
                );

                repeatingCalcFields[sec.id] = (res.data || []).filter(
                    (f) => f.field_type === "calculations",
                );
            } catch {
                repeatingCalcFields[sec.id] = [];
            }
        }
    },
    { immediate: true },
);

const aggOptions = computed(() => {
    const opts = [{ value: "", label: t.value("projects.app_builder.none_option") }];

    for (const sec of props.allSections) {
        if (sec.sectionType !== "repeating") continue;
        for (const f of repeatingCalcFields[sec.id] || []) {
            opts.push({
                value: `${sec.id}::${f.name}`,
                label: `${sec.tableName || sec.name} → ${f.display_name || f.name}`,
            });
        }
    }

    return opts;
});

const aggOpOptions = computed(() => [
    { value: "SUM", label: t.value("projects.app_builder.field.agg_op_sum") },
    { value: "AVERAGE", label: t.value("projects.app_builder.field.agg_op_average") },
    { value: "MIN", label: t.value("projects.app_builder.field.agg_op_min") },
    { value: "MAX", label: t.value("projects.app_builder.field.agg_op_max") },
]);

function aggRuleFor(targetField) {
    return (props.section.aggregationRules || []).find((r) => r.target_field === targetField);
}

function currentAggRule(targetField) {
    const rule = aggRuleFor(targetField);

    if (!rule) return "";

    return `${rule.source_section_id}::${rule.source_field}`;
}

function currentAggOp(targetField) {
    return aggRuleFor(targetField)?.op || "SUM";
}

function onAggRuleChange(targetField, val) {
    if (!val) {
        emit("agg-rule-change", props.section.id, targetField, null);

        return;
    }

    const [srcSecId, srcField] = val.split("::");

    emit("agg-rule-change", props.section.id, targetField, {
        source_section_id: srcSecId,
        source_field: srcField,
        op: currentAggOp(targetField),
    });
}

function onAggOpChange(targetField, op) {
    const rule = aggRuleFor(targetField);

    if (!rule) return;

    emit("agg-rule-change", props.section.id, targetField, {
        source_section_id: rule.source_section_id,
        source_field: rule.source_field,
        op,
    });
}

// linkedTableFields: keyed by the linked picker field's header_name -> [{name, display_name}]
const linkedTableFields = reactive({});
const linkedFieldsLoading = reactive({});

// All linked/picker fields in this section -- used as source options for fetch_from_field
const linkedFieldsInSection = computed(() =>
    (props.section.fields || []).filter((f) => f.fieldType === "linked" || f.linkedId),
);

async function loadLinkedTableFieldsForPicker(pickerField) {
    const key = pickerField.name;

    if (linkedTableFields[key] || linkedFieldsLoading[key]) return;
    const linkedId = pickerField.parentTableId || pickerField.linkedId;

    if (!linkedId) return;
    linkedFieldsLoading[key] = true;
    try {
        const res = await appService.getTableFieldsForApp(props.appWorkspaceId, linkedId);

        linkedTableFields[key] = res.data || [];
    } catch {
        linkedTableFields[key] = [];
    } finally {
        linkedFieldsLoading[key] = false;
    }
}

const visibilityOperatorOptions = computed(() => [
    { value: "equals", label: t.value("projects.app_builder.field.condition_equals") },
    { value: "not_equals", label: t.value("projects.app_builder.field.condition_not_equals") },
    { value: "contains", label: t.value("projects.app_builder.field.condition_contains") },
    { value: "is_empty", label: t.value("projects.app_builder.field.condition_is_empty") },
    { value: "is_not_empty", label: t.value("projects.app_builder.field.condition_is_not_empty") },
]);

const combinatorOptions = computed(() => [
    { value: "and", label: t.value("projects.app_builder.field.condition_and") },
    { value: "or", label: t.value("projects.app_builder.field.condition_or") },
]);

// Any other field in this section can be a condition's trigger field, except
// a file field — its value is never written into the live row before
// submission, so a condition on it could never read anything but empty.
function conditionTriggerFields(field) {
    return (props.section.fields || []).filter(
        (f) => f.name !== field.name && f.fieldType !== "file",
    );
}

// Needed so the condition's value input can pick the right widget
// (status/linked-record picker, date, plain text) for the chosen trigger.
function triggerFieldByName(field, name) {
    return conditionTriggerFields(field).find((f) => f.name === name);
}

// Normalizes either rule shape (the legacy single trigger/operator/value, or
// {combinator, conditions}) into a plain list to iterate in the template —
// one item for a legacy rule, so the picker UI never needs to know which
// shape is actually stored.
function ruleConditions(field) {
    const rule = field.visibilityRule;

    if (!rule) return [];
    if (Array.isArray(rule.conditions) && rule.conditions.length) return rule.conditions;

    return [
        {
            triggerField: rule.triggerField || "",
            operator: rule.operator || "equals",
            value: rule.value || "",
        },
    ];
}

function ruleCombinator(field) {
    return field.visibilityRule?.combinator || "and";
}

function onVisibilityToggle(field, enabled) {
    emit("update-field", props.section.id, field.headerId, {
        visibilityRule: enabled ? { triggerField: "", operator: "equals", value: "" } : null,
    });
}

// A single remaining condition is saved back in the legacy flat shape
// (not a one-item conditions array) — simplest shape for the common case,
// and what every rule saved before AND/OR chaining existed already is.
function onConditionChange(field, index, patch) {
    const conditions = ruleConditions(field).map((c, i) => (i === index ? { ...c, ...patch } : c));

    if (conditions.length === 1) {
        emit("update-field", props.section.id, field.headerId, {
            visibilityRule: { ...conditions[0] },
        });

        return;
    }

    emit("update-field", props.section.id, field.headerId, {
        visibilityRule: { combinator: ruleCombinator(field), conditions },
    });
}

function onCombinatorChange(field, combinator) {
    emit("update-field", props.section.id, field.headerId, {
        visibilityRule: { combinator, conditions: ruleConditions(field) },
    });
}

function addCondition(field) {
    const conditions = [
        ...ruleConditions(field),
        { triggerField: "", operator: "equals", value: "" },
    ];

    emit("update-field", props.section.id, field.headerId, {
        visibilityRule: { combinator: ruleCombinator(field), conditions },
    });
}

function removeCondition(field, index) {
    const conditions = ruleConditions(field).filter((_, i) => i !== index);

    if (conditions.length <= 1) {
        emit("update-field", props.section.id, field.headerId, {
            visibilityRule: conditions.length === 1 ? { ...conditions[0] } : null,
        });

        return;
    }

    emit("update-field", props.section.id, field.headerId, {
        visibilityRule: { combinator: ruleCombinator(field), conditions },
    });
}

function onFetchFromFieldChange(field, pickerName) {
    // Load source columns for the chosen picker, then emit
    if (pickerName) {
        const pickerField = (props.section.fields || []).find((f) => f.name === pickerName);

        if (pickerField) loadLinkedTableFieldsForPicker(pickerField);
    }

    emit("fetch-from-change", props.section.id, field.name, pickerName, "");
}

function onFetchFromColChange(field, col) {
    emit("fetch-from-change", props.section.id, field.name, field.fetchFromField || "", col);
}

// Auto-number text fields in this section (for the target field dropdown)
const autoNumberTextFields = computed(() =>
    (props.section.fields || []).filter(
        (f) =>
            !["name", "status", "assignee", "start_date", "due_date", "description"].includes(
                f.name,
            ) &&
            (f.fieldType === "text" || f.fieldType === "" || !f.fieldType),
    ),
);

function onAutoNumberChange(key, val) {
    const enabled = props.section.autoNumberEnabled ?? false;
    const field = props.section.autoNumberField ?? "";
    const prefix = props.section.autoNumberPrefix ?? "";
    const padding = props.section.autoNumberPadding ?? 4;
    const updated = { enabled, field, prefix, padding, [key]: val };

    emit(
        "auto-number-change",
        props.section.id,
        updated.enabled,
        updated.field,
        updated.prefix,
        updated.padding,
    );
}

function toggleExpanded(headerId) {
    expandedField.value = expandedField.value === headerId ? null : headerId;
    if (expandedField.value) {
        // Pre-load columns for any picker whose fetch_from_field is already configured
        for (const f of props.section.fields || []) {
            if (f.fetchFromField) {
                const picker = (props.section.fields || []).find(
                    (p) => p.name === f.fetchFromField,
                );

                if (picker) loadLinkedTableFieldsForPicker(picker);
            }
        }
    }
}

function onViewSelect(viewId) {
    if (!viewId) return;
    const view = props.section.views?.find((v) => v.id === viewId);

    if (view?.order?.length) {
        emit("apply-view", props.section.id, view.order);
    }
}
</script>
