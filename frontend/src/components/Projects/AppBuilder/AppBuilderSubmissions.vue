<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="min-h-0 flex-1 overflow-y-auto bg-gray-50 p-6">
        <DataTable
            :columns="columns"
            :items="sessions"
            :loading="sessionsLoading"
            :total-items="sessionsTotal"
            :current-page="sessionPage"
            :items-per-page="sessionLimit"
            :expanded-key="expandedSession"
            clickable
            @row-click="toggleSessionDetail($event.id)"
            @update:expanded-key="toggleSessionDetail($event ?? expandedSession)"
            @update:current-page="goToSessionPage"
        >
            <template #toolbar>
                <div class="flex flex-wrap items-end gap-3">
                    <div class="w-44">
                        <label
                            :for="`${id}-from`"
                            class="mb-1 block text-xs font-medium text-gray-600"
                        >
                            {{ t("projects.form_view.submissions.from") }}
                        </label>
                        <DatePickerField
                            :id="`${id}-from`"
                            v-model="sessionDateFrom"
                            :placeholder="t('projects.form_view.placeholder.pick_date')"
                        />
                    </div>
                    <div class="w-44">
                        <label
                            :for="`${id}-to`"
                            class="mb-1 block text-xs font-medium text-gray-600"
                        >
                            {{ t("projects.form_view.submissions.to") }}
                        </label>
                        <DatePickerField
                            :id="`${id}-to`"
                            v-model="sessionDateTo"
                            :placeholder="t('projects.form_view.placeholder.pick_date')"
                        />
                    </div>
                    <BaseButton
                        type="button"
                        size="small"
                        variant="secondary"
                        class="ml-auto"
                        :prepend-icon="TableCellsIcon"
                        @click="downloadCSV"
                    >
                        {{ t("projects.form_view.submissions.export") }}
                    </BaseButton>
                </div>
            </template>
            <template #empty>
                {{
                    sessionDateFrom || sessionDateTo
                        ? t("projects.app_builder.submissions_empty_range")
                        : t("projects.app_builder.submissions_empty")
                }}
            </template>
            <template #id="{ item }">
                <span v-if="item.title" class="mr-2 font-medium text-gray-900">
                    {{ item.title }}
                </span>
                <span class="font-mono text-gray-500">#{{ item.id.slice(0, 8) }}</span>
            </template>
            <template #submitted_by="{ item }">
                <div class="flex min-w-0 items-center gap-x-3">
                    <span v-if="item.submitted_by" class="size-8 shrink-0">
                        <UserAvatar :user="item.submitter_info" :user-id="item.submitted_by" />
                    </span>
                    <span class="truncate text-gray-900">{{ submitterName(item) }}</span>
                </div>
            </template>
            <template #submitted_at="{ item }">
                {{ getDateAndTime(item.submitted_at) }}
            </template>
            <template #expanded>
                <AppSubmissionDetail
                    :detail="sessionDetail"
                    :loading="sessionDetailLoading"
                    :totals="sessionDetailTotals"
                    :column-totals="secNumericTotals"
                    @open-linked="openLinkedTask"
                    @open-file="openSubmissionFile"
                />
            </template>
        </DataTable>
    </div>
</template>

<script setup>
import { computed, onMounted, toRefs, useId } from "vue";
import { TableCellsIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import useDateOperations from "@/composables/useDateOperations.js";
import BaseButton from "@/components/BaseButton.vue";
import DataTable from "@/components/DataTable.vue";
import DatePickerField from "@/components/DatePicker/DatePickerField.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import AppSubmissionDetail from "@/components/Projects/AppBuilder/AppSubmissionDetail.vue";

const props = defineProps({
    submissions: {
        type: Object,
        required: true,
    },
});

const { getDateAndTime } = useDateOperations();
const {
    sessions,
    sessionsTotal,
    sessionsLoading,
    sessionLimit,
    sessionPage,
    sessionDateFrom,
    sessionDateTo,
    exportUrl,
    expandedSession,
    sessionDetail,
    sessionDetailLoading,
    sessionDetailTotals,
    loadSessions,
    goToSessionPage,
    toggleSessionDetail,
    openLinkedTask,
    openSubmissionFile,
    secNumericTotals,
} = toRefs(props.submissions);

const id = useId();

const columns = computed(() => [
    { key: "id", label: t.value("projects.app_builder.submissions.id") },
    { key: "submitted_by", label: t.value("projects.form_view.submissions.submitted_by") },
    { key: "submitted_at", label: t.value("projects.form_view.submissions.date") },
]);

function submitterName(session) {
    const info = session.submitter_info;
    const name = info ? `${info.name} ${info.lastname}`.trim() : "";

    if (name) return name;

    return session.submitted_by
        ? t.value("common.label.unknown_user")
        : t.value("projects.app_builder.submissions.public_link");
}

// The server sends the file as an attachment, so the browser saves it
// without leaving the page.
function downloadCSV() {
    const a = document.createElement("a");

    a.href = exportUrl.value;
    a.download = "";
    document.body.appendChild(a);
    a.click();
    a.remove();
}

onMounted(() => loadSessions.value());
</script>
