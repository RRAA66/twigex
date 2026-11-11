<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div v-if="status === 'loading'" class="flex h-full w-full items-center justify-center">
        <BaseSpinner size="lg" class="text-indigo-600" :label="t('common.label.loading')" />
    </div>

    <div
        v-else-if="status === 'forbidden' || status === 'not_found'"
        class="flex h-full w-full flex-col items-center justify-center gap-y-2 p-6 text-center"
    >
        <LockClosedIcon
            v-if="status === 'forbidden'"
            class="h-8 w-8 text-gray-400"
            aria-hidden="true"
        />
        <DocumentMagnifyingGlassIcon v-else class="h-8 w-8 text-gray-400" aria-hidden="true" />
        <p class="text-sm text-gray-500">
            {{
                status === "forbidden"
                    ? t("projects.app_builder.no_access")
                    : t("projects.app_builder.public.not_found")
            }}
        </p>
    </div>

    <div
        v-else-if="status === 'failed'"
        class="flex h-full w-full flex-col items-center justify-center gap-y-3 p-6 text-center"
    >
        <p class="text-sm text-gray-500">{{ t("common.error.something_went_wrong") }}</p>
        <BaseButton size="small" variant="secondary" @click="load">
            {{ t("common.button.try_again") }}
        </BaseButton>
    </div>

    <div v-else class="flex h-full w-full flex-col overflow-hidden bg-white">
        <div class="flex shrink-0 items-center gap-x-4 border-b border-gray-200 px-4 py-2">
            <RouterLink
                :to="{ name: 'app-builder', params: { id: workspaceId } }"
                class="rounded p-0.5 text-gray-400 hover:text-gray-600"
                :aria-label="t('projects.app_builder.back_to_list')"
            >
                <ArrowLeftIcon class="h-4 w-4" aria-hidden="true" />
            </RouterLink>
            <span class="min-w-0 flex-1 truncate text-sm font-semibold text-gray-900">
                {{ currentApp.name || t("projects.app_builder.untitled") }}
            </span>
            <nav class="flex gap-x-1" :aria-label="t('projects.app_builder.tabs')">
                <button
                    v-for="tab in tabs"
                    :key="tab"
                    type="button"
                    :aria-current="activeTab === tab ? 'page' : undefined"
                    :class="[
                        activeTab === tab
                            ? 'bg-indigo-50 text-indigo-700'
                            : 'text-gray-500 hover:text-gray-700',
                        'rounded-md px-3 py-1.5 text-sm font-medium',
                    ]"
                    @click="activeTab = tab"
                >
                    {{ t(`projects.app_builder.tab_${tab}`) }}
                </button>
            </nav>
            <BaseButton
                v-if="currentApp.public_token"
                size="small"
                variant="secondary"
                :prepend-icon="LinkIcon"
                @click="shareOpen = true"
            >
                {{ t("projects.app_builder.share.title") }}
            </BaseButton>
            <BaseButton v-if="canUpdate" size="small" :is-loading="savePending" @click="saveApp">
                {{ t("common.button.save") }}
            </BaseButton>
        </div>

        <AppBuilderBuild
            v-if="activeTab === 'build'"
            :app="currentApp"
            :workspace-id="workspaceId"
            :tables="availableTables"
            :loading-tables="loadingTables"
            :field-expand-request="fieldExpandRequest"
            :name-fill-errors="nameFillErrors"
            @add-section="addSection"
            @reorder="reorderSections"
            @remove="removeSection"
            @type-change="changeSectionType"
            @perm-change="changeSectionPermLevel"
            @toggle-field="toggleField"
            @update-field="updateField"
            @move="moveSection"
            @apply-view="applyView"
            @name-fill-change="onNameFillChange"
            @agg-rule-change="onAggRuleChange"
            @fetch-from-change="onFetchFromChange"
            @auto-number-change="onAutoNumberChange"
            @display-mode-change="onDisplayModeChange"
            @table-column-change="onTableColumnChange"
            @name-fill-error-clear="delete nameFillErrors[$event]"
        />
        <AppBuilderPreview
            v-else-if="activeTab === 'preview'"
            :app="currentApp"
            :sections="visibleSections"
            :preview="preview"
            :workspace-id="workspaceId"
            :members="previewMembers"
            :tables="availableTables"
        />
        <AppBuilderSubmissions v-else-if="activeTab === 'submissions'" :submissions="submissions" />
        <AppBuilderSettings v-else :app="currentApp" @update="updateApp" />

        <AppShareDialog
            v-if="currentApp.public_token"
            :open="shareOpen"
            :token="currentApp.public_token"
            @close="shareOpen = false"
        />

        <FormDialog
            :open="typeChangeConfirm.show"
            :title="t('projects.app_builder.section_type_change_title')"
            :confirm-label="t('projects.app_builder.section_type_change_confirm')"
            destructive
            @confirm="confirmTypeChange"
            @close="cancelTypeChange"
        >
            <p class="text-sm text-gray-500">
                {{ t("projects.app_builder.section_type_change_message") }}
            </p>
        </FormDialog>
    </div>
