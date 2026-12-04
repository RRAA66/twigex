<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <FormDialog
        :open="open"
        :title="t('projects.table_rules.title', { table: tableName })"
        :confirm-label="t('projects.table_rules.save')"
        :confirm-disabled="!view || busy"
        :loading="saving"
        width="sm:max-w-2xl"
        scrollable
        @confirm="saveRules"
        @close="emit('close')"
    >
        <div v-if="view" class="space-y-6 text-sm text-gray-700">
            <section class="space-y-3">
                <h4 class="font-semibold text-gray-900">
                    {{ t("projects.table_rules.lines_heading") }}
                </h4>
                <p class="text-xs text-gray-500">{{ t("projects.table_rules.lines_hint") }}</p>

                <p v-if="view.lines_tables.length">
                    {{
                        t("projects.table_rules.has_lines", {
                            tables: view.lines_tables.map((l) => tableLabel(l.table_id)).join(", "),
                        })
                    }}
                </p>
                <p v-if="marked">
                    {{
                        t("projects.table_rules.marked", {
                            table: tableLabel(view.rules.lines_of_table_id),
                            field: linkLabel(view.rules.lines_link_field),
                        })
                    }}
                </p>
                <BaseSelect
                    v-else
                    v-model="linkField"
                    :label="t('projects.table_rules.link_field_label')"
                    :placeholder="t('projects.table_rules.link_field_placeholder')"
                    :options="linkOptions"
                />

                <div class="flex gap-x-2">
                    <BaseButton
                        variant="secondary"
                        size="small"
                        :is-disabled="!chosenLink || busy"
                        :is-loading="checking"
                        @click="check"
                    >
                        {{ t("projects.table_rules.check") }}
                    </BaseButton>
                    <BaseButton
                        v-if="preview"
                        size="small"
                        :is-disabled="!preview.ready || busy"
                        :is-loading="converting"
                        @click="convert"
                    >
                        {{ t("projects.table_rules.convert") }}
                    </BaseButton>
                    <BaseButton
                        v-if="marked"
                        variant="secondary"
                        size="small"
                        :is-disabled="busy"
                        @click="unmark"
                    >
                        {{ t("projects.table_rules.unmark") }}
                    </BaseButton>
                </div>

                <p v-if="converted" class="text-green-700" role="status">{{ converted }}</p>

                <div v-if="report" class="space-y-3 rounded-md bg-gray-50 p-3">
                    <h5 class="font-medium text-gray-900">
                        {{
                            preview
                                ? t("projects.table_rules.preview_rules")
                                : t("projects.table_rules.last_conversion")
                        }}
                    </h5>
                    <p v-if="!report.rules.length" class="text-gray-500">
                        {{ t("projects.table_rules.preview_no_rules") }}
                    </p>
                    <div v-for="choice in report.rules" :key="choice.kind">
                        <p class="font-medium">{{ kindLabel(choice) }}</p>
                        <p v-if="preview && choice.options.length > 1" class="text-amber-700">
                            {{ t("projects.table_rules.choose_winner") }}
                        </p>
                        <label
                            v-for="option in choice.options"
                            :key="option.section_id"
                            class="mt-1 flex items-start gap-x-2"
                        >
                            <input
                                v-if="preview && choice.options.length > 1"
                                type="radio"
                                class="mt-1"
                                :name="choice.kind"
                                :checked="winners[choice.kind] === option.section_id"
                                @change="choose(choice.kind, option.section_id)"
                            />
                            <span>
                                <span v-for="line in option.summary" :key="line" class="block">{{
                                    line
                                }}</span>
                                <span class="block text-xs text-gray-500">
                                    {{
                                        t("projects.table_rules.from_app", {
                                            app: option.app_name,
                                            section: option.section_name,
                                        })
                                    }}
                                    <template v-if="!preview && choice.options.length > 1">
                                        ·
                                        {{
                                            option.section_id === choice.chosen
                                                ? t("projects.table_rules.used")
                                                : t("projects.table_rules.not_used")
                                        }}
                                    </template>
                                </span>
                            </span>
                        </label>
                    </div>

                    <p>
                        {{
                            t(
                                preview
                                    ? "projects.table_rules.preview_lines"
                                    : "projects.table_rules.converted_report",
                                {
                                    placed: report.placed,
                                    lines: report.lines,
                                    date: convertedOn,
                                },
                            )
                        }}
                    </p>
                    <p v-if="!preview && view.lines_now" data-test="lines-now">
                        {{
                            t("projects.table_rules.lines_now", {
                                lines: view.lines_now.lines,
                                noParent: view.lines_now.no_parent,
                            })
                        }}
                    </p>
                    <div v-for="list in unplaced" :key="list.text">
                        <p>{{ t(list.text, { count: list.count }) }}</p>
                        <ul class="ml-4 list-disc text-xs">
                            <li v-for="line in list.items" :key="line.id">
                                {{ line.name || line.id }}
                            </li>
                        </ul>
                    </div>
                    <div v-if="report.changed_totals_count">
                        <p>
                            {{
                                t("projects.table_rules.totals_change", {
                                    count: report.changed_totals_count,
                                })
                            }}
                        </p>
                        <ul class="ml-4 list-disc text-xs">
                            <li v-for="c in report.changed_totals" :key="c.id + c.field">
                                {{
                                    t("projects.table_rules.total_change_row", {
                                        name: c.name,
                                        field: c.field,
                                        old: c.old || "—",
                                        new: c.new,
                                    })
                                }}
                            </li>
                        </ul>
                    </div>
                    <p v-if="preview" class="text-xs text-gray-500">
                        {{ t("projects.table_rules.took", { ms: preview.took_ms }) }}
                    </p>
                </div>
            </section>

            <section class="space-y-2">
                <h4 class="font-semibold text-gray-900">
                    {{ t("projects.table_rules.set_heading") }}
                </h4>
                <p class="text-xs text-gray-500">{{ t("projects.table_rules.set_intro") }}</p>
                <SetFieldRuleEditor
                    v-for="(row, i) in rules.set_fields"
                    :key="i"
                    :rule="row"
                    :fields="fields[tableId] || []"
                    :rows="previewRows"
                    @update="Object.assign(row, $event)"
                    @remove="rules.set_fields.splice(i, 1)"
                />
                <button
                    v-if="rules.set_fields.length < 2"
                    type="button"
                    class="text-xs font-medium text-indigo-600"
                    @click="rules.set_fields.push({ field: '', source: '' })"
                >
                    {{ t("projects.table_rules.add") }}
                </button>
            </section>

            <section v-if="ruled" class="space-y-4">
                <h4 class="font-semibold text-gray-900">
                    {{ t("projects.table_rules.rules_heading") }}
                </h4>
                <p class="text-xs text-gray-500">{{ t("projects.table_rules.rules_hint") }}</p>

                <BaseCheckbox
                    v-model="numbered"
                    :label="t('projects.app_builder.auto_number.enabled')"
                />
                <div v-if="numbered" class="grid grid-cols-3 items-end gap-3">
                    <BaseSelect
                        v-model="rules.auto_number.field"
                        :label="t('projects.app_builder.auto_number.field_label')"
                        :placeholder="t('projects.app_builder.auto_number.field_placeholder')"
                        :options="fieldOptions(tableId, ['text'])"
                    />
                    <div>
                        <label
                            :for="`${id}-prefix`"
                            class="block text-sm font-medium leading-6 text-gray-900"
                        >
                            {{ t("projects.app_builder.auto_number.prefix_label") }}
                        </label>
                        <input
                            :id="`${id}-prefix`"
                            v-model="rules.auto_number.prefix"
                            type="text"
                            maxlength="50"
                            class="mt-2 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 sm:text-sm"
                        />
                    </div>
                    <BaseSelect
                        v-model="rules.auto_number.padding"
                        :label="t('projects.app_builder.auto_number.padding_label')"
                        :options="paddingOptions"
                    />
                </div>

                <div class="space-y-2">
                    <p class="font-medium text-gray-900">
                        {{ t("projects.table_rules.fetch_heading") }}
                    </p>
                    <div
                        v-for="(row, i) in rules.fetch_from"
                        :key="i"
                        class="flex items-center gap-x-2"
                    >
                        <BaseSelect
                            class="min-w-0 flex-1"
                            v-model="row.field"
                            hide-label
                            :label="t('projects.table_rules.fetch_field')"
                            :placeholder="t('projects.table_rules.fetch_field')"
                            :options="fieldOptions(tableId)"
                        />
                        <BaseSelect
                            class="min-w-0 flex-1"
                            v-model="row.link_field"
                            hide-label
                            :label="t('projects.table_rules.fetch_link')"
                            :placeholder="t('projects.table_rules.fetch_link')"
                            :options="linkFieldOptions"
                        />
                        <BaseSelect
                            class="min-w-0 flex-1"
                            v-model="row.col"
                            hide-label
                            :label="t('projects.table_rules.fetch_col')"
                            :placeholder="t('projects.table_rules.fetch_col')"
                            :options="fieldOptions(linkTarget(row.link_field))"
                        />
                        <button
                            type="button"
                            class="text-xs text-gray-500 hover:text-red-600"
                            @click="rules.fetch_from.splice(i, 1)"
                        >
                            {{ t("projects.table_rules.remove") }}
                        </button>
                    </div>
                    <button
                        type="button"
                        class="text-xs font-medium text-indigo-600"
                        @click="rules.fetch_from.push({ field: '', link_field: '', col: '' })"
                    >
                        {{ t("projects.table_rules.add") }}
                    </button>
                </div>

                <div v-if="view.lines_tables.length" class="space-y-2">
                    <p class="font-medium text-gray-900">
                        {{ t("projects.table_rules.totals_heading") }}
                    </p>
                    <div
                        v-for="(row, i) in rules.totals"
                        :key="i"
                        class="flex items-center gap-x-2"
                    >
                        <BaseSelect
                            class="min-w-0 flex-1"
                            v-model="row.target_field"
                            hide-label
                            :label="t('projects.table_rules.total_target')"
                            :placeholder="t('projects.table_rules.total_target')"
                            :options="
                                fieldOptions(tableId, ['number', 'decimal', 'calculations', 'text'])
                            "
                        />
                        <BaseSelect
                            class="min-w-0 flex-1"
                            v-model="row.op"
                            hide-label
                            :label="t('projects.app_builder.field.agg_op_label')"
                            :options="opOptions"
                        />
                        <BaseSelect
                            class="min-w-0 flex-1"
                            v-model="row.source_field"
                            hide-label
                            :label="t('projects.table_rules.total_source')"
                            :placeholder="t('projects.table_rules.total_source')"
                            :options="
                                fieldOptions(row.lines_table_id, [
                                    'number',
                                    'decimal',
                                    'calculations',
                                ])
                            "
                        />
                        <button
                            type="button"
                            class="text-xs text-gray-500 hover:text-red-600"
                            @click="rules.totals.splice(i, 1)"
                        >
                            {{ t("projects.table_rules.remove") }}
                        </button>
                    </div>
                    <button
                        type="button"
                        class="text-xs font-medium text-indigo-600"
                        @click="addTotal"
                    >
                        {{ t("projects.table_rules.add") }}
                    </button>
                </div>
            </section>
            <p v-else class="text-xs text-gray-500">{{ t("projects.table_rules.not_ruled") }}</p>
        </div>
        <BaseSpinner v-else />
    </FormDialog>
