<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <section
        v-if="loaded"
        class="mt-6 rounded-lg bg-white px-6 py-5 shadow-sm ring-1 ring-gray-200 sm:px-10"
        :aria-labelledby="headingId"
    >
        <h2 :id="headingId" class="mb-3 text-base font-semibold text-gray-900">
            {{ t("projects.app_builder.my_submissions.title") }}
        </h2>

        <p v-if="sessions.length === 0" class="text-sm text-gray-500">
            {{ t("projects.app_builder.my_submissions.empty") }}
        </p>

        <ul v-else class="divide-y divide-gray-100">
            <li v-for="session in sessions" :key="session.id" class="py-2">
                <div class="flex items-center justify-between text-sm">
                    <span class="text-gray-700">
                        <span v-if="session.title" class="mr-2 font-medium text-gray-900">
                            {{ session.title }}
                        </span>
                        {{ getDateAndTime(session.submitted_at) }}
                    </span>
                    <button
                        type="button"
                        class="rounded text-sm font-medium hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600"
                        :style="{ color: accentColor }"
                        :aria-expanded="details[session.id] ? 'true' : 'false'"
                        :aria-controls="`${headingId}-${session.id}`"
                        @click="toggle(session.id)"
                    >
                        {{
                            details[session.id]
                                ? t("projects.app_builder.my_submissions.hide")
                                : t("projects.app_builder.my_submissions.show")
                        }}
                    </button>
                </div>

                <div
                    v-if="details[session.id]"
                    :id="`${headingId}-${session.id}`"
                    class="mt-2 flex flex-col gap-3"
                >
                    <p
                        v-if="visibleSections(details[session.id]).length === 0"
                        class="text-xs text-gray-500"
                    >
                        {{ t("projects.app_builder.my_submissions.no_rows") }}
                    </p>
                    <div
                        v-for="section in visibleSections(details[session.id])"
                        :key="section.section_id"
                    >
                        <p class="mb-1 text-xs font-semibold text-gray-600">
                            {{ section.section_name }}
                        </p>
                        <dl
                            v-for="(row, i) in section.tasks"
                            :key="i"
                            class="mb-2 grid grid-cols-[auto,1fr] gap-x-3 gap-y-0.5 rounded-md bg-gray-50 px-3 py-2 text-xs"
                        >
                            <template
                                v-for="field in shownFields(section)"
                                :key="field.header_name"
                            >
                                <dt class="text-gray-500">
                                    {{ appFieldLabel(field, t) }}
                                </dt>
                                <dd class="text-gray-900">
                                    {{ shownValue(field, row[field.header_name]) }}
                                </dd>
                            </template>
                        </dl>
                    </div>
                </div>
            </li>
        </ul>
    </section>
</template>

<script setup>
import { onMounted, reactive, ref, useId } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import useDateOperations from "@/composables/useDateOperations";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { appFieldLabel, withCalcDecimals } from "@/utils/projects/appSectionSync";
import { formatCellValue } from "@/utils/projects/formulas";
import { submissionCellText } from "@/utils/projects/submissionCell";

const PERSON_TYPES = ["assignee", "default_assignee", "user"];

const props = defineProps({
    token: { type: String, required: true },
    accentColor: { type: String, required: true },
});

const alertStore = useAlertStore();
const { getDate, getDateAndTime, getTimestampFromDateString } = useDateOperations();
const headingId = useId();

const sessions = ref([]);
const details = reactive({});
const loaded = ref(false);

function visibleSections(detail) {
    return (detail.sections || []).filter((s) => (s.tasks || []).length > 0);
}

// A calculation shows as the app page showed it, a date as the grid shows it.
function shownValue(field, value) {
    const text = String(value ?? "").trim();

    if (field.field_type === "calculations" && text !== "" && Number.isFinite(Number(text))) {
        return formatCellValue(Number(text), { formula: field.formula, decimals: field.decimals });
    }

    if (["bool", "checkbox"].includes(field.field_type)) {
        const ticked = text === "1" || text.toLowerCase() === "true";

        return ticked
            ? t.value("projects.form_view.field.condition_yes")
            : t.value("projects.form_view.field.condition_no");
    }

    if (["date", "default_date"].includes(field.field_type) && text !== "") {
        return getDate(getTimestampFromDateString(text)) || text;
    }

    if (field.field_type === "master link" && value) {
        return value.name && !value.restricted
            ? value.name
            : t.value("projects.full_task_navigation.unknown_table");
    }

    if (PERSON_TYPES.includes(field.field_type) && typeof value === "string" && value) {
        return t.value("common.label.unknown_user");
    }

    return submissionCellText(value);
}

function shownFields(section) {
    return withCalcDecimals(section.headers || []).filter((f) => f.visible);
}

async function toggle(sessionId) {
    if (details[sessionId]) {
        delete details[sessionId];

        return;
    }

    try {
        const res = await appService.getMyAppSubmission(props.token, sessionId);

        details[sessionId] = res.data || { sections: [] };
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }
}

async function load() {
    try {
        const res = await appService.getMyAppSubmissions(props.token);

        sessions.value = res.data || [];
    } catch (err) {
        alertStore.showError(extractErrorMessage(err));
    }

    loaded.value = true;
}

onMounted(load);
</script>
