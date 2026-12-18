<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div>
        <div
            v-if="settingsStore.isAppBuilderAvailable"
            class="flex flex-wrap rounded-md bg-gray-100 p-0.5 text-sm"
        >
            <button
                type="button"
                class="flex-auto whitespace-nowrap rounded px-2 py-1 font-medium"
                :aria-pressed="mode === 'simple'"
                :class="mode === 'simple' ? 'bg-white text-gray-900 shadow-sm' : 'text-gray-500'"
                @click="mode = 'simple'"
            >
                {{ t("projects.grid_view.formula_mode_simple") }}
            </button>
            <button
                type="button"
                class="flex-auto whitespace-nowrap rounded px-2 py-1 font-medium"
                :aria-pressed="mode === 'advanced'"
                :class="mode === 'advanced' ? 'bg-white text-gray-900 shadow-sm' : 'text-gray-500'"
                @click="mode = 'advanced'"
            >
                {{ t("projects.grid_view.formula_mode_advanced") }}
            </button>
            <button
                type="button"
                class="flex-auto whitespace-nowrap rounded px-2 py-1 font-medium"
                :aria-pressed="mode === 'rollup'"
                :class="mode === 'rollup' ? 'bg-white text-gray-900 shadow-sm' : 'text-gray-500'"
                @click="mode = 'rollup'"
            >
                {{ t("projects.grid_view.formula_mode_rollup") }}
            </button>
        </div>

        <RollupFieldEditor v-if="mode === 'rollup'" :editor="editor" :table-id="tableId" />

        <div v-else-if="mode === 'advanced'" class="mt-3 relative">
            <label :for="`${id}-expression`" class="block text-sm font-medium text-gray-900">{{
                t("projects.grid_view.formula_expression_label")
            }}</label>
            <p class="mt-1 text-xs text-gray-500">
                {{ t("projects.grid_view.formula_expression_intro") }}
            </p>
            <textarea
                :id="`${id}-expression`"
                ref="expressionInput"
                v-model="expressionSource"
                rows="3"
                class="mt-2 block w-full rounded-md border-0 py-1.5 font-mono text-sm text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 focus:ring-2 focus:ring-indigo-600"
                :class="{ 'ring-red-400 focus:ring-red-500': showError }"
                :placeholder="
                    t('projects.grid_view.formula_expression_example_prefix') +
                    ' ' +
                    exampleExpression
                "
                @input="onExpressionInput"
                @blur="typing = false"
                @keydown.down.prevent="suggestions().move(1)"
                @keydown.up.prevent="suggestions().move(-1)"
                @keydown.enter.prevent="
                    (e) => {
                        if (!suggestions().chooseSelected()) e.target.blur();
                    }
                "
                @keydown.tab="(e) => suggestions().chooseSelected() && e.preventDefault()"
                @keydown.esc="closeSuggestions"
            />
            <p v-if="showError" class="mt-1 text-xs text-red-600" role="alert">
                {{ t(expressionValidation.error.key, expressionValidation.error.params) }}
            </p>
            <p v-else-if="!expressionSource.trim()" class="mt-1 text-xs text-gray-400">
                {{ t("projects.grid_view.formula_expression_example_prefix") }}
                <code class="text-gray-600">{{ exampleExpression }}</code>
            </p>
            <p v-else class="mt-1 text-xs text-gray-400">
                {{ t("projects.grid_view.formula_expression_hint") }}
            </p>
            <details class="mt-2 text-xs text-gray-500" data-testid="formula-functions">
                <summary class="cursor-pointer select-none">
                    {{ t("projects.grid_view.formula_expression_functions") }}
                </summary>
                <div class="mt-1 max-h-48 overflow-auto">
                    <template v-for="group in functionGroups" :key="group.name">
                        <p class="mt-1 font-medium text-gray-700">{{ group.name }}</p>
                        <p v-for="f in group.functions" :key="f.name">
                            <code class="text-gray-700">{{ f.sig }}</code> {{ f.desc }}
                        </p>
                    </template>
                </div>
            </details>
            <p v-if="usesTax" class="mt-1 text-xs text-gray-500">
                {{ t("projects.grid_view.formula_expression_tax_hint") }}
            </p>

            <ul
                v-if="fieldRefs.visible.value && fieldRefs.entries.value.length"
                class="absolute z-10 mt-1 max-h-48 w-full overflow-auto rounded-md bg-white py-1 text-sm shadow-lg ring-1 ring-black ring-opacity-5 focus:outline-none"
            >
                <li
                    v-for="(entry, index) in fieldRefs.entries.value"
                    :key="entry.label"
                    class="cursor-pointer select-none px-3 py-1.5"
                    :class="
                        index === fieldRefs.selected.value
                            ? 'bg-indigo-600 text-white'
                            : 'text-gray-900'
                    "
                    @mousedown.prevent.stop="fieldRefs.choose(entry)"
                    @mouseenter="fieldRefs.selected.value = index"
                >
                    {{ entry.label }}
                </li>
            </ul>
            <ul
                v-if="functionRefs.visible.value && functionRefs.entries.value.length"
                class="absolute z-10 mt-1 max-h-48 w-full overflow-auto rounded-md bg-white py-1 text-sm shadow-lg ring-1 ring-black ring-opacity-5 focus:outline-none"
                data-testid="function-suggestions"
            >
                <li
                    v-for="(entry, index) in functionRefs.entries.value"
                    :key="entry.name"
                    class="cursor-pointer select-none px-3 py-1.5"
                    :class="
                        index === functionRefs.selected.value
                            ? 'bg-indigo-600 text-white'
                            : 'text-gray-900'
                    "
                    @mousedown.prevent.stop="functionRefs.choose(entry)"
                    @mouseenter="functionRefs.selected.value = index"
                >
                    <code>{{ entry.sig }}</code>
                    <span
                        class="ml-2 text-xs"
                        :class="
                            index === functionRefs.selected.value
                                ? 'text-indigo-100'
                                : 'text-gray-500'
                        "
                        >{{ entry.desc }}</span
                    >
                </li>
            </ul>
        </div>

        <div v-else>
            <label class="block text-sm font-medium text-gray-900">{{
                t("projects.grid_view.formula")
            }}</label>
            <Listbox v-model="chosenFormula" as="div">
                <div class="relative mt-2">
                    <ListboxButton
                        :aria-label="t('projects.grid_view.formula')"
                        class="relative w-full cursor-default rounded-md bg-white py-1.5 pl-3 pr-10 text-left text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 focus:outline-none focus:ring-2 focus:ring-indigo-600 sm:text-sm"
                    >
                        <span class="block truncate">
                            {{ chosenFormula?.label || t("projects.grid_view.select_a_formula") }}
                        </span>
                    </ListboxButton>

                    <ListboxOptions
                        class="absolute z-10 mt-1 max-h-60 w-full overflow-auto rounded-md bg-white py-1 text-base shadow-lg ring-1 ring-black ring-opacity-5 focus:outline-none sm:text-sm"
                    >
                        <template v-for="group in formulaGroups" :key="group.key">
                            <li
                                role="presentation"
                                class="px-3 pb-1 pt-2 text-xs font-semibold uppercase tracking-wide text-gray-500"
                            >
                                {{ t(`projects.grid_view.formula_group_${group.key}`) }}
                            </li>
                            <ListboxOption
                                v-for="f in group.items"
                                :key="f.name"
                                :value="f"
                                as="template"
                                v-slot="{ active, selected: isSelected }"
                            >
                                <li
                                    :class="[
                                        active ? 'bg-indigo-600 text-white' : 'text-gray-900',
                                        'cursor-default select-none py-2 pl-3 pr-3',
                                    ]"
                                >
                                    <div class="flex flex-col">
                                        <span
                                            :class="[
                                                isSelected ? 'font-semibold' : 'font-normal',
                                                'truncate',
                                            ]"
                                        >
                                            {{ f.label }}
                                        </span>
                                        <span
                                            :class="[
                                                active ? 'text-indigo-100' : 'text-gray-500',
                                                'text-xs',
                                            ]"
                                            >{{ f.desc }}</span
                                        >
                                        <code
                                            :class="[
                                                active ? 'text-indigo-200' : 'text-gray-400',
                                                'text-[11px]',
                                            ]"
                                            >{{ f.sig }}</code
                                        >
                                    </div>
                                </li>
                            </ListboxOption>
                        </template>
                    </ListboxOptions>
                </div>
            </Listbox>

            <div v-if="chosenFormula">
                <div
                    v-if="['SUM', 'AVERAGE', 'PRODUCT', 'MIN', 'MAX'].includes(chosenFormula?.name)"
                    class="space-y-2"
                >
                    <div class="flex items-center">
                        <input
                            v-model="useMultipleFields"
                            type="checkbox"
                            id="multipleFieldsToggle"
                            class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                        />
                        <label for="multipleFieldsToggle" class="ml-2 block text-sm text-gray-900">
                            {{ t("projects.grid_view.use_multiple_columns") }}
                        </label>
                    </div>

                    <p class="text-xs text-gray-500">
                        <span v-if="useMultipleFields">
                            {{ t("projects.grid_view.pick") }}
                            <strong>{{
                                t("projects.grid_view.one_or_more_numeric_columns")
                            }}</strong>
                            {{ t("projects.grid_view.to") }}
                            {{ chosenFormula.name.toLowerCase() }}
                            {{ t("projects.grid_view.formula_decription") }}
                        </span>
                        <span v-else>
                            {{ t("projects.grid_view.the_formula_will") }}
                            {{ chosenFormula.name.toLowerCase() }}
                            {{ t("projects.grid_view.all_values") }}
                            <strong>{{ t("projects.grid_view.within_this_same_column") }}</strong>{{
                                t("projects.grid_view.no_field_selection_needed")
                            }}
                        </span>
                    </p>
                </div>

                <p
                    v-if="
                        ['ROUND', 'ROUNDUP', 'ROUNDDOWN'].includes(
                            String(chosenFormula?.name).toUpperCase(),
                        )
                    "
                    class="text-xs text-gray-500"
                >
                    {{ t("projects.grid_view.pick_the") }}
                    <strong>{{ t("projects.grid_view.source_numeric_column") }}</strong>
                    {{ t("projects.grid_view.to_round_description") }}
                </p>

                <div
                    v-if="
                        chosenFormula.arity === 'variadic' &&
                        (chosenFormula.fieldsOnly ||
                            (['SUM', 'AVERAGE', 'PRODUCT', 'MIN', 'MAX'].includes(
                                chosenFormula?.name,
                            ) &&
                                useMultipleFields))
                    "
                >
                    <label class="block text-sm font-medium text-gray-900">
                        {{ t("projects.grid_view.columns_to") }}
                        {{ chosenFormula.name.toLowerCase() }}
                        <span class="text-xs text-gray-500 ml-1">{{
                            t("projects.select_one_or_more")
                        }}</span>
                    </label>
                    <p
                        v-if="chosenFormula.fieldsOnly && !chosenFormula.separator"
                        class="text-xs text-gray-500"
                    >
                        {{ t("projects.grid_view.first_picked_column") }}
                    </p>
                    <p v-if="chosenFormula.separator" class="text-xs text-gray-500">
                        {{ t("projects.grid_view.formula_join_order") }}
                    </p>

                    <div
                        class="mt-2 max-h-60 overflow-y-auto border border-gray-300 rounded-md bg-white p-2"
                    >
                        <div class="space-y-2">
                            <div
                                v-for="h in fieldOptionsForArg({
                                    type: chosenFormula.argType,
                                })"
                                :key="h.header_name || h.name"
                                class="flex items-center"
                            >
                                <input
                                    :id="`field-${h.header_name || h.name}`"
                                    v-model="formulaArgs"
                                    :value="h"
                                    type="checkbox"
                                    class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                                />
                                <label
                                    :for="`field-${h.header_name || h.name}`"
                                    class="ml-3 flex-1 text-sm text-gray-900 cursor-pointer py-1"
                                >
                                    {{ fieldLabel(h) }}
                                </label>
                            </div>

                            <div
                                v-if="
                                    fieldOptionsForArg({
                                        type: chosenFormula.argType,
                                    }).length === 0
                                "
                                class="text-center py-4 text-gray-500 text-sm"
                            >
                                {{ t("projects.grid_view.no_suitable_columns_found") }}
                            </div>
                        </div>
                    </div>

                    <div v-if="formulaArgs.length > 0" class="mt-2">
                        <p class="text-xs text-gray-600">
                            {{ t("projects.grid_view.selected") }}
                            {{ formulaArgs.length }}
                            {{ t("projects.grid_view.columns") }}
                        </p>
                    </div>

                    <div v-if="chosenFormula.separator" class="mt-2">
                        <label
                            :for="`${id}-separator`"
                            class="block text-sm font-medium text-gray-900"
                            >{{ t("projects.grid_view.formula_join_separator") }}</label
                        >
                        <input
                            :id="`${id}-separator`"
                            v-model="joinSeparator"
                            type="text"
                            class="mt-1 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 focus:ring-2 focus:ring-indigo-600 sm:text-sm"
                        />
                    </div>
                </div>

                <div v-else-if="chosenFormula.args">
                    <div v-for="(arg, i) in chosenFormula.args" :key="i" class="mt-2">
                        <label class="block text-sm font-medium text-gray-900">
                            {{ argLabel(arg) }}
                        </label>

                        <div v-if="arg.kind === 'field'">
                            <Listbox v-model="formulaArgs[i]" :by="'header_name'" as="div">
                                <div class="relative mt-2">
                                    <ListboxButton
                                        :aria-label="argLabel(arg)"
                                        class="relative w-full cursor-default rounded-md bg-white py-1.5 pl-3 pr-10 text-left text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 focus:outline-none focus:ring-2 focus:ring-indigo-600 sm:text-sm"
                                    >
                                        <span class="block truncate">
                                            {{
                                                (formulaArgs[i] && fieldLabel(formulaArgs[i])) ||
                                                t("projects.grid_view.pick_a_field")
                                            }}
                                        </span>
                                    </ListboxButton>

                                    <ListboxOptions
                                        class="absolute z-10 mt-1 max-h-60 w-full overflow-auto rounded-md bg-white py-1 text-base shadow-lg ring-1 ring-black ring-opacity-5 focus:outline-none sm:text-sm"
                                    >
                                        <ListboxOption
                                            v-for="h in fieldOptionsForArg(arg)"
                                            :key="h.header_name || h.name"
                                            :value="h"
                                            as="template"
                                            v-slot="{ active, selected: isSelected }"
                                        >
                                            <li
                                                :class="[
                                                    active
                                                        ? 'bg-indigo-600 text-white'
                                                        : 'text-gray-900',
                                                    'cursor-default select-none py-2 pl-3 pr-3',
                                                ]"
                                            >
                                                <span
                                                    :class="[
                                                        isSelected
                                                            ? 'font-semibold'
                                                            : 'font-normal',
                                                        'truncate',
                                                    ]"
                                                >
                                                    {{ fieldLabel(h) }}
                                                </span>
                                            </li>
                                        </ListboxOption>
                                    </ListboxOptions>
                                </div>
                            </Listbox>
                        </div>

                        <div v-else-if="arg.type === 'unit'">
                            <BaseSelect
                                :model-value="formulaArgs[i] ?? arg.default"
                                :label="argLabel(arg)"
                                hide-label
                                :options="unitOptions(arg)"
                                @update:model-value="formulaArgs[i] = $event"
                            />
                        </div>

                        <div v-else-if="arg.kind === 'const'">
                            <input
                                v-model.number="formulaArgs[i]"
                                :aria-label="argLabel(arg)"
                                :type="arg.type === 'number' ? 'number' : 'text'"
                                class="block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 focus:ring-2 focus:ring-indigo-600 sm:text-sm"
                                :placeholder="argLabel(arg)"
                                :min="arg.type === 'number' && !arg.allowNegative ? 0 : null"
                                step="1"
                            />
                        </div>
                    </div>
                </div>

                <div
                    v-else-if="
                        chosenFormula.arity === 'variadic' &&
                        ['SUM', 'AVERAGE', 'PRODUCT', 'MIN', 'MAX'].includes(chosenFormula?.name) &&
                        !useMultipleFields
                    "
                >
                    <p class="text-sm text-gray-600">
                        {{ t("projects.grid_view.this_formula_description") }}
                        <strong>{{ t("projects.grid_view.same_folmula") }}</strong>.
                    </p>
                </div>
            </div>

            <p v-if="settingsStore.isAppBuilderAvailable" class="mt-3 text-xs text-gray-500">
                {{ t("projects.grid_view.formula_need_more") }}
                <button
                    type="button"
                    class="font-medium text-indigo-600 hover:text-indigo-500"
                    data-testid="formula-need-more"
                    @click="mode = 'advanced'"
                >
                    {{ t("projects.grid_view.formula_use_advanced") }}
                </button>
            </p>
        </div>
    </div>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, useId } from "vue";
