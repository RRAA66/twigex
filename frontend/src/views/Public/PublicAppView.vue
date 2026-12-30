<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="h-screen overflow-y-auto bg-gray-100 px-4 py-12">
        <div class="mx-auto max-w-4xl">
            <AppFill :token="route.params.token" live />
        </div>
    </div>
</template>

<script setup>
import { useRoute } from "vue-router";
import { usePublicPageLanguage } from "@/composables/usePublicPageLanguage";
import AppFill from "@/components/Projects/AppBuilder/AppFill.vue";

const route = useRoute();

usePublicPageLanguage();
</script>
