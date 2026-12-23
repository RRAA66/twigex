<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <span
        :class="[
            colors[state] || 'bg-gray-100 text-gray-700',
            'inline-flex rounded-md px-2 py-0.5 text-xs font-medium',
        ]"
    >
        {{ t(`projects.automations.status_${state}`) }}
    </span>
</template>

<script setup>
import { t } from "@/i18n/index.js";

defineProps({
    state: { type: String, required: true },
});

const colors = {
    on: "bg-green-100 text-green-700",
    done: "bg-green-100 text-green-700",
    paused: "bg-yellow-100 text-yellow-800",
    skipped: "bg-yellow-100 text-yellow-800",
    failed: "bg-red-100 text-red-700",
    queued: "bg-blue-100 text-blue-700",
    running: "bg-blue-100 text-blue-700",
    test: "bg-purple-100 text-purple-700",
};
</script>
