<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="mt-3 space-y-3">
        <p class="text-xs text-gray-500">{{ t("projects.grid_view.rollup_intro") }}</p>
        <p v-if="loaded && !sources.length" class="text-xs text-gray-500">
            {{ t("projects.grid_view.rollup_no_links") }}
        </p>
        <template v-else>
            <BaseSelect
                :model-value="entryKey"
                :label="t('projects.grid_view.rollup_source')"
                :placeholder="t('projects.grid_view.rollup_source')"
                :options="entryOptions"
                @update:model-value="pickEntry"
            />
            <BaseSelect
                v-if="entry"
                :model-value="rollup.op"
                :label="t('projects.grid_view.rollup_op')"
                :options="opOptions"
                @update:model-value="pickOp"
            />
            <BaseSelect
                v-if="entry && rollup.op !== 'COUNT'"
                v-model="rollup.field"
                :label="t('projects.grid_view.rollup_field')"
                :placeholder="t('projects.grid_view.rollup_field')"
                :options="fieldOptions"
            />
            <p v-if="entry && rollup.op !== 'COUNT'" class="text-xs text-gray-500">
                {{ t("projects.grid_view.rollup_field_hint") }}
            </p>
        </template>
    </div>
</template>

<script setup>
import { computed, onMounted, ref } from "vue";
import { useRoute } from "vue-router";
import { t } from "@/i18n/index.js";
import BaseSelect from "@/components/BaseSelect.vue";
import appService from "@/services/appService";

// editor is what useFormulaEditor returns; the rollup it holds names a table
// that links to this one (or that this one links to), and what to take from it.
const props = defineProps({
    editor: { type: Object, required: true },
    tableId: { type: String, default: "" },
});

const { rollup } = props.editor;
const route = useRoute();
const sources = ref([]);
const loaded = ref(false);

const ROW_OPS = ["SUM", "AVERAGE", "MIN", "MAX", "COUNT", "COUNTA", "COUNT_DISTINCT", "JOIN"];

const entries = computed(() => {
    const byKey = new Map();

    for (const s of sources.value) {
        const entry = byKey.get(s.pair_key) || { key: s.pair_key, source: s };

        entry[s.lookup ? "lookup" : "rows"] = s;
        byKey.set(s.pair_key, entry);
    }

    return [...byKey.values()];
});
const entryKey = computed(() => {
    const found = entries.value.find((e) =>
        [e.lookup, e.rows].some(
            (s) =>
                s?.table_id === rollup.value.table_id && s?.link_field === rollup.value.link_field,
        ),
    );

    return found ? found.key : "";
});
const entry = computed(() => entries.value.find((e) => e.key === entryKey.value));
const entryOptions = computed(() =>
    entries.value.map((e) => {
        const sameTable = entries.value.filter((o) => o.source.table_id === e.source.table_id);
        const via = e.lookup || e.rows;

        return {
            value: e.key,
            label:
                sameTable.length > 1
                    ? t.value("projects.grid_view.rollup_table_via", {
                          table: via.table_name,
                          link: via.link_display || via.link_field,
                      })
                    : via.table_name,
        };
    }),
);
const opOptions = computed(() => {
    const ops = [...(entry.value?.lookup ? ["LOOKUP"] : []), ...(entry.value?.rows ? ROW_OPS : [])];

    return ops.map((op) => ({
        value: op,
        label: t.value(`projects.grid_view.rollup_op_${op.toLowerCase()}`),
    }));
});
const fieldOptions = computed(() =>
    (entry.value?.source.fields || []).map((f) => ({
        value: f.name,
        label: f.display_name || f.name,
    })),
);

function apply(e, op) {
    const side = op === "LOOKUP" ? e.lookup : e.rows;

    rollup.value.table_id = side.table_id;
    rollup.value.link_field = side.link_field;
    rollup.value.op = op;
}

function pickOp(op) {
    apply(entry.value, op);
}

function pickEntry(key) {
    const e = entries.value.find((x) => x.key === key);

    if (!e) return;

    const supported = rollup.value.op === "LOOKUP" ? e.lookup : e.rows;
    const keep = entry.value && supported;

    rollup.value.field = "";
    apply(e, keep ? rollup.value.op : e.lookup ? "LOOKUP" : "SUM");
}

onMounted(async () => {
    try {
        const response = await appService.getRollupSources(route.params.id, props.tableId);

        sources.value = response.data || [];
    } catch {
        sources.value = [];
    }

    loaded.value = true;
});
</script>