</template>

<script setup>
import { computed, reactive, ref, toRef } from "vue";
import {
    ArrowLeftIcon,
    DocumentMagnifyingGlassIcon,
    LockClosedIcon,
} from "@heroicons/vue/24/outline";
import { LinkIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import { useAppBuilder } from "@/composables/projects/useAppBuilder";
import { useAppPreview } from "@/composables/projects/useAppPreview";
import { useAppSubmissionsTab } from "@/composables/projects/useAppSubmissionsTab";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import BaseButton from "@/components/BaseButton.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";
import FormDialog from "@/components/FormDialog.vue";
import AppBuilderBuild from "@/components/Projects/AppBuilder/AppBuilderBuild.vue";
import AppBuilderPreview from "@/components/Projects/AppBuilder/AppBuilderPreview.vue";
import AppBuilderSettings from "@/components/Projects/AppBuilder/AppBuilderSettings.vue";
import AppBuilderSubmissions from "@/components/Projects/AppBuilder/AppBuilderSubmissions.vue";
import AppShareDialog from "@/components/Projects/AppBuilder/AppShareDialog.vue";

const props = defineProps({
    workspaceId: {
        type: String,
        required: true,
    },
    appId: {
        type: String,
        required: true,
    },
});

const rolesStore = useWorkspaceRolesStore();

const workspaceId = toRef(props, "workspaceId");
const appId = toRef(props, "appId");
const sessionsCount = computed(() => submissions.sessions.length);

const {
    currentApp,
    status,
    savePending,
    fieldExpandRequest,
    nameFillErrors,
    availableTables,
    loadingTables,
    previewMembers,
    typeChangeConfirm,
    visibleSections,
    load,
    updateApp,
    saveApp,
    addSection,
    onAutoNumberChange,
    onDisplayModeChange,
    onTableColumnChange,
    onNameFillChange,
    onAggRuleChange,
    onFetchFromChange,
    removeSection,
    changeSectionType,
    confirmTypeChange,
    cancelTypeChange,
    changeSectionPermLevel,
    toggleField,
    updateField,
    applyView,
    moveSection,
    reorderSections,
} = useAppBuilder(workspaceId, appId, sessionsCount);

// Kept here rather than in the tabs so typed preview rows and the opened
// submission survive switching tabs.
const preview = reactive(useAppPreview(visibleSections, currentApp));
const submissions = reactive(useAppSubmissionsTab(workspaceId, appId, currentApp));

const tabs = ["build", "preview", "submissions", "settings"];

const activeTab = ref("build");
const shareOpen = ref(false);

const canUpdate = computed(() => rolesStore.hasPermission("update_app"));
</script>
