<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div v-if="status === 'loading' || status === 'login'" class="flex justify-center py-20">
        <BaseSpinner size="lg" class="text-indigo-600" :label="t('common.label.loading')" />
    </div>

    <div
        v-else-if="status !== 'ready'"
        class="flex flex-col items-center gap-y-3 py-20 text-center"
    >
        <component :is="statusIcon" class="h-8 w-8 text-gray-400" aria-hidden="true" />
        <p class="max-w-sm text-sm text-gray-500">{{ statusMessage }}</p>
        <BaseButton v-if="status === 'failed'" size="small" variant="secondary" @click="load">
            {{ t("common.button.try_again") }}
        </BaseButton>
    </div>

    <div v-else-if="submitted" class="flex flex-col items-center gap-y-2 py-20 text-center">
        <CheckCircleIcon class="h-12 w-12 text-green-500" aria-hidden="true" />
        <p v-if="app.success_message" class="max-w-md whitespace-pre-line text-base text-gray-900">
            {{ app.success_message }}
        </p>
        <template v-else>
            <h2 class="text-xl font-bold text-gray-900">
                {{ t("projects.app_builder.public.success_title") }}
            </h2>
            <p class="max-w-md text-sm text-gray-500">
                {{ t("projects.app_builder.public.success_desc") }}
            </p>
        </template>
        <p v-if="preview" class="text-xs text-gray-400">
            {{ t("projects.form_view.preview_not_saved") }}
        </p>
        <BaseButton class="mt-2" size="small" variant="secondary" @click="startOver">
            {{ t("projects.app_builder.public.submit_another") }}
        </BaseButton>
    </div>

    <template v-else>
        <form
            :class="[
                'mx-auto w-full rounded-lg border-t-4 bg-white shadow-sm ring-1 ring-gray-200',
                hasTable ? 'max-w-4xl' : 'max-w-2xl',
            ]"
            :style="{ borderTopColor: accentColor }"
            novalidate
            @submit.prevent="submit"
        >
            <div v-if="coverSrc" class="overflow-hidden rounded-t">
                <FormCoverImage :src="coverSrc" :position="app.cover_position ?? 50" />
            </div>
            <div class="space-y-2 px-6 pt-8 sm:px-10">
                <p
                    v-if="configChanged"
                    role="status"
                    class="mb-4 rounded-md border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-800"
                >
                    {{ t("projects.app_builder.public.config_changed") }}
                </p>
                <p
                    v-if="app.access_incomplete"
                    role="status"
                    class="mb-4 rounded-md border border-gray-200 bg-gray-50 px-4 py-3 text-sm text-gray-700"
                >
                    {{ t("projects.app_builder.access_incomplete") }}
                </p>
                <img
                    v-if="logoSrc"
                    :src="logoSrc"
                    :alt="t('projects.app_builder.settings.logo')"
                    class="h-12 w-auto max-w-48 object-contain"
                />
                <h1 class="text-2xl font-bold text-gray-900">
                    {{ app.name || t("projects.app_builder.untitled") }}
                </h1>
                <p v-if="app.description" class="whitespace-pre-line text-sm text-gray-500">
                    {{ app.description }}
                </p>
            </div>

            <div class="relative px-6 pb-8 pt-6 sm:px-10">
                <div class="absolute -left-[9999px] h-px w-px overflow-hidden" aria-hidden="true">
                    <label :for="honeypotId">
                        {{ t("projects.app_builder.public.honeypot_label") }}
                    </label>
                    <input
                        :id="honeypotId"
                        v-model="honeypot"
                        type="text"
                        tabindex="-1"
                        autocomplete="off"
                    />
                </div>

                <p v-if="!shownSections.length" class="py-8 text-center text-sm text-gray-400">
                    {{
                        preview
                            ? t("projects.app_builder.preview_empty")
                            : t("projects.app_builder.public.nothing_to_fill")
                    }}
                </p>

                <fieldset :disabled="!canSubmit" class="min-w-0 divide-y divide-gray-100">
                    <template v-for="section in shownSections" :key="section.id">
                        <p v-if="section.unsaved" class="py-6 text-sm text-gray-500">
                            <span class="block font-medium text-gray-700">{{ section.name }}</span>
                            {{ t("projects.app_builder.preview_save_first") }}
                        </p>
                        <AppFillSection
                            v-else
                            :section="section"
                            :rows="formData[section.id] || []"
                            :token="token"
                            :selected="selectedLinks[section.id]"
                            :errors="fieldErrors"
                            :input-props="inputPropsFor(section)"
                            :auto-number="autoNumberFor(section)"
                            :accent-color="accentColor"
                            :disabled="!canSubmit"
                            :resizable="preview"
                            :totals="computeAggregatedTotals(formData, allSections, section.id)"
                            :summed="summedColumns(allSections, section.id)"
                            @update="
                                (rowIdx, field, value) =>
                                    edit(() => setField(section, rowIdx, field, value))
                            "
                            @add-row="edit(() => addRow(section.id, section))"
                            @remove-row="edit(() => removeRow(section.id, $event))"
                            @toggle-link="edit(() => toggleLink(section.id, $event))"
                            @resize="(name, width) => emit('resizeColumn', section.id, name, width)"
                        />
                    </template>
                </fieldset>

                <p v-if="submitError" role="alert" class="mt-4 text-sm text-red-600">
                    {{ submitError }}
                </p>

                <template v-if="canSubmit && shownSections.length">
                    <BaseButton
                        type="submit"
                        class="mt-6 w-full justify-center"
                        color="text-white hover:opacity-90"
                        :style="{ backgroundColor: accentColor }"
                        :is-loading="isSubmitting"
                    >
                        {{ t("projects.app_builder.submit") }}
                    </BaseButton>
                    <p v-if="preview" class="mt-2 text-center text-xs text-gray-400">
                        {{ t("projects.form_view.preview_not_saved") }}
                    </p>
                </template>
            </div>
        </form>

        <MyAppSubmissions v-if="!preview && token" :token="token" :accent-color="accentColor" />
    </template>

    <ConfirmDialog
        v-if="live"
        :open="!!answerLeave"
        :title="t('projects.app_builder.unsaved_title')"
        :message="t('projects.app_builder.unsaved_message')"
        :confirm-label="t('projects.app_builder.unsaved_leave')"
        @confirm="answerLeave(true)"
        @close="answerLeave(false)"
    />
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, useId, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import {
    CheckCircleIcon,
    DocumentMagnifyingGlassIcon,
    ExclamationTriangleIcon,
    LockClosedIcon,
} from "@heroicons/vue/24/outline";
import { t } from "@/i18n/index.js";
import { usePublicApp } from "@/composables/projects/usePublicApp";
import { usePublicAppSubmit } from "@/composables/projects/usePublicAppSubmit";
import {
    computeAggregatedTotals,
    summedColumns,
    withCalcDecimals,
    withNameRequired,
    withNewRowStatuses,
    withoutServerFilledLinks,
} from "@/utils/projects/appSectionSync";
import { DEFAULT_ACCENT_COLOR } from "@/utils/projects/forms";
import BaseButton from "@/components/BaseButton.vue";
import BaseSpinner from "@/components/BaseSpinner.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import AppFillSection from "@/components/Projects/AppBuilder/AppFillSection.vue";
import FormCoverImage from "@/components/Projects/Form/FormCoverImage.vue";
import { formImageUrl } from "@/utils/projects/forms";
import MyAppSubmissions from "@/components/Projects/AppBuilder/MyAppSubmissions.vue";