import { t } from "@/i18n/index.js";
import { Listbox, ListboxButton, ListboxOptions, ListboxOption } from "@headlessui/vue";
import { POPULAR_FORMULAS } from "@/constants/formulasCatalog.js";
import { fieldLabel } from "@/utils/projects/rows";
import { useFieldRefAutocomplete } from "@/composables/projects/useFieldRefAutocomplete";
import { useFunctionAutocomplete } from "@/composables/projects/useFunctionAutocomplete";
import { EXPRESSION_FUNCTIONS } from "@/constants/expressionFunctions";
import { useSettingsStore } from "@/store/settings";
import BaseSelect from "@/components/BaseSelect.vue";
import RollupFieldEditor from "@/components/Projects/Grid/RollupFieldEditor.vue";

// editor is what useFormulaEditor returns. It stays with the field editor so
// its state is set and reset there; this only draws it.
const props = defineProps({
    editor: { type: Object, required: true },
    tableId: { type: String, default: "" },
});

const {
    chosenFormula,
    formulaArgs,
    useMultipleFields,
    mode,
    expressionSource,
    expressionValidation,
    exampleExpression,
    allHeaders,
    fieldOptionsForArg,
    joinSeparator,
} = props.editor;

const settingsStore = useSettingsStore();
const id = useId();
const expressionInput = ref(null);
const fieldRefs = useFieldRefAutocomplete({
    text: expressionSource,
    input: () => expressionInput.value,
    fields: allHeaders,
});
const functionRefs = useFunctionAutocomplete({
    text: expressionSource,
    input: () => expressionInput.value,
});

