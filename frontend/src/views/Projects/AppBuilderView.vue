<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <AppBuilder
        v-if="route.params.appId"
        :key="`${route.params.id}/${route.params.appId}`"
        :workspace-id="route.params.id"
        :app-id="route.params.appId"
    />
    <AppList v-else :workspace-id="route.params.id" />
</template>

<script setup>
import { useRoute } from "vue-router";
import AppBuilder from "@/components/Projects/AppBuilder/AppBuilder.vue";
import AppList from "@/components/Projects/AppBuilder/AppList.vue";

const route = useRoute();
</script>