</template>

<script setup>
import { computed, reactive, ref, useId, watch } from "vue";
import { t } from "@/i18n/index.js";
import FormDialog from "@/components/FormDialog.vue";
import BaseButton from "@/components/BaseButton.vue";
import BaseCheckbox from "@/components/BaseCheckbox.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";
import SetFieldRuleEditor from "@/components/Projects/Dialogs/SetFieldRuleEditor.vue";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { expressionWithIds, expressionWithLabels } from "@/utils/projects/formulas";

// A table's lines mark and the totals, numbering, fetched values and set
// dates its rows keep whatever saves them.
const props = defineProps({
    open: { type: Boolean, default: false },
    workspaceId: { type: String, required: true },
    tableId: { type: String, required: true },
    tableName: { type: String, default: "" },
    previewRows: { type: Array, default: () => [] },
});

const emit = defineEmits(["close"]);

const id = useId();
const alerts = useAlertStore();

const view = ref(null);
const tables = ref([]);
const fields = reactive({});
const linkField = ref("");
const preview = ref(null);
const winners = reactive({});
const converted = ref("");
const checking = ref(false);
const converting = ref(false);
const saving = ref(false);
const numbered = ref(false);
const rules = reactive({
    auto_number: { field: "", prefix: "", padding: 4 },
    fetch_from: [],
    totals: [],
    set_fields: [],
});

