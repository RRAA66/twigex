<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div v-if="loading" class="flex justify-center py-4">
        <BaseSpinner size="sm" :label="t('common.label.loading')" />
    </div>

    <div v-else-if="detail" class="space-y-5 whitespace-normal">
        <section v-for="sec in detail.sections" :key="sec.section_id" class="space-y-2">
            <h3 class="flex items-center gap-x-2 text-sm font-semibold text-gray-900">
                {{ sec.section_name }}
                <span
                    class="rounded-full px-2 py-0.5 text-xs font-medium"
                    :class="BADGE_CLASSES[sectionType(sec)]"
                >
                    {{ t(`projects.app_builder.section_type.${sectionType(sec)}`) }}
                </span>
            </h3>

            <dl
                v-if="sec.section_type === 'form' && sec.tasks?.length"
                class="grid grid-cols-1 gap-x-6 gap-y-3 sm:grid-cols-2 lg:grid-cols-3"
            >
                <div
                    v-for="h in shownHeaders(sec).filter((h) => !isTotal(sec, h))"
                    :key="h.header_name"
                    class="min-w-0"
                >
                    <dt class="text-xs font-medium text-gray-500">
                        {{ appFieldLabel(h, t) }}
                    </dt>
                    <dd class="mt-0.5 text-sm">
                        <AppSubmissionValue
                            :header="h"
                            :value="sec.tasks[0][h.header_name]"
                            @open-linked="(item, tableId) => emit('openLinked', item, tableId)"
                            @open-file="(file, files) => emit('openFile', file, files)"
                        />
                    </dd>
                </div>
            </dl>

            <div
                v-else-if="sec.tasks?.length"
                class="overflow-x-auto rounded-lg bg-white ring-1 ring-gray-200"
            >
                <table class="min-w-full divide-y divide-gray-200 text-sm">
                    <thead class="bg-gray-50">
                        <tr>
                            <th
                                v-for="h in shownHeaders(sec)"
                                :key="h.header_name"
                                scope="col"
                                :class="[
                                    alignOf(h),
                                    'whitespace-nowrap px-3 py-2 text-xs font-semibold text-gray-900',
                                ]"
                            >
                                {{ appFieldLabel(h, t) }}
                            </th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-gray-200">
                        <tr v-for="(task, index) in sec.tasks" :key="task.id || index">
                            <td
                                v-for="h in shownHeaders(sec)"
                                :key="h.header_name"
                                :class="[alignOf(h), 'whitespace-nowrap px-3 py-2']"
                            >
                                <AppSubmissionValue
                                    :header="h"
                                    :value="task[h.header_name]"
                                    @open-linked="
                                        (item, tableId) => emit('openLinked', item, tableId)
                                    "
                                    @open-file="(file, files) => emit('openFile', file, files)"
                                />
                            </td>
                        </tr>
                    </tbody>
                    <tfoot v-if="columnTotals(sec)" class="bg-gray-50">
                        <tr>
                            <td
                                v-for="h in shownHeaders(sec)"
                                :key="h.header_name"
                                :class="[
                                    alignOf(h),
                                    'whitespace-nowrap px-3 py-2 font-semibold tabular-nums text-gray-900',
                                ]"
                            >
                                {{ totalText(columnTotals(sec)[h.header_name]) }}
                            </td>
                        </tr>
                    </tfoot>
                </table>
            </div>

            <p v-else-if="sec.section_type !== 'form'" class="text-sm text-gray-500">
                {{ t("projects.app_builder.list_empty") }}
            </p>

            <AppTotals
                v-if="totals.below[sec.section_id]?.length"
                class="ml-auto max-w-xs"
                :items="totals.below[sec.section_id]"
                summary
            />
        </section>
    </div>
</template>

<script setup>
import { t } from "@/i18n/index.js";
import { appFieldLabel, totalText, withCalcDecimals } from "@/utils/projects/appSectionSync";
import BaseSpinner from "@/components/BaseSpinner.vue";
import AppSubmissionValue from "@/components/Projects/AppBuilder/AppSubmissionValue.vue";
import AppTotals from "@/components/Projects/AppBuilder/AppTotals.vue";

const NUMBER_TYPES = ["decimal", "number", "calculations"];

const BADGE_CLASSES = {
    form: "bg-gray-100 text-gray-600",
    repeating: "bg-amber-50 text-amber-700",
    list: "bg-indigo-50 text-indigo-700",
};

const props = defineProps({
    detail: { type: Object, default: null },
    loading: { type: Boolean, default: false },
    // The app's totals: shown once, below the rows they add up.
    totals: { type: Object, default: () => ({ targets: new Set(), below: {}, summed: {} }) },
    // A repeating section's column sums, by header name, or null.
    columnTotals: { type: Function, required: true },
});

const emit = defineEmits(["openLinked", "openFile"]);

function sectionType(sec) {
    return ["list", "repeating"].includes(sec.section_type) ? sec.section_type : "form";
}

function isTotal(sec, h) {
    return props.totals.targets.has(`${sec.section_id}:${h.header_name}`);
}

function shownHeaders(sec) {
    return withCalcDecimals(sec.headers || []).filter((h) => h.visible);
}

function alignOf(h) {
    return NUMBER_TYPES.includes(h.field_type) ? "text-right" : "text-left";
}
</script>
