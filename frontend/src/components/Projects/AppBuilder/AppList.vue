<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="flex h-full w-full flex-col overflow-hidden bg-white">
        <div class="flex shrink-0 items-center gap-x-4 border-b border-gray-200 px-4 py-2">
            <h1 class="min-w-0 flex-1 truncate text-sm font-semibold text-gray-900">
                {{ t("projects.app_builder.title") }}
            </h1>
            <BaseButton
                v-if="canCreate"
                size="small"
                :prepend-icon="PlusIcon"
                @click="createApp(workspaceId)"
            >
                {{ t("projects.app_builder.new_app") }}
            </BaseButton>
        </div>

        <div class="min-h-0 flex-1 overflow-y-auto bg-gray-50 p-6">
            <div v-if="loading && !apps.length" class="flex justify-center py-20">
                <BaseSpinner size="lg" class="text-indigo-600" :label="t('common.label.loading')" />
            </div>

            <div v-else-if="forbidden" class="flex flex-col items-center gap-y-2 py-20 text-center">
                <LockClosedIcon class="h-8 w-8 text-gray-400" aria-hidden="true" />
                <p class="text-sm text-gray-500">
                    {{ t("projects.app_builder.list_no_access") }}
                </p>
            </div>

            <ul
                v-else-if="apps.length"
                class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3"
            >
                <li
                    v-for="app in apps"
                    :key="app.id"
                    class="relative flex items-start gap-x-3 rounded-lg border border-gray-200 bg-white p-4 shadow-sm hover:border-indigo-300"
                >
                    <RectangleGroupIcon
                        class="h-5 w-5 shrink-0 text-indigo-500"
                        aria-hidden="true"
                    />
                    <div class="min-w-0 flex-1">
                        <RouterLink
                            :to="{
                                name: 'app-builder',
                                params: { id: workspaceId, appId: app.id },
                            }"
                            class="block truncate text-sm font-semibold text-gray-900 focus:outline-none"
                        >
                            <span class="absolute inset-0 rounded-lg" aria-hidden="true" />
                            {{ app.name }}
                        </RouterLink>
                        <p v-if="app.description" class="mt-1 line-clamp-2 text-xs text-gray-500">
                            {{ app.description }}
                        </p>
                    </div>
                    <button
                        v-if="canDelete"
                        type="button"
                        class="relative rounded p-0.5 text-gray-400 hover:text-red-600"
                        :aria-label="t('projects.app_builder.delete_app', { name: app.name })"
                        @click="appToDelete = app"
                    >
                        <XMarkIcon class="h-4 w-4" aria-hidden="true" />
                    </button>
                </li>
            </ul>

            <div v-else class="flex flex-col items-center gap-y-2 py-20 text-center">
                <RectangleGroupIcon class="h-8 w-8 text-gray-400" aria-hidden="true" />
                <p class="text-sm font-medium text-gray-900">
                    {{ t("projects.app_builder.empty_title") }}
                </p>
                <p class="max-w-sm text-sm text-gray-500">
                    {{ t("projects.app_builder.description") }}
                </p>
                <BaseButton
                    v-if="canCreate"
                    class="mt-2"
                    size="small"
                    :prepend-icon="PlusIcon"
                    @click="createApp(workspaceId)"
                >
                    {{ t("projects.app_builder.new_app") }}
                </BaseButton>
            </div>
        </div>

        <ConfirmDialog
            :open="!!appToDelete"
            :title="t('projects.app_builder.delete_app_title')"
            :message="t('projects.app_builder.delete_app_message', { name: appToDelete?.name })"
            :confirm-label="t('common.button.delete')"
            @confirm="confirmDelete"
            @close="appToDelete = null"
        />
    </div>
</template>

<script setup>
import { computed, ref, toRef } from "vue";
import { LockClosedIcon, RectangleGroupIcon, XMarkIcon } from "@heroicons/vue/24/outline";
import { PlusIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import { useAppList } from "@/composables/projects/useAppList";
import { useCreateApp } from "@/composables/projects/useCreateApp";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import BaseButton from "@/components/BaseButton.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";

const props = defineProps({
    workspaceId: {
        type: String,
        required: true,
    },
});

const rolesStore = useWorkspaceRolesStore();
const { apps, loading, forbidden, deleteApp } = useAppList(toRef(props, "workspaceId"));
const { createApp } = useCreateApp();

const appToDelete = ref(null);

const canCreate = computed(() => rolesStore.hasPermission("create_app"));

const canDelete = computed(() => rolesStore.hasPermission("delete_app"));

function confirmDelete() {
    const { id } = appToDelete.value;

    appToDelete.value = null;
    deleteApp(id);
}
</script>