const props = defineProps({
    token: { type: String, default: "" },
    live: { type: Boolean, default: false },
    // Checks the answers and thanks the user, but sends nothing.
    preview: { type: Boolean, default: false },
    // The app being built, in the public app's shape, drawn instead of token's.
    draft: { type: Object, default: null },
});

const emit = defineEmits(["resizeColumn"]);

const { status, loadError, app, configChanged, load } = usePublicApp(() => props.token, {
    live: props.live,
    draft: props.draft ? () => props.draft : null,
});

const allSections = computed(() =>
    withNameRequired(withNewRowStatuses(withoutServerFilledLinks(app.value?.sections || []))).map(
        (s) => ({
            ...s,
            fields: withCalcDecimals(s.fields || []),
        }),
    ),
);

const {
    formData,
    fieldErrors,
    selectedLinks,
    isSubmitting,
    submitted,
    submitError,
    honeypot,
    ensureRows,
    resetForm,
    addRow,
    removeRow,
    setField,
    toggleLink,
    submitApp,
} = usePublicAppSubmit(allSections);

const honeypotId = useId();

const shownSections = computed(() =>
    allSections.value.filter((s) => s.fields?.some((f) => f.visible)),
);

const accentColor = computed(() => app.value?.accent_color || DEFAULT_ACCENT_COLOR);

const coverSrc = computed(() => formImageUrl(app.value?.workspace_id, app.value?.cover_image));

const logoSrc = computed(() => formImageUrl(app.value?.workspace_id, app.value?.logo));

const canSubmit = computed(() => !app.value?.access_incomplete);

// A lines table needs more room than a form's fields.
const hasTable = computed(() =>
    shownSections.value.some((s) => s.section_type === "repeating" && s.display_mode === "table"),
);

const members = computed(() =>
    (app.value?.members || []).map((m) => m.user_info).filter((m) => m?.id),
);

const statusIcon = computed(
    () =>
        ({ forbidden: LockClosedIcon, not_found: DocumentMagnifyingGlassIcon })[status.value] ||
        ExclamationTriangleIcon,
);

const statusMessage = computed(() => {
    if (status.value === "forbidden") return t.value("projects.app_builder.no_access");
    if (status.value === "not_found") return t.value("projects.app_builder.public.not_found");

    return loadError.value;
});

function inputPropsFor(section) {
    return {
        token: props.token,
        workspaceId: section.workspace_id || app.value.workspace_id || "",
        uploads: !props.preview,
        members: members.value,
        linkTables: app.value.link_tables || [],
    };
}

function autoNumberFor(section) {
    const field = section.auto_number_field;

    if (!field) return null;

    return {
        field,
        text: t.value("projects.app_builder.auto_number.generated_placeholder"),
        cellText: t.value("projects.app_builder.auto_number.placeholder"),
    };
}

function submit() {
    const live = shownSections.value.filter((s) => !s.unsaved);

    submitApp(props.token, live, { preview: props.preview });
}

function startOver() {
    edited.value = false;
    resetForm(allSections.value);
}

const edited = ref(false);
const answerLeave = ref(null);

const unsent = computed(() => props.live && edited.value && !submitted.value);

function edit(change) {
    edited.value = true;
    change();
}

function confirmLeave() {
    if (!unsent.value) return true;

    return new Promise((resolve) => {
        answerLeave.value = (leave) => {
            answerLeave.value = null;
            resolve(leave);
        };
    });
}

function warnBeforeUnload(event) {
    if (!unsent.value) return;
    event.preventDefault();
    event.returnValue = "";
}

watch(allSections, ensureRows, { immediate: true });

if (props.live) onBeforeRouteLeave(confirmLeave);

onMounted(() => window.addEventListener("beforeunload", warnBeforeUnload));

onBeforeUnmount(() => window.removeEventListener("beforeunload", warnBeforeUnload));
</script>