// The list the arrow keys and Enter work on: the fields after a [, else the
// functions.
const suggestions = () => (fieldRefs.visible.value ? fieldRefs : functionRefs);

function closeSuggestions() {
    fieldRefs.close();
    functionRefs.close();
}

const formulaGroups = ["numbers", "dates", "text"].map((key) => ({
    key,
    items: POPULAR_FORMULAS.filter((f) => f.group === key),
}));

const argLabel = (arg) => (arg.labelKey ? t.value(arg.labelKey) : arg.label);

const unitOptions = (arg) =>
    arg.choices.map((value) => ({
        value,
        label: t.value(`projects.grid_view.formula_unit_${value}`),
    }));

const functionGroups = ["Math", "Text", "Date", "Logic"].map((name) => ({
    name,
    functions: EXPRESSION_FUNCTIONS.filter((f) => f.group === name),
}));

// A half-typed expression is nearly always wrong, so it is called wrong
// only after a pause, on leaving the box, and never while a field is being
// picked from the list.
const TYPING_PAUSE_MS = 800;
const typing = ref(false);
let typingTimer = 0;

const usesTax = computed(() => /\bTAX_(TOTAL|AMOUNT)\b/i.test(expressionSource.value));

const showError = computed(
    () =>
        !expressionValidation.value.ok &&
        !typing.value &&
        !fieldRefs.visible.value &&
        !functionRefs.visible.value,
);

function onExpressionInput(event) {
    fieldRefs.onInput(event);
    if (fieldRefs.visible.value) functionRefs.close();
    else functionRefs.onInput(event);
    typing.value = true;
    clearTimeout(typingTimer);
    typingTimer = setTimeout(() => (typing.value = false), TYPING_PAUSE_MS);
}

onBeforeUnmount(() => clearTimeout(typingTimer));
</script>
