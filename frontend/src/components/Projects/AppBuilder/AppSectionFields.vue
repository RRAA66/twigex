<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="grid grid-cols-2 gap-4">
        <AppSectionFieldInput
            v-for="field in shownFields"
            :key="field.header_name"
            v-bind="inputProps"
            :field="field"
            :auto-number-text="autoNumberText(autoNumber, field, compactAutoNumber)"
            :error="errors[`${section.id}.${rowIdx}.${field.header_name}`]"
            :model-value="row[field.header_name]"
            @update:model-value="emit('update', field, $event)"
        />
    </div>
</template>

<script setup>
import { computed } from "vue";
import { aggregationTargets, autoNumberText, rowFields } from "@/utils/projects/appSectionSync";
import AppSectionFieldInput from "@/components/Projects/AppBuilder/AppSectionFieldInput.vue";

const props = defineProps({
    section: { type: Object, required: true },
    row: { type: Object, required: true },
    rowIdx: { type: Number, default: 0 },
    // Narrows the fields drawn, as a table's line below its row does.
    only: { type: Function, default: null },
    errors: { type: Object, default: () => ({}) },
    inputProps: { type: Object, default: () => ({}) },
    autoNumber: { type: Object, default: null },
    compactAutoNumber: { type: Boolean, default: false },
});

const emit = defineEmits(["update"]);

// A form's totals show once, below the rows they add up.
const totals = computed(() => aggregationTargets(props.section));

const shownFields = computed(() => {
    const fields = rowFields(props.section, props.row).filter(
        (f) => !totals.value.has(f.header_name),
    );

    return props.only ? fields.filter(props.only) : fields;
});
</script>
