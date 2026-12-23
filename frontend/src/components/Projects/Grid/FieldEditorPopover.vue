<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <Popover v-if="popoverVisible" class="popover">
        <PopoverButton ref="popoverButton" style="display: none">{{
            t("projects.grid_view.trigger")
        }}</PopoverButton>
        <Teleport to="body">
            <div
                ref="popoverContent"
                :style="{ ...fieldPopupStyles, ...popoverSize }"
                class="z-[60] rounded-lg bg-white p-4 shadow-xl ring-1 ring-black/5"
                @click.stop
            >
                <PopoverPanel static class="bg-white">
                    <p v-if="isEditMode" class="text-sm font-semibold text-gray-800 mb-2">
                        {{ t("projects.grid_view.edit_field") }}
                    </p>
                    <div class="mt-3">
                        <label
                            for="name"
                            class="block text-sm text-left font-medium leading-6 text-gray-900"
                            >{{ t("projects.grid_view.field_type") }}</label
                        >
                        <div class="mt-2">
                            <Listbox as="div" v-model="selected" :disabled="isEditMode">
                                <div class="relative mt-2">
                                    <ListboxButton
                                        :class="[
                                            'relative w-full cursor-default rounded-md py-1.5 pl-3 pr-10 text-left shadow-sm ring-1 ring-inset ring-gray-300 focus:outline-none sm:text-sm sm:leading-6',
                                            isEditMode
                                                ? 'bg-gray-50 text-gray-500 cursor-not-allowed'
                                                : 'bg-white text-gray-900 focus:ring-2 focus:ring-indigo-600',
                                        ]"
                                    >
                                        <span class="block truncate">{{ selected.name }}</span>
                                        <span
                                            class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-2"
                                        >
                                            <ChevronUpDownIcon
                                                class="h-5 w-5 text-gray-400"
                                                aria-hidden="true"
                                            />
                                        </span>
                                    </ListboxButton>

                                    <transition
                                        leave-active-class="transition ease-in duration-100"
                                        leave-from-class="opacity-100"
                                        leave-to-class="opacity-0"
                                    >
                                        <ListboxOptions
                                            class="absolute z-10 mt-1 max-h-60 w-full overflow-auto rounded-md bg-white py-1 text-base shadow-lg ring-1 ring-black ring-opacity-5 focus:outline-none sm:text-sm"
                                        >
                                            <ListboxOption
                                                as="template"
                                                v-for="type in types"
                                                :key="type.value"
                                                :value="type"
                                                v-slot="{ active, selected: isSelected }"
                                                @click="loadTables(selected)"
                                            >
                                                <li
                                                    :class="[
                                                        active
                                                            ? 'bg-indigo-600 text-white'
                                                            : 'text-gray-900',
                                                        'relative cursor-default select-none py-2 pl-3 pr-9',
                                                    ]"
                                                >
                                                    <span
                                                        :class="[
                                                            isSelected
                                                                ? 'font-semibold'
                                                                : 'font-normal',
                                                            'block truncate',
                                                        ]"
                                                    >
                                                        {{
                                                            type.display_name?.Valid &&
                                                            type.display_name?.String?.trim()
                                                                ? type.display_name.String
                                                                : type.name
                                                        }}
                                                    </span>

                                                    <span
                                                        v-if="isSelected"
                                                        :class="[
                                                            active
                                                                ? 'text-white'
                                                                : 'text-indigo-600',
                                                            'absolute inset-y-0 right-0 flex items-center pr-4',
                                                        ]"
                                                    >
                                                        <CheckIcon
                                                            class="h-5 w-5"
                                                            aria-hidden="true"
                                                        />
                                                    </span>
                                                </li>
                                            </ListboxOption>
                                        </ListboxOptions>
                                    </transition>
                                </div>
                            </Listbox>
                        </div>
                    </div>

                    <FormulaFieldEditor
                        v-if="showsFormulaEditor"
                        class="mt-3 space-y-3"
                        :editor="formulaEditor"
                        :table-id="tableId"
                    />

                    <div v-if="selectedType === 'link'" class="mt-3">
                        <label
                            for="name"
                            class="block text-sm text-left font-medium leading-6 text-gray-900"
                        >
                            {{ t("projects.grid_view.linked_table") }}
                        </label>
                        <div class="mt-2">
                            <Listbox as="div" v-model="selectedTable" :disabled="isEditMode">
                                <div class="relative mt-2">
                                    <ListboxButton
                                        :class="[
                                            'relative w-full cursor-default rounded-md py-1.5 pl-3 pr-10 text-left shadow-sm ring-1 ring-inset ring-gray-300 focus:outline-none sm:text-sm sm:leading-6',
                                            isEditMode
                                                ? 'bg-gray-50 text-gray-500 cursor-not-allowed'
                                                : 'bg-white text-gray-900 focus:ring-2 focus:ring-indigo-600',
                                        ]"
                                    >
                                        <span
                                            class="block truncate"
                                            style="
                                                max-width: 250px;
                                                overflow: hidden;
                                                text-overflow: ellipsis;
                                                white-space: nowrap;
                                            "
                                        >
                                            {{ selectedTableName }}
                                        </span>
                                        <span
                                            class="pointer-events-none absolute inset-y-0 right-0 flex items-center pr-2"
                                        >
                                            <ChevronUpDownIcon
                                                class="h-5 w-5 text-gray-400"
                                                aria-hidden="true"
                                            />
                                        </span>
                                    </ListboxButton>

                                    <transition
                                        leave-active-class="transition ease-in duration-100"
                                        leave-from-class="opacity-100"
                                        leave-to-class="opacity-0"
                                    >
                                        <ListboxOptions
                                            class="absolute z-10 mt-1 max-h-60 w-full overflow-auto rounded-md bg-white py-1 text-base shadow-lg ring-1 ring-black ring-opacity-5 focus:outline-none sm:text-sm"
                                            style="right: 0; left: auto"
                                        >
                                            <ListboxOption
                                                as="template"
                                                v-for="table in linkTables"
                                                :key="table.id"
                                                :value="table"
                                                v-slot="{ active, selected: isSelected }"
                                            >
                                                <li
                                                    :class="[
                                                        active
                                                            ? 'bg-indigo-600 text-white'
                                                            : 'text-gray-900',
                                                        'relative cursor-default select-none py-2 pl-3 pr-9',
                                                    ]"
                                                >
                                                    <span
                                                        :class="[
                                                            isSelected
                                                                ? 'font-semibold'
                                                                : 'font-normal',
                                                            'block truncate',
                                                        ]"
                                                    >
                                                        {{
                                                            table.display_name?.Valid &&
                                                            table.display_name?.String?.trim()
                                                                ? table.display_name.String
                                                                : table.name
                                                        }}
                                                    </span>

                                                    <span
                                                        v-if="isSelected"
                                                        :class="[
                                                            active
                                                                ? 'text-white'
                                                                : 'text-indigo-600',
                                                            'absolute inset-y-0 right-0 flex items-center pr-4',
                                                        ]"
                                                    >
                                                        <CheckIcon
                                                            class="h-5 w-5"
                                                            aria-hidden="true"
                                                        />
                                                    </span>
                                                </li>
                                            </ListboxOption>
                                        </ListboxOptions>
                                    </transition>
                                </div>
                            </Listbox>
                        </div>
                    </div>

                    <div class="mt-2">
                        <input
                            v-model="newField"
                            type="text"
                            name="value"
                            id="value"
                            maxlength="50"
                            class="block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                            :placeholder="t('projects.grid_view.new_field_name')"
                        />
                    </div>

                    <div
                        v-if="selected.value === 'link' && !isEditMode"
                        class="mt-2 flex items-center"
                    >
                        <input
                            type="checkbox"
                            v-model="linkBothDirections"
                            :name="inputName"
                            class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                        />
                        <span class="ml-2 text-gray-900 sm:text-sm sm:leading-6">
                            {{ inputName }}
                        </span>
                    </div>

                    <div
                        v-if="selectedType === 'link' && settingsStore.isAppBuilderAvailable"
                        class="mt-2"
                    >
                        <div class="flex items-center">
                            <input
                                type="checkbox"
                                v-model="singleLink"
                                :id="`${id}-single-link`"
                                :aria-describedby="`${id}-single-link-hint`"
                                class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                            />
                            <label
                                :for="`${id}-single-link`"
                                class="ml-2 text-gray-900 sm:text-sm sm:leading-6"
                            >
                                {{ t("projects.grid_view.single_link") }}
                            </label>
                        </div>
                        <p :id="`${id}-single-link-hint`" class="mt-1 text-xs text-gray-400">
                            {{ t("projects.grid_view.single_link_hint") }}
                        </p>
                    </div>

                    <div
                        v-if="selected.value === 'link' && linkBothDirections"
                        class="mt-2 flex items-center"
                    >
                        <input
                            v-model="fieldNameInSecondTable"
                            type="text"
                            name="value"
                            maxlength="50"
                            id="value"
                            :disabled="isEditMode"
                            :class="[
                                'block w-full rounded-md border-0 py-1.5 shadow-sm ring-1 ring-inset ring-gray-300 sm:text-sm sm:leading-6',
                                isEditMode
                                    ? 'bg-gray-50 text-gray-500 cursor-not-allowed'
                                    : 'bg-white text-gray-900 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600',
                            ]"
                            :placeholder="t('projects.grid_view.new_field_name_in_secound_table')"
                        />
                    </div>

                    <div class="mt-4 flex justify-end gap-x-2">
                        <BaseButton
                            type="button"
                            size="small"
                            variant="secondary"
                            @click="popoverVisible = false"
                        >
                            {{ t("common.button.cancel") }}
                        </BaseButton>
                        <BaseButton
                            v-if="isEditMode && editingFieldIsCalculations"
                            type="button"
                            size="small"
                            @click="saveFieldFormula()"
                        >
                            {{ t("common.button.save") }}
                        </BaseButton>
                        <BaseButton
                            v-else-if="isEditMode"
                            type="button"
                            size="small"
                            @click="saveFieldEdit()"
                        >
                            {{ t("common.button.save") }}
                        </BaseButton>
                        <BaseButton v-else type="button" size="small" @click="createNewField()">
                            {{ t("common.button.create") }}
                        </BaseButton>
                    </div>
                </PopoverPanel>
            </div>
        </Teleport>
    </Popover>

    <ConfirmDialog
        :open="showSingleLinkConfirm"
        :title="t('projects.grid_view.single_link_confirm_title')"
        :message="
            t('projects.grid_view.single_link_confirm_message', { count: singleLinkAffectedRows })
        "
        :confirm-label="t('common.button.confirm')"
        @confirm="confirmSingleLinkTruncate"
        @close="cancelSingleLinkConfirm"
    />
