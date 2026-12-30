<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="space-y-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-3">
                <button
                    type="button"
                    class="text-sm text-gray-500 hover:text-gray-800"
                    @click="emit('close')"
                >
                    ← {{ t("projects.automations.back") }}
                </button>
                <input
                    v-model="draft.name"
                    type="text"
                    :placeholder="t('projects.automations.name_placeholder')"
                    :aria-label="t('projects.automations.name')"
                    class="block w-80 rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                />
                <AutomationStateBadge :state="draft.state || 'draft'" />
            </div>
            <div class="flex items-center gap-2">
                <BaseButton
                    type="button"
                    variant="secondary"
                    :is-disabled="saving || turning"
                    @click="save"
                >
                    {{
                        draft.state === "on"
                            ? t("projects.automations.save")
                            : t("projects.automations.save_draft")
                    }}
                </BaseButton>
                <BaseButton type="button" :is-disabled="saving || turning" @click="toggleState">
                    {{
                        draft.state === "on"
                            ? t("projects.automations.pause")
                            : t("projects.automations.turn_on")
                    }}
                </BaseButton>
            </div>
        </div>

        <p
            v-if="draft.paused_reason"
            class="rounded-md bg-yellow-50 p-3 text-sm text-yellow-800 ring-1 ring-yellow-200"
        >
            {{
                t("projects.automations.turned_off_because", {
                    reason: automationReason(draft.paused_reason),
                })
            }}
        </p>

        <div
            v-if="draft.warnings?.length"
            class="rounded-md bg-amber-50 p-3 text-sm text-amber-800 ring-1 ring-amber-200"
        >
            <p class="font-medium">{{ t("projects.automations.warnings_title") }}</p>
            <ul class="mt-1 list-disc pl-5">
                <li v-for="text in warningTexts" :key="text">{{ text }}</li>
            </ul>
        </div>

        <div v-if="draft.id" class="flex items-center gap-3 text-sm text-gray-600">
            <span>{{ t("projects.automations.owner_label", { name: draft.owner_name }) }}</span>
            <span v-if="draft.owner_id !== userStore.user?.id" class="text-amber-700">
                {{ t("projects.automations.save_takes_over") }}
            </span>
            <BaseButton
                v-if="draft.owner_id !== userStore.user?.id"
                type="button"
                size="small"
                variant="secondary"
                :is-disabled="saving"
                @click="takeOver"
            >
                {{ t("projects.automations.take_over") }}
            </BaseButton>
        </div>

        <nav class="flex gap-x-6 border-b border-gray-200">
            <button
                v-for="item in tabs"
                :key="item.id"
                type="button"
                :disabled="item.id !== 'builder' && !draft.id"
                :class="[
                    tab === item.id
                        ? 'border-indigo-500 text-indigo-600'
                        : 'border-transparent text-gray-500 hover:border-gray-300 hover:text-gray-700 disabled:opacity-40',
                    'whitespace-nowrap border-b-2 px-1 pb-3 text-sm font-medium',
                ]"
                @click="tab = item.id"
            >
                {{ item.label }}
            </button>
        </nav>

        <AutomationHistory
            v-if="tab === 'history'"
            :workspace-id="workspaceId"
            :automation="draft"
        />

        <AutomationChanges
            v-else-if="tab === 'changes'"
            :workspace-id="workspaceId"
            :automation="draft"
        />

        <div v-else class="grid gap-5 xl:grid-cols-3">
            <div class="space-y-5 xl:col-span-2">
                <SectionCard :title="t('projects.automations.when')">
                    <div class="grid gap-4 p-4 sm:grid-cols-2">
                        <BaseSelect
                            v-model="draft.scope_id"
                            :options="tableOptions"
                            :label="t('projects.automations.table')"
                        />
                        <BaseSelect
                            v-model="draft.trigger_type"
                            :options="triggerOptions"
                            :label="t('projects.automations.trigger')"
                        />
                    </div>
                    <div
                        v-if="draft.trigger_type === 'row.field_changed'"
                        class="grid gap-4 px-4 pb-4 sm:grid-cols-2"
                    >
                        <BaseSelect
                            :model-value="draft.trigger_config.field"
                            :options="fieldOptions"
                            :label="t('projects.automations.field')"
                            :error="marked.field === 'trigger' && !draft.trigger_config.field"
                            @update:model-value="setTriggerField"
                        />
                        <div>
                            <label
                                :for="`${id}-to`"
                                class="block text-sm font-medium leading-6 text-gray-900"
                            >
                                {{ t("projects.automations.changes_to") }}
                            </label>
                            <div v-if="valueOptions.length" class="mt-2 flex flex-wrap gap-2">
                                <label
                                    v-for="option in valueOptions"
                                    :key="option.id"
                                    class="inline-flex items-center gap-2 rounded-md px-2 py-1 text-sm text-gray-700 ring-1 ring-inset ring-gray-300"
                                >
                                    <input
                                        v-model="draft.trigger_config.to"
                                        type="checkbox"
                                        :value="option.id"
                                        class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                                    />
                                    {{ option.name }}
                                </label>
                            </div>
                            <div v-else-if="linkedTableId" class="mt-2">
                                <FormLinkedPicker
                                    :id="`${id}-to`"
                                    :key="linkedTableId"
                                    multiple
                                    :model-value="linkedPicked"
                                    :loader="loadLinkedRows"
                                    @update:model-value="pickLinked"
                                />
                            </div>
                            <div v-else-if="personTrigger" class="mt-2">
                                <FormPersonPicker
                                    :id="`${id}-to`"
                                    v-model="draft.trigger_config.to"
                                    multiple
                                    :workspace-id="workspaceId"
                                />
                            </div>
                            <input
                                v-else-if="dateTrigger"
                                :id="`${id}-to`"
                                :value="(draft.trigger_config.to || [])[0]?.slice(0, 10) || ''"
                                type="date"
                                class="mt-2 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                                :class="
                                    marked.field === 'trigger' ? 'ring-red-600' : 'ring-gray-300'
                                "
                                @change="setTypedValues($event.target.value)"
                            />
                            <input
                                v-else
                                :id="`${id}-to`"
                                :value="(draft.trigger_config.to || []).join(', ')"
                                type="text"
                                class="mt-2 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                                :class="
                                    marked.field === 'trigger' ? 'ring-red-600' : 'ring-gray-300'
                                "
                                @change="setTypedValues($event.target.value)"
                            />
                        </div>
                        <p
                            v-if="marked.field === 'trigger'"
                            class="text-xs text-red-600 sm:col-span-2"
                        >
                            {{ marked.text }}
                        </p>
                        <p class="text-xs text-gray-500 sm:col-span-2">
                            {{ t("projects.automations.changes_to_help") }}
                        </p>
                    </div>
                </SectionCard>

                <SectionCard
                    :title="t('projects.automations.if')"
                    :description="t('projects.automations.if_help')"
                >
                    <div
                        class="p-4"
                        @pointerdown.capture="filterTouched = true"
                        @keydown.capture="filterTouched = true"
                    >
                        <FilterBuilder
                            v-if="filterReady"
                            :key="filterKey"
                            embedded
                            @change="setConditions"
                        />
                    </div>
                </SectionCard>

                <SectionCard
                    :title="t('projects.automations.then')"
                    :description="
                        isDirect
                            ? t('projects.automations.action_dm_description')
                            : t('projects.automations.action_chat')
                    "
                >
                    <div class="max-w-md px-4 pt-4">
                        <BaseSelect
                            :model-value="draft.actions[0].type"
                            :options="actionOptions"
                            :label="t('projects.automations.action')"
                            @update:model-value="setActionType"
                        />
                    </div>
                    <div v-if="isDirect" class="grid gap-4 px-4 pt-4 sm:grid-cols-2">
                        <BaseSelect
                            v-model="action.person_field"
                            :options="personFieldOptions"
                            :label="t('projects.automations.person_field')"
                            :error="marked.field === 'receivers'"
                        />
                        <div>
                            <span class="block text-sm font-medium leading-6 text-gray-900">
                                {{ t("projects.automations.people") }}
                            </span>
                            <div class="mt-2">
                                <FormPersonPicker
                                    v-model="action.user_ids"
                                    multiple
                                    :workspace-id="workspaceId"
                                />
                            </div>
                        </div>
                        <p
                            v-if="marked.field === 'receivers'"
                            class="text-xs text-red-600 sm:col-span-2"
                        >
                            {{ marked.text }}
                        </p>
                        <p class="text-xs text-gray-500 sm:col-span-2">
                            {{ t("projects.automations.dm_help") }}
                        </p>
                    </div>
                    <div v-else class="relative max-w-md px-4 pt-4">
                        <label
                            :for="`${id}-channel`"
                            class="block text-sm font-medium leading-6 text-gray-900"
                        >
                            {{ t("projects.automations.channel") }}
                        </label>
                        <input
                            :id="`${id}-channel`"
                            v-model="channelQuery"
                            type="text"
                            :placeholder="t('projects.automations.channel_search')"
                            :aria-invalid="marked.field === 'channel' ? 'true' : undefined"
                            class="mt-2 block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                            :class="marked.field === 'channel' ? 'ring-red-600' : 'ring-gray-300'"
                            @focus="channelsOpen = true"
                            @input="searchChannels"
                        />
                        <ul
                            v-if="channelsOpen && channelResults.length"
                            class="absolute z-10 mt-1 max-h-48 w-full overflow-auto rounded-md bg-white py-1 text-sm shadow-lg ring-1 ring-black/5"
                        >
                            <li v-for="ch in channelResults" :key="ch.id">
                                <button
                                    type="button"
                                    class="block w-full px-3 py-1.5 text-left hover:bg-gray-100"
                                    @click="pickChannel(ch)"
                                >
                                    # {{ ch.name }}
                                </button>
                            </li>
                        </ul>
                        <p v-if="marked.field === 'channel'" class="mt-1 text-xs text-red-600">
                            {{ marked.text }}
                        </p>
                        <p v-if="channelUnavailable" class="mt-1 text-xs text-amber-700">
                            {{ t("projects.automations.channel_unavailable") }}
                        </p>
                        <p v-if="linkOnly" class="mt-1 text-xs text-amber-700">
                            {{ t("projects.automations.public_link_only") }}
                        </p>
                    </div>
                    <div class="p-4">
                        <div class="flex items-center justify-between">
                            <label
                                :for="`${id}-message`"
                                class="block text-sm font-medium leading-6 text-gray-900"
                            >
                                {{ t("projects.automations.message") }}
                            </label>
                            <div ref="insertMenu" class="relative">
                                <BaseButton
                                    type="button"
                                    size="small"
                                    variant="soft"
                                    :prepend-icon="PlusIcon"
                                    @click="insertOpen = !insertOpen"
                                >
                                    {{ t("projects.automations.insert_field") }}
                                </BaseButton>
                                <ul
                                    v-if="insertOpen"
                                    class="absolute right-0 z-10 mt-1 max-h-64 w-56 overflow-auto rounded-md bg-white py-1 text-sm shadow-lg ring-1 ring-black/5"
                                >
                                    <li v-for="item in insertItems" :key="item.token">
                                        <button
                                            type="button"
                                            class="block w-full px-3 py-1.5 text-left hover:bg-gray-100"
                                            @click="insert(item.token)"
                                        >
                                            {{ item.label }}
                                        </button>
                                    </li>
                                </ul>
                            </div>
                        </div>
                        <textarea
                            :id="`${id}-message`"
                            ref="messageInput"
                            v-model="message"
                            rows="4"
                            :aria-invalid="marked.field === 'message' ? 'true' : undefined"
                            class="mt-2 font-mono block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                            :class="marked.field === 'message' ? 'ring-red-600' : 'ring-gray-300'"
                        />
                        <p v-if="marked.field === 'message'" class="mt-1 text-xs text-red-600">
                            {{ marked.text }}
                        </p>
                        <p class="mt-1 text-xs text-gray-500">
                            {{ t("projects.automations.message_help") }}
                        </p>
                    </div>
                </SectionCard>
            </div>

            <SectionCard
                class="h-fit"
                :title="t('projects.automations.test')"
                :description="t('projects.automations.test_help')"
            >
                <div class="space-y-3 p-4">
                    <input
                        v-model="rowQuery"
                        type="text"
                        :placeholder="t('projects.automations.row_search')"
                        :aria-label="t('projects.automations.row_search')"
                        class="block w-full rounded-md border-0 py-1.5 text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600 sm:text-sm sm:leading-6"
                        @input="searchRows"
                    />
                    <ul
                        v-if="rowResults.length"
                        class="max-h-40 overflow-auto rounded-md ring-1 ring-gray-200"
                    >
                        <li v-for="row in rowResults" :key="row.id">
                            <button
                                type="button"
                                :class="[
                                    testRow?.id === row.id ? 'bg-indigo-50 font-medium' : '',
                                    'block w-full px-3 py-1.5 text-left text-sm hover:bg-gray-100',
                                ]"
                                @click="testRow = row"
                            >
                                {{ row.name }}
                            </button>
                        </li>
                    </ul>
                    <p v-else-if="rowsSearched" class="text-sm text-gray-500">
                        {{ t("common.label.no_results") }}
                    </p>
                    <BaseButton
                        type="button"
                        variant="secondary"
                        class="w-full"
                        :is-disabled="!testRow"
                        :is-loading="testing"
                        @click="runTest"
                    >
                        {{ t("projects.automations.run_test") }}
                    </BaseButton>
                    <BaseButton
                        type="button"
                        variant="soft"
                        class="w-full"
                        :is-disabled="!testRow || !hasReceivers || saving"
                        :is-loading="sending"
                        @click="sendTest"
                    >
                        {{ t("projects.automations.send_test") }}
                    </BaseButton>
                    <p v-if="testWaitsFor" class="text-xs text-gray-500">
                        {{ testWaitsFor }}
                    </p>
                    <div v-if="testResult" class="space-y-3 text-sm">
                        <p v-if="testResult.sent" class="text-green-700">
                            {{
                                isDirect
                                    ? t("projects.automations.test_sent_dm", {
                                          names: testResult.channel_name,
                                      })
                                    : t("projects.automations.test_sent", {
                                          channel: testResult.channel_name,
                                      })
                            }}
                            <RouterLink
                                v-if="!isDirect"
                                :to="{ name: 'chat', params: { chatId: testResult.channel_id } }"
                                class="font-medium text-indigo-600 hover:text-indigo-500"
                            >
                                {{
                                    t("projects.automations.open_channel", {
                                        channel: testResult.channel_name,
                                    })
                                }}
                            </RouterLink>
                        </p>
                        <p v-else-if="sentTried && testResult.blocked.length" class="text-red-700">
                            {{ t("projects.automations.test_not_sent") }}
                        </p>
                        <p
                            :class="
                                testResult.conditions_met ? 'text-green-700' : 'text-yellow-800'
                            "
                        >
                            {{
                                testResult.conditions_met
                                    ? t("projects.automations.conditions_met")
                                    : t("projects.automations.conditions_not_met")
                            }}
                        </p>
                        <div v-if="testResult.message">
                            <p class="text-xs font-medium text-gray-500">
                                {{ t("projects.automations.preview") }}
                            </p>
                            <div class="mt-1 rounded-md bg-gray-50 p-3 ring-1 ring-gray-200">
                                <span
                                    class="inline-flex rounded-md bg-purple-100 px-2 py-0.5 text-xs font-medium text-purple-700"
                                >
                                    {{ t("channels.message.automation") }}
                                </span>
                                <div
                                    class="prose chat-markdown mt-1 break-all text-sm text-gray-700"
                                >
                                    <MessageContent :text="testResult.message" />
                                </div>
                            </div>
                        </div>
                        <p v-if="testResult.error" class="text-red-700">
                            {{ automationRunReason(testResult.error) }}
                        </p>
                        <div
                            :class="[
                                testResult.blocked.length
                                    ? 'bg-red-50 text-red-800 ring-red-200'
                                    : 'bg-green-50 text-green-800 ring-green-200',
                                'rounded-md p-3 ring-1',
                            ]"
                        >
                            <p class="font-medium">
                                {{
                                    isDirect
                                        ? t("projects.automations.leak_check_dm")
                                        : t("projects.automations.leak_check")
                                }}
                            </p>
                            <p v-if="!testResult.blocked.length">
                                {{
                                    t("projects.automations.leak_ok", {
                                        count: testResult.members_checked,
                                    })
                                }}
                            </p>
                            <template v-else>
                                <p>
                                    {{
                                        t(
                                            isDirect
                                                ? "projects.automations.leak_blocked_dm"
                                                : "projects.automations.leak_blocked",
                                            { count: testResult.blocked.length },
                                        )
                                    }}
                                </p>
                                <ul class="mt-1 list-disc pl-5">
                                    <li v-for="name in testResult.blocked" :key="name">
                                        {{ name }}
                                    </li>
                                </ul>
                            </template>
                        </div>
                    </div>
                </div>
            </SectionCard>
        </div>
    </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from "vue";
import { PlusIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import BaseButton from "@/components/BaseButton.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import SectionCard from "@/components/SectionCard.vue";
import FilterBuilder from "@/components/Projects/Filters/FilterBuilder.vue";
import MessageContent from "@/components/Chat/Messages/MessageContent.vue";
import FormLinkedPicker from "@/components/Projects/Form/FormLinkedPicker.vue";
import FormPersonPicker from "@/components/Projects/Form/FormPersonPicker.vue";
import { formRowsLoader } from "@/composables/projects/formRowsLoader";
import { linkedTableId as linkedTableOf } from "@/utils/projects/forms";
import automationService from "@/services/automationService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { useUserStore } from "@/store/user";
import { useWorkspaceStore } from "@/store/workspaces";
import { extractErrorMessage } from "@/utils/errors";
import {
    automationReason,
    automationRunReason,
    automationWarningTexts,
} from "@/utils/projects/automationTexts.js";
import { fieldLabel } from "@/utils/projects/rows";
import { templateForEditor, templateForSave } from "@/utils/projects/automationTemplate.js";
import AutomationChanges from "./AutomationChanges.vue";
import AutomationHistory from "./AutomationHistory.vue";
import AutomationStateBadge from "./AutomationStateBadge.vue";

const props = defineProps({
    workspaceId: { type: String, required: true },
    tables: { type: Array, required: true },
    automation: { type: Object, required: true },
});

const emit = defineEmits(["close", "saved", "dirty"]);
const workspaceStore = useWorkspaceStore();
const userStore = useUserStore();
const id = useId();

const draft = reactive(JSON.parse(JSON.stringify(props.automation)));

draft.trigger_config = { field: "", to: [], ...(draft.trigger_config || {}) };
draft.conditions = draft.conditions || { flatFilters: [], groups: [] };

const tab = ref("builder");
const saving = ref(false);
// Turning on checks the warnings before it saves, so a second click must
// wait for the first to finish, or it would create the automation twice.
const turning = ref(false);
const message = ref("");
const messageInput = ref(null);
const insertOpen = ref(false);
const insertMenu = ref(null);
const channelQuery = ref("");
const channelResults = ref([]);
const channelsOpen = ref(false);
const channelType = ref("");
const channelUnavailable = ref(false);
const statusOptions = ref([]);
const linkedPicked = ref([]);
const filterReady = ref(false);
const filterKey = ref(0);
const rowQuery = ref("");
const rowResults = ref([]);
const rowsSearched = ref(false);
const testRow = ref(null);
const testResult = ref(null);
const testing = ref(false);
const sending = ref(false);
const sentTried = ref(false);
// What was last loaded or saved, taken once the message is shown, so that
// leaving can tell whether anything would be lost.
const savedEdits = ref(null);
// The filter builder reports its conditions on its own as it starts, so only
// a change after the user has worked in it counts as an edit.
const filterTouched = ref(false);
const conditionsEdited = ref(false);
const marked = ref({ field: "", text: "" });

const markedFields = {
    "automation.invalid_channel": "channel",
    "automation.invalid_template": "message",
    "automation.invalid_trigger": "trigger",
    "automation.no_receivers": "receivers",
};

const kept = {
    headers: workspaceStore.getTableHeaders,
    flat: workspaceStore.getSavedFlatFilters,
    groups: workspaceStore.getSavedGroups,
    status: workspaceStore.getStatusOptions,
};

const tabs = computed(() => [
    { id: "builder", label: t.value("projects.automations.builder") },
    { id: "history", label: t.value("projects.automations.history") },
    { id: "changes", label: t.value("projects.automations.changes") },
]);

const warningTexts = computed(() => automationWarningTexts(draft.warnings));

const table = computed(() => props.tables.find((tbl) => tbl.id === draft.scope_id));
const headers = computed(() => (table.value?.headers || []).filter((h) => h.name !== "id"));
const action = computed(() => draft.actions[0].config);

const tableOptions = computed(() =>
    props.tables.map((tbl) => ({ value: tbl.id, label: tableTitle(tbl) })),
);

const triggerOptions = computed(() => [
    { value: "row.created", label: t.value("projects.automations.trigger_created") },
    { value: "row.field_changed", label: t.value("projects.automations.trigger_field_changed") },
]);

const fieldOptions = computed(() =>
    headers.value
        .filter((h) => !h.formula && h.header_usage !== "calculations")
        .map((h) => ({ value: h.name, label: fieldLabel(h) })),
);

const triggerHeader = computed(() =>
    headers.value.find((h) => h.name === draft.trigger_config.field),
);

const valueOptions = computed(() => {
    const usage = triggerHeader.value?.header_usage;

    if (usage === "status") return statusOptions.value;

    if (usage === "bool") {
        return [
            { id: "1", name: t.value("projects.automations.ticked") },
            { id: "0", name: t.value("projects.automations.not_ticked") },
        ];
    }

    return [];
});

const dateTrigger = computed(
    () => String(triggerHeader.value?.header_type || "").toUpperCase() === "DATE",
);

const personTrigger = computed(
    () =>
        ["assignee", "default_assignee"].includes(triggerHeader.value?.header_usage) ||
        ["assignee", "created_by"].includes(triggerHeader.value?.name),
);

const linkedTableId = computed(() => {
    const header = triggerHeader.value;

    if (!header?.linked_id || header.header_usage === "status") return "";

    return linkedTableOf(header);
});

const loadLinkedRows = computed(() => formRowsLoader(props.workspaceId, linkedTableId.value));

const isDirect = computed(() => draft.actions[0].type === "chat.dm");

const actionOptions = computed(() => [
    { value: "chat.post", label: t.value("projects.automations.action_channel") },
    { value: "chat.dm", label: t.value("projects.automations.action_dm") },
]);

const personFieldOptions = computed(() => [
    { value: "", label: t.value("projects.automations.person_field_none") },
    ...headers.value
        .filter(
            (h) =>
                ["assignee", "default_assignee"].includes(h.header_usage) ||
                ["assignee", "created_by"].includes(h.name),
        )
        .map((h) => ({ value: h.name, label: fieldLabel(h) })),
]);

const hasReceivers = computed(() =>
    isDirect.value
        ? Boolean(action.value.person_field || action.value.user_ids?.length)
        : Boolean(action.value.channel_id),
);

const testWaitsFor = computed(() => {
    if (!testRow.value) return t.value("projects.automations.test_needs_row");

    if (hasReceivers.value) return "";

    return isDirect.value
        ? t.value("projects.automations.test_needs_receivers")
        : t.value("projects.automations.test_needs_channel");
});

const linkOnly = computed(() => !isDirect.value && channelType.value === "O");

const insertItems = computed(() => {
    const always = [
        { label: t.value("projects.automations.token_link"), token: "{{link}}" },
        { label: t.value("projects.automations.token_automation"), token: "{{automation}}" },
    ];

    if (linkOnly.value) return always;

    return [
        ...headers.value.map((h) => ({ label: fieldLabel(h), token: `{{${fieldLabel(h)}}}` })),
        ...always,
        { label: t.value("projects.automations.token_table"), token: "{{table}}" },
    ];
});

function tableTitle(tbl) {
    return tbl.display_name?.Valid && tbl.display_name.String?.trim()
        ? tbl.display_name.String
        : tbl.name;
}

function showError(error) {
    const text = extractErrorMessage(error);
    const field = markedFields[error?.response?.data?.id];

    useAlertStore().showError(text);
    if (field) marked.value = { field, text };
}

function unmark(...fields) {
    if (fields.includes(marked.value.field)) marked.value = { field: "", text: "" };
}

function setActionType(type) {
    if (type === draft.actions[0].type) return;

    const template = action.value.template;
    const config =
        type === "chat.dm"
            ? { person_field: "", user_ids: [], template }
            : { channel_id: "", template };

    draft.actions[0] = { type, config };
    channelQuery.value = "";
    channelType.value = "";
}

function setTriggerField(field) {
    if (field === draft.trigger_config.field) return;

    draft.trigger_config.field = field;
    draft.trigger_config.to = [];
    linkedPicked.value = [];
}

function setConditions(conditions) {
    draft.conditions = conditions;
    if (filterTouched.value) conditionsEdited.value = true;
}

function edits() {
    const { template: _template, ...config } = action.value;

    return JSON.stringify({
        name: draft.name,
        scope: draft.scope_id,
        trigger: draft.trigger_type,
        config: draft.trigger_type === "row.field_changed" ? draft.trigger_config : {},
        action: draft.actions[0].type,
        receivers: config,
        message: message.value,
    });
}

const isDirty = computed(
    () => savedEdits.value !== null && (conditionsEdited.value || edits() !== savedEdits.value),
);

function setTypedValues(text) {
    draft.trigger_config.to = text
        .split(",")
        .map((v) => v.trim())
        .filter(Boolean);
}

async function loadTable() {
    filterReady.value = false;
    if (!table.value) return;

    workspaceStore.setTableHeaders(table.value.headers || []);
    workspaceStore.setSavedFlatFilters(draft.conditions.flatFilters || []);
    workspaceStore.setSavedGroups(draft.conditions.groups || []);
    message.value = templateForEditor(
        action.value.template,
        headers.value,
        t.value("projects.automations.deleted_field_token"),
    );
    if (savedEdits.value === null) savedEdits.value = edits();

    try {
        const res = await workspaceService.getTableStatusTypes(props.workspaceId, draft.scope_id);

        statusOptions.value = (res.data?.options || []).map((o) => ({ id: o.id, name: o.name }));
        workspaceStore.setStatusOptions(statusOptions.value);
    } catch {
        statusOptions.value = [];
    }

    filterKey.value++;
    filterReady.value = true;
}

function pickLinked(items) {
    linkedPicked.value = items;
    draft.trigger_config.to = items.map((item) => item.id);
}

async function loadLinkedPicked() {
    linkedPicked.value = [];
    const ids = draft.trigger_config.to || [];

    if (!linkedTableId.value || !ids.length) return;

    try {
        const res = await workspaceService.getLinkedRecordsLite(
            props.workspaceId,
            linkedTableId.value,
            { ids: ids.join(",") },
        );
        const names = new Map((res.data || []).map((item) => [String(item.id), item.name]));

        linkedPicked.value = ids.map((value) => ({
            id: value,
            name: names.get(value) || t.value("projects.automations.value_unavailable"),
        }));
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

async function searchChannels() {
    try {
        const res = await automationService.channels(props.workspaceId, channelQuery.value);

        channelResults.value = res.data || [];
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

function pickChannel(ch) {
    action.value.channel_id = ch.id;
    channelType.value = ch.type;
    channelQuery.value = ch.name;
    channelUnavailable.value = false;
    channelsOpen.value = false;
}

async function insert(token) {
    insertOpen.value = false;
    const el = messageInput.value;
    const at = el ? el.selectionStart : message.value.length;

    message.value = message.value.slice(0, at) + token + message.value.slice(at);
    await nextTick();
    el?.focus();
    el?.setSelectionRange(at + token.length, at + token.length);
}

function closeInsert(event) {
    const outside = event.type === "pointerdown" && !insertMenu.value?.contains(event.target);

    if (outside || event.key === "Escape") insertOpen.value = false;
}

let rowSearch = 0;

async function searchRows() {
    const seq = ++rowSearch;

    try {
        const res = await workspaceService.getLinkedRecordsLite(props.workspaceId, draft.scope_id, {
            q: rowQuery.value.trim(),
            limit: 10,
        });

        if (seq !== rowSearch) return;

        rowResults.value = res.data || [];
        rowsSearched.value = true;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

function payload() {
    action.value.template = templateForSave(message.value, headers.value);

    return {
        ...draft,
        trigger_config:
            draft.trigger_type === "row.field_changed"
                ? { field: draft.trigger_config.field, to: draft.trigger_config.to }
                : {},
    };
}

async function save() {
    saving.value = true;

    try {
        const res = await automationService.save(props.workspaceId, payload());

        applySaved(res.data);
        emit("saved", res.data);
        useAlertStore().showSuccess(t.value("projects.automations.saved"));

        return true;
    } catch (error) {
        showError(error);

        return false;
    } finally {
        saving.value = false;
    }
}

function applySaved(saved) {
    Object.assign(draft, { warnings: [] }, saved);
    savedEdits.value = edits();
    conditionsEdited.value = false;
}

async function warnedTurnOn() {
    try {
        const res = await automationService.check(props.workspaceId, payload());
        const texts = automationWarningTexts(res.data.warnings);

        if (!texts.length) return true;

        return window.confirm(
            [...texts, t.value("projects.automations.turn_on_confirm")].join("\n\n"),
        );
    } catch (error) {
        showError(error);

        return false;
    }
}

async function toggleState() {
    if (turning.value) return;

    turning.value = true;

    try {
        await turnOnOrPause();
    } finally {
        turning.value = false;
    }
}

async function turnOnOrPause() {
    if (draft.state !== "on" && !(await warnedTurnOn())) return;
    if (draft.state !== "on" && !(await save())) return;

    saving.value = true;

    try {
        const res = await automationService.setState(
            props.workspaceId,
            draft.id,
            draft.state === "on" ? "paused" : "on",
        );

        applySaved(res.data);
        emit("saved", res.data);
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    } finally {
        saving.value = false;
    }
}

async function takeOver() {
    if (!window.confirm(t.value("projects.automations.take_over_confirm", { name: draft.name }))) {
        return;
    }

    saving.value = true;

    try {
        const res = await automationService.takeOver(props.workspaceId, draft.id);

        applySaved(res.data);
        emit("saved", res.data);
        useAlertStore().showSuccess(t.value("projects.automations.taken_over"));
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    } finally {
        saving.value = false;
    }
}

async function sendTest() {
    const channel = channelQuery.value || action.value.channel_id;
    const confirmText = isDirect.value
        ? t.value("projects.automations.send_test_confirm_dm")
        : t.value("projects.automations.send_test_confirm", { channel });

    if (!window.confirm(confirmText)) return;
    if (!(await save())) return;

    sending.value = true;
    sentTried.value = true;
    testResult.value = null;

    try {
        const res = await automationService.test(
            props.workspaceId,
            payload(),
            testRow.value.id,
            true,
        );

        testResult.value = res.data;
    } catch (error) {
        showError(error);
    } finally {
        sending.value = false;
    }
}

async function runTest() {
    testing.value = true;
    sentTried.value = false;
    testResult.value = null;

    try {
        const res = await automationService.test(props.workspaceId, payload(), testRow.value.id);

        testResult.value = res.data;
    } catch (error) {
        showError(error);
    } finally {
        testing.value = false;
    }
}

watch(isDirty, (dirty) => emit("dirty", dirty));
watch(message, () => unmark("message"));
watch([channelQuery, () => action.value.channel_id], () => unmark("channel"));
watch(
    () => draft.trigger_config,
    () => unmark("trigger"),
    { deep: true },
);
watch(
    () => [action.value.person_field, action.value.user_ids],
    () => unmark("receivers"),
    { deep: true },
);
watch(
    () => draft.actions[0].type,
    () => unmark("channel", "receivers"),
);
watch(() => draft.scope_id, loadTable);
watch(linkedTableId, loadLinkedPicked);
watch(
    () => props.tables.length,
    () => {
        if (!filterReady.value) loadTable();
    },
);

onMounted(async () => {
    document.addEventListener("pointerdown", closeInsert);
    document.addEventListener("keydown", closeInsert);
    loadTable();
    loadLinkedPicked();
    searchRows();

    const res = await automationService.channels(props.workspaceId, "").catch(() => null);

    channelResults.value = res?.data || [];

    const picked =
        channelResults.value.find((ch) => ch.id === action.value.channel_id) ||
        (await savedChannel(action.value.channel_id));

    channelQuery.value = picked?.name || "";
    channelType.value = picked?.type || props.automation.channel_type || "";
});

// The channel list stops at its first few channels, and an admin is not a
// member of another owner's channel, so the saved one is asked for by id.
async function savedChannel(channelId) {
    if (!channelId) return null;

    const res = await automationService.channel(channelId).catch(() => null);
    const channel = res?.data;

    if (!channel || channel.deleted) {
        channelUnavailable.value = true;

        return null;
    }

    return { id: channel.id, name: channel.displayname || channel.name, type: channel.type };
}

onBeforeUnmount(() => {
    document.removeEventListener("pointerdown", closeInsert);
    document.removeEventListener("keydown", closeInsert);
    workspaceStore.setTableHeaders(kept.headers);
    workspaceStore.setSavedFlatFilters(kept.flat);
    workspaceStore.setSavedGroups(kept.groups);
    workspaceStore.setStatusOptions(kept.status);
});
</script>
