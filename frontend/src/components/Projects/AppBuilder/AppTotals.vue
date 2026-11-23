<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <dl
        v-if="summary"
        class="space-y-1.5 rounded-lg bg-gray-50 px-4 py-3 text-sm ring-1 ring-inset ring-gray-200"
    >
        <div
            v-for="(item, index) in items"
            :key="item.label"
            :class="[
                'flex items-center justify-between gap-x-4',
                index === items.length - 1 && items.length > 1
                    ? 'border-t border-gray-200 pt-1.5 text-base'
                    : '',
            ]"
        >
            <dt class="font-medium text-gray-500">{{ item.label }}</dt>
            <dd class="font-bold tabular-nums text-gray-900">{{ totalText(item.value) }}</dd>
        </div>
    </dl>
    <dl v-else class="flex flex-col items-end gap-y-1 border-t border-gray-200 py-2 text-sm">
        <div v-for="item in items" :key="item.label" class="flex items-center gap-x-4">
            <dt class="font-medium text-gray-500">{{ item.label }}</dt>
            <dd class="min-w-20 text-right font-semibold tabular-nums text-gray-900">
                {{ totalText(item.value) }}
            </dd>
        </div>
    </dl>
</template>

<script setup>
import { totalText } from "@/utils/projects/appSectionSync";

defineProps({
    items: { type: Array, required: true },
    // The app's grand totals, with the last line as the total of totals.
    summary: { type: Boolean, default: false },
});
</script>
