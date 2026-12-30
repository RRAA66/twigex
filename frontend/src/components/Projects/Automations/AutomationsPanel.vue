<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div>
        <AutomationBuilder
            v-if="editing"
            :workspace-id="workspaceId"
            :tables="tables"
            :automation="editing"
            @close="leaveBuilder"
            @saved="onSaved"
            @dirty="builderDirty = $event"
        />

        <div v-else class="space-y-4">
            <DataTable
                :columns="columns"
                :items="items"
                :loading="loading"
                :total-items="total"
                :current-page="currentPage"
                :items-per-page="limit"
                @update:current-page="goToPage"
            >
                <template #toolbar>
                    <div class="flex flex-wrap items-end justify-between gap-4">
                        <div>
                            <h2 class="text-sm font-semibold text-gray-900">
                                {{ t("projects.automations.title") }}
                            </h2>
                            <p class="mt-1 text-sm text-gray-500">
                                {{ t("projects.automations.description") }}
                            </p>
                        </div>
                        <div class="flex items-center gap-3">
                            <BaseSelect
                                class="w-48"
                                :model-value="tableFilter"
                                :options="tableOptions"
                                :label="t('projects.automations.table')"
                                hide-label
                                @update:model-value="setTableFilter"
                            />
                            <BaseButton size="small" :prepend-icon="PlusIcon" @click="startNew">
                                {{ t("projects.automations.new") }}
                            </BaseButton>
                        </div>
                    </div>
                </template>

                <template #empty>
                    {{ t("projects.automations.empty") }}
                </template>

                <template #name="{ item }">
                    <button
                        type="button"
                        class="text-left font-medium text-gray-900 hover:text-indigo-600"
                        @click="open(item)"
                    >
                        {{ item.name }}
                    </button>
                </template>

                <template #table_name="{ item }">
                    <span v-if="item.table_deleted" class="text-gray-500">
                        {{ t("projects.automations.table_deleted") }}
                    </span>
                    <template v-else>{{ item.table_name }}</template>
                </template>

                <template #trigger="{ item }">
                    {{ triggerLabel(item) }}
                </template>

                <template #state="{ item }">
                    <AutomationStateBadge
                        :state="item.state"
                        :title="
                            item.paused_reason ? automationReason(item.paused_reason) : undefined
                        "
                    />
                </template>

                <template #last_run="{ item }">
                    <div v-if="item.last_run_at" class="flex items-center gap-x-2">
                        <AutomationStateBadge :state="item.last_run_status" />
                        <span>{{ getDateAndTime(item.last_run_at) }}</span>
                    </div>
                    <span v-else class="text-gray-400">—</span>
                </template>

                <template #runs_24h="{ item }">
                    <span class="whitespace-nowrap">
                        {{ item.runs_24h }}
                        <span v-if="item.failed_24h" class="text-red-600">
                            ·
                            {{ t("projects.automations.runs_failed", { count: item.failed_24h }) }}
                        </span>
                        <span v-if="item.skipped_24h" class="text-amber-700">
                            ·
                            {{
                                t("projects.automations.runs_skipped", { count: item.skipped_24h })
                            }}
                        </span>
                    </span>
                </template>

                <template #actions="{ item }">
                    <div class="flex items-center justify-end gap-x-4 font-medium">
                        <button
                            type="button"
                            class="text-indigo-600 hover:text-indigo-500"
                            @click="toggle(item)"
                        >
                            {{
                                item.state === "on"
                                    ? t("projects.automations.pause")
                                    : t("projects.automations.turn_on")
                            }}
                        </button>
                        <button
                            type="button"
                            class="text-red-600 hover:text-red-500"
                            @click="remove(item)"
                        >
                            {{ t("projects.automations.delete") }}
                        </button>
                    </div>
                </template>
            </DataTable>

            <p class="text-sm text-gray-500">
                {{ t("projects.automations.count", { count: total }) }}
            </p>
        </div>

        <ConfirmDialog
            :open="!!answerLeave"
            :title="t('projects.automations.unsaved_title')"
            :message="t('projects.automations.unsaved_message')"
            :confirm-label="t('projects.automations.unsaved_leave')"
            @confirm="answerLeave(true)"
            @close="answerLeave(false)"
        />
    </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from "vue-router";
import { PlusIcon } from "@heroicons/vue/20/solid";
import { t } from "@/i18n/index.js";
import BaseButton from "@/components/BaseButton.vue";
import BaseSelect from "@/components/BaseSelect.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import DataTable from "@/components/DataTable.vue";
import { useLeaveGuard } from "@/composables/projects/useLeaveGuard";
import useDateOperations from "@/composables/useDateOperations.js";
import automationService from "@/services/automationService";
import workspaceService from "@/services/workspaceService";
import { useAlertStore } from "@/store/alerts";
import { extractErrorMessage } from "@/utils/errors";
import { automationReason, automationWarningTexts } from "@/utils/projects/automationTexts.js";
import AutomationBuilder from "./AutomationBuilder.vue";
import AutomationStateBadge from "./AutomationStateBadge.vue";

const props = defineProps({
    workspaceId: { type: String, required: true },
});

const route = useRoute();
const router = useRouter();
const { getDateAndTime } = useDateOperations();
const limit = 20;
const NEW_AUTOMATION = "new";

