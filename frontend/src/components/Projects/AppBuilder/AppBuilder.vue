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
                {{
                    submissionsOnly
                        ? t("projects.app_builder.tab_submissions")
                        : currentApp.name || t("projects.app_builder.untitled")
                }}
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
                v-if="currentApp.public_token && !submissionsOnly"
                size="small"
                variant="secondary"
                :prepend-icon="LinkIcon"
                @click="shareOpen = true"
            >
                {{ t("projects.app_builder.share.title") }}
            </BaseButton>
            <BaseButton
                v-if="canUpdate && !submissionsOnly"
                size="small"
                :is-loading="savePending"
                @click="save"
            >
                {{ t("common.button.save") }}
            </BaseButton>
        </div>

        <p
            v-if="!canUpdate && !submissionsOnly"
            role="status"
            class="shrink-0 border-b border-gray-200 bg-gray-50 px-4 py-2 text-sm text-gray-600"
        >
            {{ t("projects.app_builder.read_only") }}
        </p>

        <!-- Disabled, the fieldset turns every input under it read-only. -->
        <fieldset
            v-if="activeTab === 'build' || activeTab === 'settings'"
            :disabled="!canUpdate"
            :class="[
                'flex min-h-0 min-w-0 flex-1 flex-col',
                !canUpdate &&
                    '[&_.app-field-drag-handle]:hidden [&_.app-section-drag-handle]:hidden',
            ]"
        >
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
                @update-section="updateSection"
                @update-field="updateField"
                @change-type="changeSectionType"
                @move="moveSection"
                @remove="removeSection"
                @apply-view="applyView"
            />
            <AppBuilderSettings
                v-else
                :app="currentApp"
                :workspace-id="workspaceId"
                @update="updateApp"
                @set-image="setImage"
            />
        </fieldset>
        <AppBuilderPreview
            v-if="previewOpened"
            v-show="activeTab === 'preview'"
            :app="currentApp"
            :workspace-id="workspaceId"
            :members="previewMembers"
            :tables="availableTables"
            :saved-section-ids="savedSectionIds"
            @update-field="updateField"
        />
        <AppBuilderSubmissions v-if="activeTab === 'submissions'" :submissions="submissions" />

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

        <ConfirmDialog
            :open="!!answerLeave"
            :title="t('projects.app_builder.unsaved_title')"
            :message="t('projects.app_builder.unsaved_message')"
            :confirm-label="t('projects.app_builder.unsaved_leave')"
            @confirm="answerLeave(true)"
            @close="answerLeave(false)"
        />
    </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, toRef, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from "vue-router";
import {
    ArrowLeftIcon,
    DocumentMagnifyingGlassIcon,
    LockClosedIcon,
} from "@heroicons/vue/24/outline";
import { LinkIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import { NEW_APP_ID, useAppBuilder } from "@/composables/projects/useAppBuilder";
import { useAppSubmissionsTab } from "@/composables/projects/useAppSubmissionsTab";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import BaseButton from "@/components/BaseButton.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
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

const route = useRoute();
const router = useRouter();
const rolesStore = useWorkspaceRolesStore();

const workspaceId = toRef(props, "workspaceId");
const appId = toRef(props, "appId");

const {
    currentApp,
    status,
    savePending,
    isDirty,
    savedSectionIds,
    fieldExpandRequest,
    nameFillErrors,
    availableTables,
    loadingTables,
    previewMembers,
    typeChangeConfirm,
    load,
    updateApp,
    setImage,
    saveApp,
    addSection,
    updateSection,
    updateField,
    removeSection,
    changeSectionType,
    confirmTypeChange,
    cancelTypeChange,
    applyView,
    moveSection,
    reorderSections,
} = useAppBuilder(workspaceId, appId);

// Kept here rather than in the tabs so the opened submission, like the rows
// typed into the preview, survives switching tabs.
const submissions = reactive(
    useAppSubmissionsTab(
        workspaceId,
        computed(() => (appId.value === NEW_APP_ID ? "" : appId.value)),
        currentApp,
    ),
);

const allTabs = ["build", "preview", "submissions", "settings"];

const submissionsOnly = computed(() => status.value === "submissions_only");
const tabs = computed(() => (submissionsOnly.value ? ["submissions"] : allTabs));

const activeTab = ref(allTabs.includes(route.query.tab) ? route.query.tab : "build");
const shareOpen = ref(false);
const previewOpened = ref(false);
const answerLeave = ref(null);

const canUpdate = computed(() => rolesStore.hasPermission("update_app"));

// A new app moves to its own address once the first save has created it.
async function save() {
    await saveApp();

    if (appId.value === NEW_APP_ID && currentApp.value.id) {
        router.replace({
            name: "app-builder",
            params: { id: workspaceId.value, appId: currentApp.value.id },
        });
    }
}

function confirmLeave() {
    if (!isDirty.value) return true;

    return new Promise((resolve) => {
        answerLeave.value = (leave) => {
            answerLeave.value = null;
            resolve(leave);
        };
    });
}

function warnBeforeUnload(event) {
    if (!isDirty.value) return;
    event.preventDefault();
    event.returnValue = "";
}

watch(submissionsOnly, (only) => {
    if (only) activeTab.value = "submissions";
});

watch(activeTab, (tab) => {
    if (tab === "preview") previewOpened.value = true;
});

onBeforeRouteLeave(confirmLeave);

onBeforeRouteUpdate((to, from) =>
    to.params.id === from.params.id && to.params.appId === from.params.appId
        ? true
        : confirmLeave(),
);

onMounted(() => window.addEventListener("beforeunload", warnBeforeUnload));

onBeforeUnmount(() => window.removeEventListener("beforeunload", warnBeforeUnload));
</script>
