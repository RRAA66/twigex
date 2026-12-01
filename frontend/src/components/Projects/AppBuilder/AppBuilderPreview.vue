<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="min-h-0 flex-1 overflow-y-auto bg-gray-50 p-6">
        <div class="mx-auto max-w-4xl">
            <AppFill
                :draft="draft"
                :token="app.public_token || ''"
                preview
                @resize-column="resizeColumn"
            />
        </div>
    </div>
</template>

<script setup>
import { computed } from "vue";
import { appDraft } from "@/composables/projects/useAppBuilder";
import AppFill from "@/components/Projects/AppBuilder/AppFill.vue";

const props = defineProps({
    app: { type: Object, required: true },
    workspaceId: { type: String, required: true },
    members: { type: Array, default: () => [] },
    tables: { type: Array, default: () => [] },
    savedSectionIds: { type: Array, default: () => [] },
});

const emit = defineEmits(["updateField"]);

const draft = computed(() =>
    appDraft(props.app, props.workspaceId, props.members, props.tables, props.savedSectionIds),
);

function resizeColumn(sectionId, fieldName, width) {
    emit("updateField", sectionId, fieldName, { columnWidthPx: width });
}
</script>
