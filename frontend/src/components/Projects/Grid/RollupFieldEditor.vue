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
                :model-value="sourceKey"
                :label="t('projects.grid_view.rollup_source')"
                :placeholder="t('projects.grid_view.rollup_source')"
                :options="sourceOptions"
                @update:model-value="pickSource"
            />
            <BaseSelect
                v-if="source && !source.lookup"
                v-model="rollup.op"
                :label="t('projects.grid_view.rollup_op')"
                :options="opOptions"
            />
            <BaseSelect
                v-if="source && rollup.op !== 'COUNT'"
                v-model="rollup.field"
                :label="t('projects.grid_view.rollup_field')"
                :placeholder="t('projects.grid_view.rollup_field')"
                :options="fieldOptions"
            />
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

const keyOf = (s) => `${s.table_id}|${s.link_field}|${s.lookup ? 1 : 0}`;
const sourceKey = computed(() => {
    const found = sources.value.find(
        (s) => s.table_id === rollup.value.table_id && s.link_field === rollup.value.link_field,
    );

    return found ? keyOf(found) : "";
});
const source = computed(() => sources.value.find((s) => keyOf(s) === sourceKey.value));
const sourceOptions = computed(() =>
    sources.value.map((s) => ({
        value: keyOf(s),
        label: t.value(
            s.lookup ? "projects.grid_view.rollup_lookup_of" : "projects.grid_view.rollup_rows_of",
            { table: s.table_name, link: s.link_display || s.link_field },
        ),
    })),
);
const opOptions = computed(() =>
    ["SUM", "AVERAGE", "MIN", "MAX", "COUNT", "COUNTA", "COUNT_DISTINCT", "JOIN"].map((op) => ({
        value: op,
        label: t.value(`projects.grid_view.rollup_op_${op.toLowerCase()}`),
    })),
);
const fieldOptions = computed(() =>
    (source.value?.fields || []).map((f) => ({ value: f.name, label: f.display_name || f.name })),
);

function pickSource(key) {
    const s = sources.value.find((x) => keyOf(x) === key);

    if (!s) return;

    rollup.value.table_id = s.table_id;
    rollup.value.link_field = s.link_field;
    rollup.value.field = "";
    rollup.value.op = s.lookup ? "LOOKUP" : rollup.value.op === "LOOKUP" ? "SUM" : rollup.value.op;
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
