<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <button
        type="button"
        class="flex w-full items-center justify-center gap-x-1.5 rounded-md border border-dashed px-3 py-1.5 text-sm font-medium hover:bg-gray-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
        :style="{ color: accentColor, borderColor: accentColor }"
    >
        <PlusIcon class="h-4 w-4" aria-hidden="true" />
        {{ t("projects.app_builder.add_row") }}
    </button>
</template>

<script setup>
import { PlusIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";

defineProps({
    accentColor: { type: String, required: true },
});
</script>
