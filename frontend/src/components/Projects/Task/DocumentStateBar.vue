<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div
        v-if="shown"
        class="mx-5 mt-4 flex items-center gap-3 rounded-md bg-gray-50 px-3 py-2 text-sm"
        data-test="document-state"
    >
        <template v-if="state.kind === 'document'">
            <span
                class="inline-flex items-center rounded-md px-2 py-1 text-xs font-medium ring-1 ring-inset"
                :class="badgeClass"
            >
                {{ t(`projects.document.${state.state}`) }}
            </span>
            <span v-if="closed" class="flex-1 text-gray-500">
                {{ t("projects.document.closed") }}
                <span v-if="state.amended_from" data-test="document-amended-from">
                    {{ t("projects.document.amended_from", { name: state.amended_from.name }) }}
                </span>
                <span v-if="state.amended_by?.length" data-test="document-amended-by">
                    {{
                        t("projects.document.amended_as", {
                            name: state.amended_by.map((d) => d.name).join(", "),
                        })
                    }}
                </span>
            </span>
            <span v-else-if="state.amended_from" class="flex-1 text-gray-500">
                <span data-test="document-amended-from">
                    {{ t("projects.document.amended_from", { name: state.amended_from.name }) }}
                </span>
            </span>
            <span v-else class="flex-1" />
            <button
                v-if="canEdit && state.state === 'draft'"
                type="button"
                class="rounded-md bg-indigo-600 px-3 py-1.5 text-sm font-semibold text-white shadow-sm hover:bg-indigo-500 disabled:opacity-50"
                :disabled="busy"
                data-test="document-submit"
                @click="confirming = 'submit'"
            >
                {{ t("projects.document.submit") }}
            </button>
            <button
                v-if="canEdit && state.state === 'submitted'"
                type="button"
                class="rounded-md bg-white px-3 py-1.5 text-sm font-semibold text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 hover:bg-gray-50 disabled:opacity-50"
                :disabled="busy"
                data-test="document-cancel"
                @click="confirming = 'cancel'"
            >
                {{ t("projects.document.cancel") }}
            </button>
            <button
                v-if="canEdit && state.state === 'cancelled'"
                type="button"
                class="rounded-md bg-indigo-600 px-3 py-1.5 text-sm font-semibold text-white shadow-sm hover:bg-indigo-500 disabled:opacity-50"
                :disabled="busy"
                data-test="document-amend"
                @click="confirming = 'amend'"
            >
                {{ t("projects.document.amend") }}
            </button>
        </template>
        <span v-else class="text-gray-500">
            {{ t(`projects.document.line_${state.state}`) }}
        </span>

        <ConfirmDialog
            :open="confirming !== ''"
            :title="t(`projects.document.${confirming || 'submit'}_title`)"
            :message="t(`projects.document.${confirming || 'submit'}_message`)"
            :confirm-label="t(`projects.document.${confirming || 'submit'}`)"
            @confirm="move"
            @close="confirming = ''"
        />
    </div>
</template>

<script setup>
import { computed, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import appService from "@/services/appService";
import { useAlertStore } from "@/store/alerts";
import { useSettingsStore } from "@/store/settings";
import { extractErrorMessage } from "@/utils/errors";
import ConfirmDialog from "@/components/ConfirmDialog.vue";

const props = defineProps({
    workspaceId: { type: String, default: "" },
    tableId: { type: String, default: "" },
    taskId: { type: String, default: "" },
    canEdit: { type: Boolean, default: false },
});

const emit = defineEmits(["update:closed"]);

const settingsStore = useSettingsStore();
const state = ref({ kind: "" });
const busy = ref(false);
const confirming = ref("");

const closed = computed(() => !!state.value.state && state.value.state !== "draft");

// A line of a draft, or of no document yet, shows nothing.
const shown = computed(
    () => state.value.kind === "document" || (state.value.kind === "line" && closed.value),
);

const badgeClass = computed(
    () =>
        ({
            draft: "bg-gray-50 text-gray-600 ring-gray-500/10",
            submitted: "bg-green-50 text-green-700 ring-green-600/20",
            cancelled: "bg-red-50 text-red-700 ring-red-600/10",
        })[state.value.state],
);

watch(closed, (value) => emit("update:closed", value), { immediate: true });

const load = async () => {
    state.value = { kind: "" };
    if (!settingsStore.isAppBuilderAvailable || !props.taskId || !props.tableId) {
        return;
    }

    const asked = props.taskId;

    try {
        const { data } = await appService.getDocumentState(props.workspaceId, props.tableId, asked);

        if (asked === props.taskId) {
            state.value = data || { kind: "" };
        }
    } catch {
        state.value = { kind: "" };
    }
};

watch(() => [props.workspaceId, props.tableId, props.taskId], load, { immediate: true });

const move = async () => {
    const how = confirming.value;

    confirming.value = "";
    busy.value = true;

    try {
        if (how === "amend") {
            const { data } = await appService.amendDocument(
                props.workspaceId,
                props.tableId,
                props.taskId,
            );

            useAlertStore().showSuccess(
                t.value("projects.document.amended_done", { name: data.name }),
            );
            await load();

            return;
        }

        const { data } = await appService.moveDocument(
            props.workspaceId,
            props.tableId,
            props.taskId,
            how,
        );

        state.value = data;
    } catch (error) {
        useAlertStore().showError(extractErrorMessage(error));
        await load();
    } finally {
        busy.value = false;
    }
};
</script>
