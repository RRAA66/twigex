<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <section class="space-y-4 py-6 first:pt-0 last:pb-0" :aria-labelledby="headingId">
        <div class="flex items-center gap-x-2">
            <h2 :id="headingId" class="text-base font-semibold text-gray-900">
                {{ section.name }}
            </h2>
            <span
                class="rounded-full px-2 py-0.5 text-xs font-medium"
                :class="BADGE_CLASSES[section.section_type] || BADGE_CLASSES.list"
            >
                {{ t(`projects.app_builder.section_type.${section.section_type}`) }}
            </span>
        </div>

        <AppSectionFields
            v-if="rows[0]"
            :section="section"
            :row="rows[0]"
            :errors="errors"
            :input-props="inputProps"
            :auto-number="autoNumber"
            @update="(field, value) => forwardUpdate(0, field, value)"
        />
    </section>
</template>

<script setup>
import { useId } from "vue";
import { t } from "@/i18n/index.js";
import AppSectionFields from "@/components/Projects/AppBuilder/AppSectionFields.vue";

const BADGE_CLASSES = {
    form: "bg-indigo-50 text-indigo-700",
    repeating: "bg-amber-50 text-amber-700",
    list: "bg-gray-100 text-gray-600",
};

defineProps({
    section: { type: Object, required: true },
    rows: { type: Array, default: () => [] },
    errors: { type: Object, default: () => ({}) },
    inputProps: { type: Object, default: () => ({}) },
    autoNumber: { type: Object, default: null },
});

const emit = defineEmits(["update"]);

const headingId = useId();

function forwardUpdate(rowIdx, field, value) {
    emit("update", rowIdx, field, value);
}
</script>