</template>

<script setup>
import { t } from "@/i18n/index.js";
import { ref, computed, watch, nextTick, onBeforeUnmount, toRef, useId } from "vue";
import { useRoute } from "vue-router";
import {
    Popover,
    PopoverButton,
    PopoverPanel,
    Listbox,
    ListboxButton,
    ListboxOptions,
    ListboxOption,
} from "@headlessui/vue";
import { CheckIcon, ChevronUpDownIcon } from "@heroicons/vue/20/solid";
import BaseButton from "@/components/BaseButton.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import { POPULAR_FORMULAS } from "@/constants/formulasCatalog.js";
import { useAnchoredPopup } from "@/composables/useAnchoredPopup";
import { useFormulaEditor } from "@/composables/projects/useFormulaEditor";
import FormulaFieldEditor from "@/components/Projects/Grid/FormulaFieldEditor.vue";
import workspaceService from "@/services/workspaceService";
import { useWorkspaceStore } from "@/store/workspaces";
import { useSettingsStore } from "@/store/settings";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { fieldLabel } from "@/utils/projects/rows";
import { formulaArgsFor, joinSeparatorOf, normalizeFormulaSpec } from "@/utils/projects/formulas";
import { workspaceTables } from "@/utils/projects/tree";

const props = defineProps({
    tableId: { type: String, default: "" },
    tableHeaders: { type: Array, default: () => [] },
    canManageFields: { type: Boolean, default: false },
    viewId: { type: String, default: null },
});

