<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div>
        <div class="grid grid-cols-2 items-end gap-3">
            <BaseSelect
                :class="source ? '' : 'col-span-2'"
                :model-value="source"
                :label="t('projects.app_builder.field.agg_label')"
                :options="options"
                @update:model-value="chooseSource"
            />
            <BaseSelect
                v-if="source"
                :model-value="rule?.op || 'SUM'"
                :label="t('projects.app_builder.field.agg_op_label')"
                :options="opOptions"
                @update:model-value="chooseOp"
            />
        </div>
        <p class="mt-1 text-xs text-gray-500">{{ t("projects.app_builder.field.agg_hint") }}</p>
    </div>
</template>

<script setup>
import { computed } from "vue";
import { t } from "@/i18n/index.js";
import BaseSelect from "@/components/BaseSelect.vue";

const props = defineProps({
    field: {
        type: Object,
        required: true,
    },
    rules: {
        type: Array,
        default: () => [],
    },
    options: {
        type: Array,
        default: () => [],
    },
});

const emit = defineEmits(["update"]);

const rule = computed(() => props.rules.find((r) => r.target_field === props.field.name));

const source = computed(() =>
    rule.value ? `${rule.value.source_section_id}::${rule.value.source_field}` : "",
);

const opOptions = computed(() =>
    ["SUM", "AVERAGE", "MIN", "MAX"].map((op) => ({
        value: op,
        label: t.value(`projects.app_builder.field.agg_op_${op.toLowerCase()}`),
    })),
);

function rulesWith(next) {
    const others = props.rules.filter((r) => r.target_field !== props.field.name);

    return next ? [...others, { target_field: props.field.name, ...next }] : others;
}

function chooseSource(value) {
    if (!value) {
        emit("update", rulesWith(null));

        return;
    }

    const [sourceSectionId, sourceField] = value.split("::");

    emit(
        "update",
        rulesWith({
            source_section_id: sourceSectionId,
            source_field: sourceField,
            op: rule.value?.op || "SUM",
        }),
    );
}

function chooseOp(op) {
    emit(
        "update",
        rulesWith({
            source_section_id: rule.value.source_section_id,
            source_field: rule.value.source_field,
            op,
        }),
    );
}
</script>
