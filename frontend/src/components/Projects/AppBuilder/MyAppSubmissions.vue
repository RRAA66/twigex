<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div v-if="loaded" class="mt-6 rounded-lg border border-gray-200 bg-white p-4">
        <h3 class="mb-3 text-sm font-semibold text-gray-900">
            {{ t("projects.app_builder.my_submissions.title") }}
        </h3>

        <p v-if="sessions.length === 0" class="text-sm text-gray-400">
            {{ t("projects.app_builder.my_submissions.empty") }}
        </p>

        <ul v-else class="divide-y divide-gray-100">
            <li v-for="session in sessions" :key="session.id" class="py-2">
                <div class="flex items-center justify-between text-sm">
                    <span class="text-gray-700">{{ formatTime(session.submitted_at) }}</span>
                    <button
                        type="button"
                        class="text-xs font-medium text-indigo-600 hover:text-indigo-500"
                        @click="toggle(session.id)"
                    >
                        {{
                            details[session.id]
                                ? t("projects.app_builder.my_submissions.hide")
                                : t("projects.app_builder.my_submissions.show")
                        }}
                    </button>
                </div>

                <div v-if="details[session.id]" class="mt-2 flex flex-col gap-3">
                    <p
                        v-if="visibleSections(details[session.id]).length === 0"
                        class="text-xs text-gray-400"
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
                                    {{ field.label || field.header_name }}
                                </dt>
                                <dd class="text-gray-900">
                                    {{ submissionCellText(row[field.header_name]) }}
                                </dd>
                            </template>
                        </dl>
                    </div>
                </div>
            </li>
        </ul>
    </div>
</template>

<script setup>
import { onMounted, reactive, ref } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { submissionCellText } from "@/utils/projects/submissionCell";

const props = defineProps({
    token: { type: String, required: true },
});

const sessions = ref([]);
const details = reactive({});
const loaded = ref(false);

function formatTime(seconds) {
    return new Date(seconds * 1000).toLocaleString();
}

function visibleSections(detail) {
    return (detail.sections || []).filter((s) => (s.tasks || []).length > 0);
}

function shownFields(section) {
    return (section.headers || []).filter((f) => f.visible);
}

async function toggle(sessionId) {
    if (details[sessionId]) {
        delete details[sessionId];

        return;
    }

    try {
        const res = await appService.getMyAppSubmission(props.token, sessionId);

        details[sessionId] = res.data || { sections: [] };
    } catch {
        details[sessionId] = { sections: [] };
    }
}

async function load() {
    try {
        const res = await appService.getMyAppSubmissions(props.token);

        sessions.value = res.data || [];
    } catch {
        sessions.value = [];
    }

    loaded.value = true;
}

onMounted(load);
</script>