const emit = defineEmits(["created", "update-header"]);

const route = useRoute();
const workspaceStore = useWorkspaceStore();
const settingsStore = useSettingsStore();

const id = useId();

const linkBothDirections = ref(false);
const singleLink = ref(false);
const showSingleLinkConfirm = ref(false);
const singleLinkAffectedRows = ref(0);
const inputName = ref(t.value("projects.grid_view.link_table_both_directions"));
const fieldNameInSecondTable = ref("");
let newField = ref("");

const types = [
    { name: t.value("projects.grid_view.types_text"), value: "text" },
    { name: t.value("projects.grid_view.types_number"), value: "number" },
    { name: t.value("projects.grid_view.types_decimal"), value: "decimal" },
    { name: t.value("projects.grid_view.types_checkbox"), value: "bool" },
    {
        name: t.value("projects.grid_view.types_link_to_records"),
        value: "link",
    },
    {
        name: t.value("projects.grid_view.types_single_select"),
        value: "single select",
    },
    { name: t.value("projects.grid_view.types_person"), value: "assignee" },
    { name: t.value("projects.grid_view.types_date"), value: "date" },
    {
        name: t.value("projects.grid_view.types_calculations"),
        value: "calculations",
    },
    {
        name: t.value("projects.grid_view.types_link_to_table"),
        value: "master link",
    },
    { name: t.value("projects.grid_view.types_website_url"), value: "url" },
    { name: t.value("projects.grid_view.types_file"), value: "file" },
];