const tables = ref([]);
const items = ref([]);
const total = ref(0);
const offset = ref(0);
const loading = ref(false);
const editing = ref(null);
const builderDirty = ref(false);

const { answerLeave, confirmLeave, warnBeforeUnload } = useLeaveGuard(
    computed(() => Boolean(editing.value) && builderDirty.value),
);

const tableFilter = computed(() => route.query.table || "");
const currentPage = computed(() => Math.floor(offset.value / limit) + 1);

const tableOptions = computed(() => [
    { value: "", label: t.value("projects.automations.all_tables") },
    ...tables.value.map((table) => ({ value: table.id, label: tableTitle(table) })),
]);

const columns = computed(() => [
    { key: "name", label: t.value("projects.automations.name") },
    { key: "table_name", label: t.value("projects.automations.table") },
    { key: "trigger", label: t.value("projects.automations.trigger") },
    { key: "state", label: t.value("projects.automations.state") },
    { key: "owner_name", label: t.value("projects.automations.owner") },
    { key: "last_run", label: t.value("projects.automations.last_run") },
    { key: "runs_24h", label: t.value("projects.automations.runs_24h"), align: "right" },
    { key: "actions", label: t.value("data_table.actions"), srOnly: true, align: "right" },
]);

function tableTitle(table) {
    return table.display_name?.Valid && table.display_name.String?.trim()
        ? table.display_name.String
        : table.name;
}

function triggerLabel(item) {
    return item.trigger_type === "row.created"
        ? t.value("projects.automations.trigger_created")
        : t.value("projects.automations.trigger_field_changed");
}

async function load() {
    loading.value = true;

    try {
        const res = await automationService.list(props.workspaceId, {
            table: tableFilter.value,
            offset: offset.value,
            limit,
        });

        items.value = res.data.items || [];
        total.value = res.data.total || 0;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    } finally {
        loading.value = false;
    }
}

function setTableFilter(table) {
    offset.value = 0;
    router.replace({ query: { ...route.query, table: table || undefined } });
}

function goToPage(page) {
    offset.value = (page - 1) * limit;
    load();
}

function startNew() {
    router.push({ query: { ...route.query, automation: NEW_AUTOMATION } });
}

function newDraft() {
    editing.value = {
        name: "",
        scope_type: "table",
        scope_id: tableFilter.value || tables.value[0]?.id || "",
        trigger_type: "row.created",
        trigger_config: {},
        conditions: { flatFilters: [], groups: [] },
        actions: [{ type: "chat.post", config: { channel_id: "", template: "" } }],
        state: "draft",
    };
}

function open(item) {
    router.push({ query: { ...route.query, automation: item.id } });
}

async function leaveBuilder() {
    if (await confirmLeave()) closeBuilder();
}

function closeBuilder() {
    editing.value = null;
    builderDirty.value = false;
    if (route.query.automation) {
        router.replace({ query: { ...route.query, automation: undefined } });
    }

    load();
}

// The address names the open automation, so a reload or a link opens it.
function openFromAddress(id) {
    if (!id) {
        if (editing.value) closeBuilder();

        return;
    }

    if (id === NEW_AUTOMATION) {
        if (!editing.value || editing.value.id) newDraft();

        return;
    }

    if (editing.value?.id !== id) openLinked(id);
}

async function openLinked(id) {
    if (!id) return;

    try {
        const res = await automationService.get(props.workspaceId, id);

        editing.value = res.data;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

function onSaved(saved) {
    editing.value = saved;
    if (route.query.automation !== saved.id) {
        router.replace({ query: { ...route.query, automation: saved.id } });
    }
}

async function confirmWarnings(item) {
    const res = await automationService.get(props.workspaceId, item.id);
    const texts = automationWarningTexts(res.data.warnings);

    if (!texts.length) return true;

    return window.confirm([...texts, t.value("projects.automations.turn_on_confirm")].join("\n\n"));
}

async function toggle(item) {
    try {
        if (item.state !== "on" && !(await confirmWarnings(item))) return;

        await automationService.setState(
            props.workspaceId,
            item.id,
            item.state === "on" ? "paused" : "on",
        );
        load();
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

async function remove(item) {
    if (!window.confirm(t.value("projects.automations.delete_confirm", { name: item.name }))) {
        return;
    }

    try {
        await automationService.remove(props.workspaceId, item.id);
        load();
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }
}

watch(tableFilter, load);
watch(() => route.query.automation, openFromAddress);

onBeforeRouteLeave(confirmLeave);

// A new automation moving to its own id once saved stays where it is.
onBeforeRouteUpdate((to, from) => {
    const shown = editing.value?.id;
    const stays =
        to.path === from.path &&
        (to.query.automation === from.query.automation ||
            (Boolean(shown) && to.query.automation === shown));

    return stays || confirmLeave();
});

onMounted(async () => {
    window.addEventListener("beforeunload", warnBeforeUnload);
    load();

    try {
        const res = await workspaceService.getWorkspaceTables(props.workspaceId, "nav");

        tables.value = (res.data || []).filter((table) => !table.linked && !table.single_select);
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
    }

    // A new automation starts on the first table, so the tables come first.
    openFromAddress(route.query.automation);
});

onBeforeUnmount(() => window.removeEventListener("beforeunload", warnBeforeUnload));
</script>