const report = computed(() => preview.value || view.value?.rules.conversion || null);
const convertedOn = computed(() =>
    view.value?.rules.converted_at
        ? new Date(view.value.rules.converted_at * 1000).toLocaleString()
        : "",
);
const unplaced = computed(() =>
    [
        {
            text: "projects.table_rules.no_parent",
            count: report.value?.no_parent_count,
            items: report.value?.no_parent || [],
        },
        {
            text: "projects.table_rules.two_parents",
            count: report.value?.two_parents_count,
            items: report.value?.two_parents || [],
        },
    ].filter((list) => list.count),
);
const busy = computed(() => checking.value || converting.value || saving.value);
const marked = computed(() => !!view.value?.rules.lines_of_table_id);
const ruled = computed(() => marked.value || view.value?.lines_tables.length > 0);
const chosenLink = computed(() =>
    marked.value ? view.value.rules.lines_link_field : linkField.value,
);
const parentTableId = computed(() =>
    marked.value ? view.value.rules.lines_of_table_id : linkTarget(linkField.value),
);

const paddingOptions = [3, 4, 5, 6].map((n) => ({
    value: n,
    label: t.value("projects.app_builder.auto_number.digits", { n }),
}));
const opOptions = ["SUM", "AVERAGE", "MIN", "MAX"].map((op) => ({
    value: op,
    label: t.value(`projects.app_builder.field.agg_op_${op.toLowerCase()}`),
}));