const linkTables = ref([]);
const selected = ref({
    name: t.value("projects.grid_view.types_text"),
    value: "text",
});
const selectedTable = ref(linkTables.value[0]);
const popoverVisible = ref(false);
const popoverContent = ref(null);
const { floatingStyles: fieldPopupStyles, anchorTo: anchorFieldPopup } = useAnchoredPopup({
    floating: popoverContent,
});
const handleClickOutside = (event) => {
    if (!popoverContent.value) return;
    // The confirm dialog is teleported outside popoverContent, and mousedown
    // precedes click, so without this its own buttons would close the popover
    // before confirmSingleLinkTruncate runs.
    if (showSingleLinkConfirm.value) return;

    // A select inside the popover lists its options in a portal outside it;
    // picking one with the mouse is not a click outside.
    if (event.target instanceof Element && event.target.closest('[role="listbox"]')) return;

    const popoverContentElement =
        popoverContent.value instanceof Element
            ? popoverContent.value
            : (popoverContent.value.$el ?? null);

    if (popoverContentElement && !popoverContentElement.contains(event.target)) {
        popoverVisible.value = false;
        newField.value = "";
        selected.value = types[0];
        selectedTable.value = linkTables.value[0];
        document.removeEventListener("mousedown", handleClickOutside);
    }
};

const togglePopover = async (event) => {
    anchorFieldPopup(event.currentTarget);
    popoverVisible.value = !popoverVisible.value;

    if (!popoverVisible.value) {
        document.removeEventListener("mousedown", handleClickOutside);

        return;
    }

    await nextTick();
    document.addEventListener("mousedown", handleClickOutside);
};

async function loadTables(selected) {
    if (selected.value === "link") {
        try {
            const tableID = props.tableId;

            const response = await workspaceStore.fetchWorkspaceNav(route.params.id);
            const workspace = response.data;

            if (!workspace) {
                return;
            }

            const allTables = [...(workspace.tables || []), ...(workspace.children || [])];

            const remainingTables = allTables.filter((table) => {
                return (
                    table.id !== tableID &&
                    (table.single_select === false || table.single_select == null) &&
                    (!table.parent_table_id || table.parent_table_id === "")
                );
            });

            const uniqueTables = Array.from(new Set(remainingTables.map((table) => table.id))).map(
                (id) => remainingTables.find((table) => table.id === id),
            );

            const filteredTables = uniqueTables.filter((table) => {
                if (
                    typeof table.single_select === "undefined" ||
                    typeof table.parent_table_id === "undefined"
                ) {
                    return false;
                }

                const isSingleSelect = table.single_select === true;
                const isLinkedTable =
                    table.parent_table_id !== null && table.parent_table_id !== "";

                return !isSingleSelect && !isLinkedTable;
            });

            linkTables.value.splice(0, linkTables.value.length, ...filteredTables);
        } catch (error) {
            console.warn("loadTables failed:", error);
        }
    }
}

