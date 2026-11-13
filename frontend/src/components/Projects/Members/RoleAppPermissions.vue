<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <div class="mt-8 mb-6">
        <h3 class="text-sm font-semibold text-gray-900 mb-1">
            {{ t("projects.create_role.apps.title") }}
        </h3>
        <p class="text-xs text-gray-500 mb-4">
            {{ t("projects.create_role.apps.description") }}
        </p>

        <div class="flex gap-3 mb-5">
            <button
                type="button"
                :aria-pressed="!custom"
                @click="setCustom(false)"
                :class="[
                    'px-3 py-1.5 rounded-md text-sm font-medium border transition-colors',
                    !custom
                        ? 'bg-indigo-600 text-white border-indigo-600'
                        : 'bg-white text-gray-700 border-gray-300 hover:bg-gray-50',
                ]"
            >
                {{ t("projects.create_role.apps.all_apps") }}
            </button>
            <button
                type="button"
                :aria-pressed="custom"
                @click="setCustom(true)"
                :class="[
                    'px-3 py-1.5 rounded-md text-sm font-medium border transition-colors',
                    custom
                        ? 'bg-indigo-600 text-white border-indigo-600'
                        : 'bg-white text-gray-700 border-gray-300 hover:bg-gray-50',
                ]"
            >
                {{ t("projects.create_role.apps.custom") }}
            </button>
        </div>

        <div v-if="custom" class="overflow-x-auto rounded-md border border-gray-200">
            <table class="min-w-full text-sm">
                <thead class="bg-gray-50 border-b border-gray-200">
                    <tr>
                        <th
                            class="py-2 pl-3 pr-4 text-left text-xs font-semibold text-gray-500 uppercase tracking-wider min-w-[140px]"
                        >
                            {{ t("projects.create_role.apps.app_header") }}
                        </th>
                        <th
                            v-for="column in columns"
                            :key="column.key"
                            class="px-3 py-2 text-center text-xs font-semibold text-gray-500 uppercase tracking-wider"
                        >
                            {{ column.label }}
                        </th>
                    </tr>
                </thead>
                <tbody class="divide-y divide-gray-100 bg-white">
                    <tr v-for="app in apps" :key="app.id" class="hover:bg-gray-50">
                        <td class="py-2 pl-3 pr-4 whitespace-nowrap">
                            <span
                                class="font-medium text-gray-900 text-sm truncate max-w-[240px] block"
                                :title="app.name"
                                >{{ app.name }}</span
                            >
                        </td>
                        <td class="px-3 py-2 text-center">
                            <input
                                type="checkbox"
                                :aria-label="controlLabel(columns[0].label, app)"
                                :checked="hasAppPerm(modelValue, app.id, 'view')"
                                @change="
                                    update(setAppView(modelValue, app.id, $event.target.checked))
                                "
                                class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
                            />
                        </td>
                        <td class="px-3 py-2 text-center">
                            <select
                                :aria-label="controlLabel(columns[1].label, app)"
                                :value="appPermLevel(modelValue, app.id)"
                                :disabled="!hasAppPerm(modelValue, app.id, 'view')"
                                @change="
                                    update(
                                        setAppPermLevel(
                                            modelValue,
                                            app.id,
                                            Number($event.target.value),
                                        ),
                                    )
                                "
                                class="rounded-md border-gray-300 py-1 pl-2 pr-7 text-sm focus:border-indigo-600 focus:ring-indigo-600 disabled:opacity-30"
                            >
                                <option v-for="level in levels" :key="level" :value="level">
                                    {{ level }}
                                </option>
                            </select>
                        </td>
                        <td
                            v-for="action in actions"
                            :key="action.value"
                            class="px-3 py-2 text-center"
                        >
                            <input
                                type="checkbox"
                                :aria-label="controlLabel(action.label, app)"
                                :checked="hasAppPerm(modelValue, app.id, action.value)"
                                :disabled="!hasAppPerm(modelValue, app.id, 'view')"
                                @change="
                                    update(
                                        setAppAction(
                                            modelValue,
                                            app.id,
                                            action.value,
                                            $event.target.checked,
                                        ),
                                    )
                                "
                                class="h-4 w-4 rounded border-gray-300 text-indigo-600 focus:ring-indigo-600 disabled:opacity-30"
                            />
                        </td>
                    </tr>
                </tbody>
                <tbody v-if="apps.length === 0">
                    <tr>
                        <td
                            :colspan="columns.length + 1"
                            class="py-4 text-center text-sm text-gray-400"
                        >
                            {{ t("projects.create_role.apps.no_apps") }}
                        </td>
                    </tr>
                </tbody>
            </table>
        </div>
    </div>
</template>

<script setup>
import { computed } from "vue";
import { t } from "@/i18n/index.js";
import {
    MAX_APP_PERM_LEVEL,
    appPermLevel,
    customAppPerms,
    hasAppPerm,
    setAppAction,
    setAppPermLevel,
    setAppView,
} from "@/utils/projects/roleAppPermissions";

const props = defineProps({
    apps: { type: Array, required: true },
    modelValue: { type: Array, required: true },
    custom: { type: Boolean, required: true },
});

const emit = defineEmits(["update:modelValue", "update:custom"]);

const levels = Array.from({ length: MAX_APP_PERM_LEVEL + 1 }, (_, i) => i);

const actions = computed(() => [
    {
        value: "view_submissions",
        label: t.value("projects.create_role.apps.action.view_submissions"),
    },
]);

const columns = computed(() => [
    { key: "view", label: t.value("projects.create_role.apps.action.view") },
    { key: "level", label: t.value("projects.create_role.apps.action.level") },
    ...actions.value.map((a) => ({ key: a.value, label: a.label })),
]);

function controlLabel(action, app) {
    return t.value("projects.create_role.apps.control_label", { action, app: app.name });
}

function update(perms) {
    emit("update:modelValue", perms);
}

function setCustom(enabled) {
    if (enabled === props.custom) {
        return;
    }

    emit("update:custom", enabled);
    update(enabled ? customAppPerms(props.apps) : []);
}
</script>
