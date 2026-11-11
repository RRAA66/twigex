<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="sub-layout min-h-0 bg-gray-50">
        <div class="flex flex-wrap items-center gap-2 py-3 border-b border-gray-100">
            <div class="relative">
                <div v-if="dateFromOpen" class="fixed inset-0 z-40" @click="dateFromOpen = false" />
                <button
                    type="button"
                    @click="dateFromOpen = !dateFromOpen"
                    class="rounded-md border border-gray-200 px-2 py-1 text-xs hover:bg-gray-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 min-w-[110px] text-left"
                    :class="sessionDateFrom ? 'text-gray-700' : 'text-gray-400'"
                >
                    {{ sessionDateFrom || t("projects.form_view.placeholder.pick_date") }}
                </button>
                <div
                    v-if="dateFromOpen"
                    class="absolute top-full left-0 mt-1 z-50 bg-white rounded-lg shadow-lg border border-gray-100"
                    style="width: max-content"
                >
                    <DatePicker
                        v-model="sessionDateFrom"
                        @update:modelValue="dateFromOpen = false"
                    />
                </div>
            </div>
            <span class="text-xs text-gray-400">–</span>
            <div class="relative">
                <div v-if="dateToOpen" class="fixed inset-0 z-40" @click="dateToOpen = false" />
                <button
                    type="button"
                    @click="dateToOpen = !dateToOpen"
                    class="rounded-md border border-gray-200 px-2 py-1 text-xs hover:bg-gray-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-indigo-600 min-w-[110px] text-left"
                    :class="sessionDateTo ? 'text-gray-700' : 'text-gray-400'"
                >
                    {{ sessionDateTo || t("projects.form_view.placeholder.pick_date") }}
                </button>
                <div
                    v-if="dateToOpen"
                    class="absolute top-full left-0 mt-1 z-50 bg-white rounded-lg shadow-lg border border-gray-100"
                    style="width: max-content"
                >
                    <DatePicker v-model="sessionDateTo" @update:modelValue="dateToOpen = false" />
                </div>
            </div>
            <BaseButton size="small" @click="applySessionFilter">
                {{ t("common.button.filter") }}
            </BaseButton>
            <BaseButton size="small" variant="secondary" @click="clearSessionFilter">
                {{ t("common.button.clear") }}
            </BaseButton>
            <BaseButton size="small" variant="secondary" class="ml-auto" @click="exportSessionsCSV">
                {{ t("projects.app_builder.submissions.export_csv") }}
            </BaseButton>
        </div>
        <div v-if="sessionsLoading" class="flex justify-center py-12">
            <div
                class="h-6 w-6 animate-spin rounded-full border-2 border-indigo-500 border-t-transparent"
            />
        </div>
        <div v-else-if="!sessions.length" class="sub-empty">
            <InboxIcon class="h-10 w-10 mx-auto mb-3 text-gray-200" />
            <p>{{ t("projects.app_builder.submissions_empty") }}</p>
        </div>
        <table v-else class="sub-table">
            <thead>
                <tr>
                    <th>{{ t("projects.form_view.submissions.id") }}</th>
                    <th>{{ t("projects.form_view.submissions.submitted_by") }}</th>
                    <th>{{ t("projects.form_view.submissions.date") }}</th>
                    <th></th>
                </tr>
            </thead>
            <tbody v-for="session in sessions" :key="session.id">
                <tr
                    class="cursor-pointer transition-colors"
                    @click="toggleSessionDetail(session.id)"
                >
                    <td>#{{ session.id.slice(0, 8) }}</td>
                    <td>
                        <SubmitterBadge
                            :submitterInfo="session.submitter_info"
                            :submittedBy="session.submitted_by"
                        />
                    </td>
                    <td>{{ dateOps.getDateAndTime(session.submitted_at) }}</td>
                    <td class="text-gray-400 sub-chevron-cell">
                        <ChevronDownIcon v-if="expandedSession === session.id" class="h-4 w-4" />
                        <ChevronRightIcon v-else class="h-4 w-4" />
                    </td>
                </tr>
                <tr v-if="expandedSession === session.id" class="sub-expanded-row">
                    <td colspan="4" class="sub-detail-cell">
                        <div v-if="sessionDetailLoading" class="text-xs text-gray-400 py-2">
                            {{ t("projects.form_view.loading") }}
                        </div>
                        <div
                            v-else-if="sessionDetail"
                            class="flex flex-col divide-y divide-gray-200"
                        >
                            <div
                                v-for="sec in sessionDetail.sections"
                                :key="sec.section_id"
                                class="py-3 first:pt-0 last:pb-0"
                            >
                                <div class="flex items-center gap-2 mb-2">
                                    <span
                                        class="inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium"
                                        :class="
                                            sec.section_type === 'list'
                                                ? 'bg-indigo-50 text-indigo-600'
                                                : sec.section_type === 'repeating'
                                                  ? 'bg-amber-50 text-amber-600'
                                                  : 'bg-gray-100 text-gray-600'
                                        "
                                    >
                                        {{
                                            sec.section_type === "list"
                                                ? t("projects.app_builder.section_type.list")
                                                : sec.section_type === "repeating"
                                                  ? t("projects.app_builder.section_type.repeating")
                                                  : t("projects.app_builder.section_type.form")
                                        }}
                                    </span>
                                    <span class="text-xs font-medium text-gray-700">{{
                                        sec.section_name
                                    }}</span>
                                </div>
                                <div
                                    v-if="sec.section_type === 'form' && sec.tasks?.length"
                                    class="inv-header-grid"
                                >
                                    <div
                                        v-for="h in sec.headers.filter((h) => h.visible)"
                                        :key="h.header_name"
                                        class="inv-field"
                                    >
                                        <span class="inv-field-label">{{
                                            h.label || h.header_name
                                        }}</span>
                                        <span
                                            v-if="sec.tasks[0][h.header_name]?.color"
                                            class="inv-field-value inline-flex items-center px-1.5 py-0.5 text-white text-xs rounded-full"
                                            :style="{
                                                backgroundColor: sec.tasks[0][h.header_name].color,
                                            }"
                                        >
                                            {{ sec.tasks[0][h.header_name].name }}
                                        </span>
                                        <UserAvatarWithText
                                            v-else-if="h.field_type === 'assignee'"
                                            class="inv-field-value gap-1.5"
                                            :user-id="sec.tasks[0][h.header_name]?.id"
                                            avatar-class="h-5 w-5 shrink-0"
                                            text-class="text-xs text-gray-700"
                                        />
                                        <span
                                            v-else-if="sec.tasks[0][h.header_name]?.id"
                                            class="inv-field-value inline-flex items-center px-1.5 py-0.5 text-xs rounded-full cursor-pointer bg-indigo-50 text-indigo-700 hover:bg-indigo-100"
                                            @click="
                                                openLinkedTask(
                                                    sec.tasks[0][h.header_name],
                                                    h.parent_table_id || h.linked_id,
                                                )
                                            "
                                        >
                                            <span class="mx-1">{{
                                                sec.tasks[0][h.header_name].name
                                            }}</span>
                                        </span>
                                        <span
                                            v-else-if="
                                                (h.linked_id || h.parent_table_id) &&
                                                sec.tasks[0][h.header_name]
                                            "
                                            class="inv-field-value inline-flex items-center px-1.5 py-0.5 text-xs rounded-full bg-indigo-50 text-indigo-700"
                                        >
                                            <span class="mx-1">{{
                                                sec.tasks[0][h.header_name]
                                            }}</span>
                                        </span>
                                        <span
                                            v-else-if="
                                                h.field_type === 'date' ||
                                                h.field_type === 'default_date'
                                            "
                                            class="inv-field-value"
                                            >{{
                                                formatDetailDate(sec.tasks[0][h.header_name])
                                            }}</span
                                        >
                                        <span v-else class="inv-field-value">{{
                                            formatDetailCell(sec.tasks[0][h.header_name]) || "—"
                                        }}</span>
                                    </div>
                                </div>
                                <div
                                    v-if="sec.section_type !== 'form' && sec.tasks?.length"
                                    class="overflow-x-auto rounded border border-gray-200"
                                >
                                    <table class="w-full text-xs">
                                        <thead class="bg-white border-b border-gray-100">
                                            <tr>
                                                <th
                                                    v-for="h in sec.headers.filter(
                                                        (h) => h.visible,
                                                    )"
                                                    :key="h.header_name"
                                                    class="px-3 py-1.5 font-medium text-gray-500 whitespace-nowrap"
                                                    :class="
                                                        [
                                                            'decimal',
                                                            'number',
                                                            'calculations',
                                                        ].includes(h.field_type)
                                                            ? 'text-right'
                                                            : 'text-left'
                                                    "
                                                >
                                                    {{ h.label || h.header_name }}
                                                </th>
                                            </tr>
                                        </thead>
                                        <tbody class="divide-y divide-gray-100">
                                            <tr
                                                v-for="(task, ti) in sec.tasks"
                                                :key="ti"
                                                class="hover:bg-gray-50"
                                            >
                                                <td
                                                    v-for="h in sec.headers.filter(
                                                        (h) => h.visible,
                                                    )"
                                                    :key="h.header_name"
                                                    class="px-3 py-1.5 whitespace-nowrap"
                                                    :class="
                                                        [
                                                            'decimal',
                                                            'number',
                                                            'calculations',
                                                        ].includes(h.field_type)
                                                            ? 'text-right'
                                                            : 'text-left'
                                                    "
                                                >
                                                    <span
                                                        v-if="task[h.header_name]?.color"
                                                        class="inline-flex items-center px-1.5 py-0.5 text-white text-xs rounded-full shadow"
                                                        :style="{
                                                            backgroundColor:
                                                                task[h.header_name].color,
                                                        }"
                                                    >
                                                        <span style="font-size: 12px">{{
                                                            task[h.header_name].name
                                                        }}</span>
                                                    </span>
                                                    <span
                                                        v-else-if="
                                                            h.field_type === 'file' &&
                                                            Array.isArray(task[h.header_name])
                                                        "
                                                        class="flex flex-wrap gap-1"
                                                    >
                                                        <button
                                                            v-for="f in task[h.header_name]"
                                                            :key="f.id"
                                                            type="button"
                                                            :title="getFileName(f)"
                                                            style="
                                                                width: 24px;
                                                                height: 20px;
                                                                background: #f3f4f6;
                                                                border-radius: 4px;
                                                                border: 1px solid #d1d5db;
                                                                display: flex;
                                                                align-items: center;
                                                                justify-content: center;
                                                                cursor: pointer;
                                                                padding: 0;
                                                            "
                                                            @click="
                                                                openSubmissionFile(
                                                                    f,
                                                                    task[h.header_name],
                                                                )
                                                            "
                                                        >
                                                            <div
                                                                :class="fileTypeOf(f).color"
                                                                style="display: flex"
                                                            >
                                                                <component
                                                                    :is="fileTypeOf(f).icon"
                                                                    class="h-3 w-3"
                                                                />
                                                            </div>
                                                        </button>
                                                    </span>
                                                    <span
                                                        v-else-if="
                                                            Array.isArray(task[h.header_name])
                                                        "
                                                        class="inline-flex flex-wrap gap-1"
                                                    >
                                                        <span
                                                            v-for="item in task[h.header_name]"
                                                            :key="item.id || item"
                                                            :class="[
                                                                'inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow',
                                                                h.linked_id && item.id
                                                                    ? 'bg-indigo-50 text-indigo-700 cursor-pointer hover:bg-indigo-100'
                                                                    : 'bg-gray-100 text-gray-600',
                                                            ]"
                                                            @click.stop="
                                                                h.linked_id && item.id
                                                                    ? openLinkedTask(
                                                                          item,
                                                                          h.linked_id,
                                                                      )
                                                                    : null
                                                            "
                                                        >
                                                            <span class="mx-1">{{
                                                                item.name || item
                                                            }}</span>
                                                        </span>
                                                    </span>
                                                    <UserAvatarWithText
                                                        v-else-if="h.field_type === 'assignee'"
                                                        class="gap-1.5"
                                                        :user-id="task[h.header_name]?.id"
                                                        avatar-class="h-5 w-5 shrink-0"
                                                        text-class="text-xs text-gray-700"
                                                    />
                                                    <span
                                                        v-else-if="task[h.header_name]?.id"
                                                        class="inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow cursor-pointer bg-indigo-50 text-indigo-700 hover:bg-indigo-100"
                                                        @click.stop="
                                                            openLinkedTask(
                                                                task[h.header_name],
                                                                h.parent_table_id || h.linked_id,
                                                            )
                                                        "
                                                    >
                                                        <span class="mx-1">{{
                                                            task[h.header_name].name
                                                        }}</span>
                                                    </span>
                                                    <span
                                                        v-else-if="
                                                            (h.linked_id || h.parent_table_id) &&
                                                            task[h.header_name]
                                                        "
                                                        class="inline-flex items-center px-1.5 py-0.5 text-xs rounded-full shadow bg-indigo-50 text-indigo-700"
                                                    >
                                                        <span class="mx-1">{{
                                                            task[h.header_name]
                                                        }}</span>
                                                    </span>
                                                    <span
                                                        v-else-if="
                                                            h.field_type === 'date' ||
                                                            h.field_type === 'default_date'
                                                        "
                                                        class="text-gray-700"
                                                        >{{
                                                            formatDetailDate(task[h.header_name])
                                                        }}</span
                                                    >
                                                    <span
                                                        v-else-if="
                                                            [
                                                                'decimal',
                                                                'number',
                                                                'calculations',
                                                            ].includes(h.field_type) &&
                                                            task[h.header_name] !== '' &&
                                                            task[h.header_name] !== null &&
                                                            task[h.header_name] !== undefined
                                                        "
                                                        class="text-gray-700 tabular-nums"
                                                        >{{
                                                            Number(task[h.header_name]).toFixed(2)
                                                        }}</span
                                                    >
                                                    <span v-else class="text-gray-700">{{
                                                        formatDetailCell(task[h.header_name])
                                                    }}</span>
                                                </td>
                                            </tr>
                                        </tbody>
                                        <tfoot
                                            v-if="secNumericTotals(sec)"
                                            class="border-t-2 border-gray-300 bg-gray-50"
                                        >
                                            <tr>
                                                <td
                                                    v-for="h in sec.headers.filter(
                                                        (h) => h.visible,
                                                    )"
                                                    :key="h.header_name"
                                                    class="px-3 py-1.5 text-xs whitespace-nowrap font-semibold text-gray-900"
                                                    :class="
                                                        [
                                                            'decimal',
                                                            'number',
                                                            'calculations',
                                                        ].includes(h.field_type)
                                                            ? 'text-right'
                                                            : 'text-left'
                                                    "
                                                >
                                                    {{
                                                        secNumericTotals(sec)[h.header_name] != null
                                                            ? Number(
                                                                  secNumericTotals(sec)[
                                                                      h.header_name
                                                                  ],
                                                              ).toFixed(2)
                                                            : ""
                                                    }}
                                                </td>
                                            </tr>
                                        </tfoot>
                                    </table>
                                </div>
                                <div
                                    v-if="!sec.tasks?.length && sec.section_type !== 'form'"
                                    class="text-xs text-gray-400 italic mt-1"
                                >
                                    {{ t("projects.app_builder.list_empty") }}
                                </div>
                            </div>
                            <div v-if="sessionDetailTotals.length" class="inv-totals-card mt-2">
                                <div
                                    v-for="(item, idx) in sessionDetailTotals"
                                    :key="item.label"
                                    class="inv-totals-row"
                                    :class="{
                                        'inv-totals-row--grand':
                                            idx === sessionDetailTotals.length - 1,
                                    }"
                                >
                                    <span class="inv-totals-label">{{ item.label }}</span>
                                    <span class="inv-totals-value">{{
                                        item.value.toFixed(2)
                                    }}</span>
                                </div>
                            </div>
                        </div>
                    </td>
                </tr>
            </tbody>
        </table>
        <div
            v-if="sessionsTotal > 0"
            class="flex items-center justify-between py-3 border-t border-gray-100 text-xs text-gray-500"
        >
            <BaseButton
                size="small"
                variant="secondary"
                :is-disabled="sessionOffset === 0"
                @click="prevSessionPage"
            >
                ← {{ t("common.button.previous") }}
            </BaseButton>
            <span>{{
                t("projects.app_builder.submissions.showing", {
                    from: sessionOffset + 1,
                    to: Math.min(sessionOffset + sessionLimit, sessionsTotal),
                    total: sessionsTotal,
                })
            }}</span>
            <BaseButton
                size="small"
                variant="secondary"
                :is-disabled="sessionOffset + sessionLimit >= sessionsTotal"
                @click="nextSessionPage"
            >
                {{ t("common.button.next") }} →
            </BaseButton>
        </div>
    </div>