const linkOptions = computed(() =>
    (view.value?.link_fields || []).map((f) => ({
        value: f.name,
        label: t.value("projects.table_rules.link_option", {
            table: tableLabel(f.target_table_id),
            field: f.display_name,
        }),
    })),
);
const linkFieldOptions = computed(() =>
    (view.value?.link_fields || []).map((f) => ({ value: f.name, label: f.display_name })),
);

function tableLabel(tableId) {
    const table = tables.value.find((tb) => tb.id === tableId);

    return table?.display_name?.String || table?.name || tableId;
}

function linkLabel(name) {
    return view.value?.link_fields.find((f) => f.name === name)?.display_name || name;
}

function linkTarget(name) {
    return view.value?.link_fields.find((f) => f.name === name)?.target_table_id || "";
}

function fieldOptions(tableId, types) {
    if (tableId && !fields[tableId]) loadFields(tableId);

    return (fields[tableId] || [])
        .filter((f) => !types || types.includes(f.field_type))
        .map((f) => ({ value: f.name, label: f.display_name || f.name }));
}

async function loadFields(tableId) {
    fields[tableId] = [];
    try {
        const res = await appService.getTableFieldsForApp(props.workspaceId, tableId);

        fields[tableId] = res.data || [];
    } catch (error) {
        alerts.showError(extractErrorMessage(error));
    }
}