const formulaEditor = useFormulaEditor(toRef(props, "tableHeaders"));
const {
    chosenFormula,
    formulaArgs,
    useMultipleFields,
    joinSeparator,
    mode: formulaMode,
    expressionSource,
    expressionValidation,
    allHeaders,
    payload: getFormulaPayload,
} = formulaEditor;

// A formula spec is complete once it names a simple-mode function or holds
// an Advanced-mode expression — the two shapes payload() can return.
const isValidFormulaSpec = (spec) => !!spec && (!!spec.name || spec.type === "expression");

// Why the formula cannot be saved, or "" when it can.
function formulaProblem(spec) {
    if (!isValidFormulaSpec(spec)) return t.value("projects.grid_view.pick_formula_alert");

    if (spec.name === "JOIN" && spec.args.length < 3) {
        return t.value("projects.grid_view.formula_join_needs_two");
    }

    const { ok, error } = expressionValidation.value;

    if (spec.type === "expression" && !ok) return t.value(error.key, error.params);

    return "";
}

function createNewField() {
    if (!props.canManageFields) {
        useAlertStore().showError(t.value("projects.grid_view.no_permission_edit_fields"));

        return;
    }

    const isCalculations = (selected.value?.value || "").toUpperCase() === "CALCULATIONS";
    const isFile = selected.value.value === "file";
    // A table picked for a link and then left is still selected; only a link
    // field has one.
    const linkedTableID = selected.value.value === "link" ? selectedTable.value?.id || null : null;
    const formulaSpec = isCalculations ? getFormulaPayload() : null;
    let problem = isCalculations ? formulaProblem(formulaSpec) : "";

    if (!(newField.value || "").trim()) {
        problem = t.value("projects.grid_view.field_name_required");
    }

    if (problem) {
        useAlertStore().showError(problem);

        return;
    }

    workspaceService
        .createNewField({
            fieldNameDisplay: (newField.value || "").trim(),
            fieldType: selected.value.value,
            workspace_id: route.params.id,
            table_id: route.params.tid,
            linkedTableID,
            selectedType: selected.value.value,
            linkBothDirections: linkBothDirections.value,
            fieldNameInSecondTableDisplay: (fieldNameInSecondTable.value || "").trim(),
            view_id: props.viewId,
            formula: isCalculations ? formulaSpec : null,
            header_usage: isCalculations ? "calculations" : isFile ? "file" : undefined,
        })
        .then((response) => {
            const newFieldData = response.data;

            if (newFieldData.header_usage == "single select") {
                newFieldData.single_select = true;
            }

            newFieldData.parent_table_id = linkedTableID;

            newFieldData.header_type = newFieldData.header_type.toUpperCase();

            if (isFile && !newFieldData.header_usage) {
                newFieldData.header_usage = "file";
            }

            if (isCalculations && formulaSpec) {
                newFieldData.formula = formulaSpec;
            }

            const finish = () => {
                emit("created", newFieldData);

                linkBothDirections.value = false;
                singleLink.value = false;
                popoverVisible.value = false;

                nextTick(() => {
                    newField.value = "";
                    selected.value = types[0];
                    selectedTable.value = null;
                });
            };

            if (selected.value.value === "link" && singleLink.value) {
                // A new field has no rows to truncate.
                workspaceService
                    .setFieldSingleLink(
                        route.params.id,
                        route.params.tid,
                        newFieldData.name,
                        true,
                        true,
                    )
                    .then(() => {
                        newFieldData.single_link = true;
                        finish();
                    })
                    .catch((error) => {
                        useAlertStore().showError(extractErrorMessage(error));
                        finish();
                    });
            } else {
                finish();
            }
        })
        .catch((error) => {
            popoverVisible.value = false;
            useAlertStore().showError(
                error.response?.data || t.value("projects.grid_view.failed_to_add_field"),
            );
        });
}

