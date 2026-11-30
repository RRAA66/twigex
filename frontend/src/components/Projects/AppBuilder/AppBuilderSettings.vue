<!-- Copyright (c) 2022 Twigex, SIA. -->
<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<template>
    <div class="min-h-0 flex-1 overflow-y-auto bg-gray-50 p-6">
        <div class="max-w-lg space-y-4 rounded-lg border border-gray-200 bg-white p-6 shadow-sm">
            <div>
                <label :for="`${id}-name`" class="block text-sm font-medium text-gray-900">
                    {{ t("projects.app_builder.settings.name") }}
                </label>
                <input
                    :id="`${id}-name`"
                    :value="app.name"
                    type="text"
                    :class="inputClass"
                    :placeholder="t('projects.app_builder.app_name_placeholder')"
                    @input="emit('update', { name: $event.target.value })"
                />
            </div>

            <div>
                <label :for="`${id}-description`" class="block text-sm font-medium text-gray-900">
                    {{ t("projects.app_builder.settings.description") }}
                </label>
                <textarea
                    :id="`${id}-description`"
                    :value="app.description"
                    rows="3"
                    :class="[inputClass, 'resize-none']"
                    :placeholder="t('projects.app_builder.settings.description_placeholder')"
                    @input="emit('update', { description: $event.target.value })"
                />
            </div>

            <h3
                class="border-b border-gray-100 pb-2 pt-2 text-xs font-semibold uppercase tracking-wide text-gray-500"
            >
                {{ t("projects.app_builder.settings.look") }}
            </h3>

            <div>
                <label :for="`${id}-accent`" class="block text-sm font-medium text-gray-900">
                    {{ t("projects.app_builder.settings.accent_color") }}
                </label>
                <input
                    :id="`${id}-accent`"
                    :value="app.accent_color"
                    type="color"
                    class="mt-1 h-8 w-24 cursor-pointer rounded border border-gray-200 p-0.5"
                    @input="emit('update', { accent_color: $event.target.value })"
                />
            </div>

            <template v-if="app.id">
                <FormViewImageInput
                    :label="t('projects.app_builder.settings.cover_image')"
                    :alt="t('projects.app_builder.settings.cover_image')"
                    :src="formImageUrl(workspaceId, app.cover_image)"
                    @pick="emit('setImage', 'cover', $event)"
                    @remove="emit('setImage', 'cover', null)"
                />
                <FormViewImageInput
                    :label="t('projects.app_builder.settings.logo')"
                    :alt="t('projects.app_builder.settings.logo')"
                    :src="formImageUrl(workspaceId, app.logo)"
                    contain
                    @pick="emit('setImage', 'logo', $event)"
                    @remove="emit('setImage', 'logo', null)"
                />
            </template>
            <p v-else class="text-xs text-gray-500">
                {{ t("projects.app_builder.settings.images_after_save") }}
            </p>

            <h3
                class="border-b border-gray-100 pb-2 pt-2 text-xs font-semibold uppercase tracking-wide text-gray-500"
            >
                {{ t("projects.app_builder.settings.after_submit") }}
            </h3>

            <div>
                <label :for="`${id}-thanks`" class="block text-sm font-medium text-gray-900">
                    {{ t("projects.app_builder.settings.success_message") }}
                </label>
                <textarea
                    :id="`${id}-thanks`"
                    :value="app.success_message"
                    rows="2"
                    :aria-describedby="`${id}-thanks-hint`"
                    :class="[inputClass, 'resize-none']"
                    :placeholder="t('projects.app_builder.settings.success_message_placeholder')"
                    @input="emit('update', { success_message: $event.target.value })"
                />
                <p :id="`${id}-thanks-hint`" class="mt-1 text-xs text-gray-500">
                    {{ t("projects.app_builder.settings.success_message_desc") }}
                </p>
            </div>
        </div>
    </div>
</template>

<script setup>
import { useId } from "vue";
import { t } from "@/i18n/index.js";
import { formImageUrl } from "@/utils/projects/forms";
import FormViewImageInput from "@/components/Projects/Form/FormViewImageInput.vue";

defineProps({
    app: {
        type: Object,
        required: true,
    },
    workspaceId: { type: String, default: "" },
});

const emit = defineEmits(["update", "setImage"]);

const id = useId();

const inputClass =
    "mt-1 block w-full rounded-md border-0 py-1.5 text-sm text-gray-900 shadow-sm ring-1 ring-inset ring-gray-300 placeholder:text-gray-400 focus:ring-2 focus:ring-inset focus:ring-indigo-600";
</script>