</template>

<script setup>
import { onMounted, ref, toRefs } from "vue";
import { t } from "@/i18n/index.js";
import { ChevronDownIcon, ChevronRightIcon, InboxIcon } from "@heroicons/vue/24/outline";
import useDateOperations from "@/composables/useDateOperations.js";
import { getFileName, fileTypeOf } from "@/utils/projects/files";
import DatePicker from "@/components/DatePicker/DatePicker.vue";
import BaseButton from "@/components/BaseButton.vue";
import UserAvatarWithText from "@/components/UserAvatarWithText.vue";
import SubmitterBadge from "@/components/Projects/SubmitterBadge.vue";

const props = defineProps({
    submissions: {
        type: Object,
        required: true,
    },
});

const dateOps = useDateOperations();
const {
    sessions,
    sessionsTotal,
    sessionsLoading,
    sessionLimit,
    sessionOffset,
    sessionDateFrom,
    sessionDateTo,
    expandedSession,
    sessionDetail,
    sessionDetailLoading,
    loadSessions,
    applySessionFilter,
    clearSessionFilter,
    prevSessionPage,
    nextSessionPage,
    exportSessionsCSV,
    toggleSessionDetail,
    openLinkedTask,
    openSubmissionFile,
    formatDetailDate,
    formatDetailCell,
    sessionDetailTotals,
    secNumericTotals,
} = toRefs(props.submissions);