const selectedTableName = computed(() => {
    const table = selectedTable.value;

    if (!table) return t.value("projects.dialogs.master_link_dialog.select_table");

    return table.display_name?.Valid && table.display_name?.String?.trim()
        ? table.display_name.String
        : table.name;
});

const selectedType = computed(() => selected.value.value);

watch(popoverVisible, (visible) => {
    if (!visible) {
        newField.value = "";
        fieldNameInSecondTable.value = "";
        linkBothDirections.value = false;
        singleLink.value = false;

        editingField.value = null;
        formulaEditor.reset();
    }
});

// Clear stale type-specific state whenever the field type selector changes.
// Without this, switching from "link" to "calculations" leaves linkBothDirections=true
// and fieldNameInSecondTable set, causing a backend validation error on save.
// Skip during edit mode. handleEditField sets selected then populates formula/link state.
watch(selected, (newType) => {
    if (isEditMode.value) return;
    linkBothDirections.value = false;
    fieldNameInSecondTable.value = "";
    formulaEditor.reset();
    if (newType?.value === "link") {
        loadTables(newType);
    } else {
        selectedTable.value = null;
    }
});

const editingField = ref(null);

const isEditMode = computed(() => editingField.value !== null);

const editingFieldIsCalculations = computed(
    () => (editingField.value?.header_usage || "").toLowerCase() === "calculations",
);

const showsFormulaEditor = computed(
    () =>
        selected.value.value === "calculations" ||
        (isEditMode.value && editingFieldIsCalculations.value),
);

const popoverSize = computed(() =>
    showsFormulaEditor.value
        ? { width: "min(340px, calc(100vw - 1rem))", maxWidth: "min(340px, calc(100vw - 1rem))" }
        : { maxWidth: "250px" },
);

async function handleEditField(field, anchor) {
    editingField.value = null; // clear stale state before re-populating
    editingField.value = field;

    const usage = (field.header_usage || "").toLowerCase();
    // A field with linked_id is a link even when header_usage was never
    // recorded.
    const isUnrecordedLink = !usage && !!field.linked_id;
    const isLink = usage === "link" || isUnrecordedLink;
    const matchedType = isUnrecordedLink
        ? types.find((t) => t.value === "link")
        : types.find((t) => t.value === usage) || types[0];

    selected.value = matchedType;

    newField.value = field.display_name?.String?.trim() || field.display_name || field.name || "";

    // For link fields: load available tables then pre-select the linked one.
    // field.linked_id is the junction table ID (created for the link).
    // The junction table has parent_table_id = the actual target table ID.
    if (isLink) {
        await loadTables(matchedType);
        if (field.linked_id) {
            try {
                const response = await workspaceStore.fetchWorkspaceNav(route.params.id);
                const allTables = workspaceTables(response.data);
                // Resolve junction table → actual target table via parent_table_id
                const junctionTable = allTables.find((t) => t.id === field.linked_id);
                const targetId = junctionTable?.parent_table_id;

                if (targetId) {
                    const target = allTables.find((t) => t.id === targetId);

                    if (target) selectedTable.value = target;
                }
            } catch (_) {
                /* ignore */
            }
        }

        linkBothDirections.value = !!field.link_both_directions;
        singleLink.value = !!field.single_link;
        // linked_name is the other side's column, so its name is looked up.
        const otherSide = selectedTable.value?.headers?.find((h) => h.name === field.linked_name);

        fieldNameInSecondTable.value = otherSide ? fieldLabel(otherSide) : "";
    }

    // Calculate formula + args before opening. Args are applied after nextTick so
    // that watch(chosenFormula) fires first and doesn't wipe what we set.
    let pendingUseMultipleFields = false;
    let pendingFormulaArgs = [];
    let pendingSeparator = ", ";

    const spec = usage === "calculations" ? normalizeFormulaSpec(field.formula) : null;

    if (spec?.type === "rollup") {
        formulaMode.value = "rollup";
        formulaEditor.loadRollup(spec);
    } else if (spec?.type === "expression") {
        formulaMode.value = "advanced";
        formulaEditor.loadExpression(spec.source);
    } else {
        formulaMode.value = "simple";
        expressionSource.value = "";

        const formula = spec?.name ? POPULAR_FORMULAS.find((f) => f.name === spec.name) : null;

        if (formula) {
            chosenFormula.value = formula;
            if (spec.args?.length) {
                pendingUseMultipleFields = formula.arity === "variadic";
                pendingFormulaArgs = formulaArgsFor(formula, spec, allHeaders.value);
                if (formula.separator) pendingSeparator = joinSeparatorOf(spec);
            }
        }
    }

    anchorFieldPopup(anchor);
    popoverVisible.value = true;

    // Wait for watch(chosenFormula) to fire (it resets useMultipleFields/formulaArgs),
    // then apply our pre-filled values on top.
    await nextTick();
    useMultipleFields.value = pendingUseMultipleFields;
    formulaArgs.value = pendingFormulaArgs;
    joinSeparator.value = pendingSeparator;

    document.addEventListener("mousedown", handleClickOutside);
}