function kindLabel(choice) {
    const kind = choice.kind.split(":")[0];

    return t.value(`projects.table_rules.rule_kind.${kind}`, {
        table: tableLabel(choice.table_id),
    });
}

function addTotal() {
    rules.totals.push({
        target_field: "",
        lines_table_id: view.value.lines_tables[0].table_id,
        source_field: "",
        op: "SUM",
    });
}

function choose(kind, sectionId) {
    winners[kind] = sectionId;
    check();
}

function showRules(saved) {
    const r = saved.rules.rules || {};

    numbered.value = !!r.auto_number?.field;
    rules.auto_number = { field: "", prefix: "", padding: 4, ...(r.auto_number || {}) };
    rules.fetch_from = (r.fetch_from || []).map((x) => ({ ...x }));
    rules.totals = (r.totals || []).map((x) => ({ ...x }));
    rules.set_fields = (r.set_fields || []).map((x) => ({
        field: x.field,
        source: expressionWithLabels(x.formula?.source || "", fields[props.tableId]),
    }));
}

async function load() {
    view.value = null;
    preview.value = null;
    converted.value = "";
    linkField.value = "";
    try {
        const [rulesRes, tablesRes] = await Promise.all([
            appService.getTableRules(props.workspaceId, props.tableId),
            appService.getAllTablesForUser(props.workspaceId),
            loadFields(props.tableId),
        ]);

        tables.value = tablesRes.data || [];
        view.value = rulesRes.data;
        showRules(view.value);
    } catch (error) {
        alerts.showError(extractErrorMessage(error));
        emit("close");
    }
}

function request() {
    return {
        lines_of_table_id: parentTableId.value,
        link_field: chosenLink.value,
        winners: { ...winners },
    };
}

async function check() {
    checking.value = true;
    converted.value = "";
    try {
        const res = await appService.previewLines(props.workspaceId, props.tableId, request());

        preview.value = res.data;
    } catch (error) {
        alerts.showError(extractErrorMessage(error));
    } finally {
        checking.value = false;
    }
}

async function convert() {
    converting.value = true;
    try {
        const res = await appService.convertLines(props.workspaceId, props.tableId, request());

        preview.value = null;
        await load();
        converted.value = t.value("projects.table_rules.converted", {
            placed: res.data.placed,
            ms: res.data.took_ms,
        });
    } catch (error) {
        alerts.showError(extractErrorMessage(error));
    } finally {
        converting.value = false;
    }
}

async function unmark() {
    try {
        const res = await appService.unmarkLines(props.workspaceId, props.tableId);

        view.value = res.data;
        preview.value = null;
    } catch (error) {
        alerts.showError(extractErrorMessage(error));
    }
}

async function saveRules() {
    saving.value = true;
    try {
        const res = await appService.saveTableRules(props.workspaceId, props.tableId, {
            auto_number: numbered.value ? rules.auto_number : null,
            fetch_from: rules.fetch_from.filter((r) => r.field && r.link_field && r.col),
            totals: rules.totals.filter((r) => r.target_field && r.source_field),
            set_fields: rules.set_fields
                .filter((r) => r.field && r.source.trim())
                .map((r) => ({
                    field: r.field,
                    formula: {
                        type: "expression",
                        source: expressionWithIds(r.source, fields[props.tableId]),
                    },
                })),
        });

        view.value = res.data;
        showRules(view.value);
        alerts.showSuccess(t.value("projects.table_rules.saved"));
    } catch (error) {
        alerts.showError(extractErrorMessage(error));
    } finally {
        saving.value = false;
    }
}

watch(
    () => props.open && props.tableId,
    (opened) => {
        if (opened) load();
    },
    { immediate: true },
);
</script>