const dateFromOpen = ref(false);
const dateToOpen = ref(false);

onMounted(() => loadSessions.value());
</script>

<style scoped>
.sub-layout {
    flex: 1;
    overflow-y: auto;
    padding: 24px;
}
.sub-empty {
    text-align: center;
    color: #9ca3af;
    padding: 60px 0;
    font-size: 0.9rem;
}
.sub-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.875rem;
    background: #fff;
}
.sub-table thead {
    background: #f3f4f6;
}
.sub-table > thead > tr > th {
    text-align: left;
    padding: 10px 12px;
    font-size: 0.75rem;
    font-weight: 600;
    color: #111827;
    border-bottom: 1px solid #e5e7eb;
    white-space: nowrap;
}
.sub-table > tbody > tr {
    border-bottom: 1px solid #e5e7eb;
}
.sub-table > tbody > tr:hover {
    background: #fafbfc;
}
.sub-detail-cell table tr:hover {
    background: inherit;
}
.sub-table td {
    padding: 10px 12px;
    font-size: 0.75rem;
    color: #6b7280;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 200px;
}
.sub-table td.sub-detail-cell {
    padding: 16px 16px;
    white-space: normal;
    overflow: visible;
    max-width: none;
    color: #111827;
}
.sub-table td.sub-chevron-cell {
    width: 36px;
    padding: 10px 12px;
    text-align: right;
    overflow: visible;
    max-width: none;
}
.sub-expanded-row {
    box-shadow: inset 3px 0 0 #818cf8;
}
.inv-header-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 10px 20px;
    padding: 4px 0;
}
.inv-field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    align-items: flex-start;
}
.inv-field-label {
    font-size: 0.65rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: #9ca3af;
}
.inv-field-value {
    font-size: 0.8rem;
    color: #111827;
}

.inv-totals-card {
    margin-top: 10px;
    margin-bottom: 10px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    padding: 10px 14px;
    background: #f9fafb;
    display: flex;
    flex-direction: column;
    gap: 5px;
    max-width: 280px;
    margin-left: auto;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.06);
}
.inv-totals-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
    font-size: 0.78rem;
}
.inv-totals-row--grand {
    border-top: 1px solid #d1d5db;
    padding-top: 5px;
    margin-top: 2px;
}
.inv-totals-label {
    color: #6b7280;
    font-weight: 500;
}
.inv-totals-value {
    color: #111827;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
}
.inv-totals-row--grand .inv-totals-label,
.inv-totals-row--grand .inv-totals-value {
    font-size: 0.85rem;
    color: #111827;
}
</style>