// Saves display name if it differs from the stored value. Returns false on error.
async function saveDisplayNameIfChanged() {
    const original = editingField.value.display_name?.String?.trim() || editingField.value.name;
    const updated = newField.value.trim();

    if (updated === original || !updated) return true;

    try {
        const response = await workspaceService.updateDisplayName({
            workspace_id: route.params.id,
            table_id: route.params.tid,
            view_id: props.viewId || route.params.fid,
            header_name: editingField.value.name,
            display_name: updated,
            visible: editingField.value.name === "name" || editingField.value.visible,
        });

        emit("update-header", editingField.value.name, {
            display_name: response.data.display_name,
        });

        return true;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));

        return false;
    }
}

async function saveFieldFormula() {
    const formulaSpec = getFormulaPayload();
    const problem = formulaProblem(formulaSpec);

    if (problem) {
        useAlertStore().showError(problem);

        return;
    }

    try {
        await workspaceService.updateFieldFormula({
            workspace_id: route.params.id,
            table_id: route.params.tid,
            field_name: editingField.value.name,
            formula: formulaSpec,
        });

        // Patch local header so cell values recompute
        emit("update-header", editingField.value.name, { formula: formulaSpec });
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));

        return;
    }

    await saveDisplayNameIfChanged();
    popoverVisible.value = false;
}

// Returns false on error, or when turning it on would truncate rows: the
// confirm dialog then resolves it and the popover stays open until it does.
async function saveSingleLinkIfChanged(force = false) {
    if (selectedType.value !== "link") return true;
    const original = !!editingField.value.single_link;

    if (!force && singleLink.value === original) return true;

    try {
        const response = await workspaceService.setFieldSingleLink(
            route.params.id,
            route.params.tid,
            editingField.value.name,
            singleLink.value,
            force,
        );

        if (response.data?.needs_confirmation) {
            singleLinkAffectedRows.value = response.data.affected_rows;
            showSingleLinkConfirm.value = true;

            return false;
        }

        emit("update-header", editingField.value.name, { single_link: singleLink.value });

        return true;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));

        return false;
    }
}

async function confirmSingleLinkTruncate() {
    showSingleLinkConfirm.value = false;
    const ok = await saveSingleLinkIfChanged(true);

    if (ok) popoverVisible.value = false;
}

function cancelSingleLinkConfirm() {
    showSingleLinkConfirm.value = false;
    singleLink.value = !!editingField.value.single_link;
}

async function saveFieldEdit() {
    const nameOk = await saveDisplayNameIfChanged();
    const singleLinkOk = await saveSingleLinkIfChanged();

    if (nameOk && singleLinkOk) popoverVisible.value = false;
}

onBeforeUnmount(() => {
    document.removeEventListener("mousedown", handleClickOutside);
});

defineExpose({ toggle: togglePopover, edit: handleEditField });
</script>

<style scoped>
.popover {
    position: absolute;
}
</style>
