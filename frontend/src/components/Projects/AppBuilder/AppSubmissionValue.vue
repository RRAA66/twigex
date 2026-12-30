<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <span v-if="isFiles" class="flex flex-wrap gap-1">
        <button
            v-for="file in value"
            :key="file.id"
            type="button"
            class="flex h-6 max-w-xs items-center gap-x-1 rounded bg-gray-100 px-1.5 text-xs text-gray-700 ring-1 ring-inset ring-gray-300 hover:bg-gray-200"
            :title="getFileName(file)"
            @click.stop="emit('openFile', file, value)"
        >
            <component
                :is="fileTypeOf(file).icon"
                :class="['h-3.5 w-3.5 shrink-0', fileTypeOf(file).color]"
                aria-hidden="true"
            />
            <span class="truncate">{{ getFileName(file) }}</span>
        </button>
    </span>

    <span v-else-if="isMasterLink && value" class="block max-w-xs truncate text-gray-900">
        {{ masterLinkText }}
    </span>

    <FormSubmissionValue
        v-else-if="value?.color || (isOption && value?.id)"
        :field="{
            ...header,
            linked_id: header.linked_id || header.header_name,
            single_select: true,
        }"
        :value="value"
    />

    <span v-else-if="Array.isArray(value)" class="flex flex-wrap gap-1">
        <component
            :is="opensLinked(item, linkTable) ? 'button' : 'span'"
            v-for="item in value"
            :key="item.id || item"
            :type="opensLinked(item, linkTable) ? 'button' : undefined"
            :class="[CHIP, opensLinked(item, linkTable) ? CHIP_LINK : 'bg-gray-100 text-gray-700']"
            @click.stop="opensLinked(item, linkTable) && emit('openLinked', item, linkTable)"
        >
            {{ chipLabel(item) }}
        </component>
    </span>

    <FormSubmissionValue v-else-if="header.field_type === 'bool'" :field="header" :value="value" />

    <span v-else-if="isPerson && value?.id" class="flex min-w-0 items-center gap-x-2">
        <span class="size-6 shrink-0"><UserAvatar :user-id="value.id" /></span>
        <span class="truncate text-gray-900">{{ personName }}</span>
    </span>

    <span v-else-if="isPerson && value" class="text-gray-900">
        {{ t("common.label.unknown_user") }}
    </span>

    <component
        :is="opensLinked(value, singleTable) ? 'button' : 'span'"
        v-else-if="value?.id"
        :type="opensLinked(value, singleTable) ? 'button' : undefined"
        :class="[CHIP, opensLinked(value, singleTable) ? CHIP_LINK : 'bg-gray-100 text-gray-700']"
        @click.stop="opensLinked(value, singleTable) && emit('openLinked', value, singleTable)"
    >
        {{ chipLabel(value) }}
    </component>

    <span
        v-else-if="(header.linked_id || header.parent_table_id) && value"
        :class="[CHIP, CHIP_LINK]"
    >
        {{ value }}
    </span>

    <span v-else-if="isDate" class="text-gray-900">{{ day }}</span>

    <span v-else-if="isNumber" class="tabular-nums text-gray-900">{{ numberText }}</span>

    <FormSubmissionValue v-else :field="{ field_type: 'text' }" :value="text" />
</template>

<script setup>
import { computed } from "vue";
import useDateOperations from "@/composables/useDateOperations.js";
import { fileTypeOf, getFileName } from "@/utils/projects/files";
import { formatCellValue } from "@/utils/projects/formulas";
import FormSubmissionValue from "@/components/Projects/Form/FormSubmissionValue.vue";
import UserAvatar from "@/components/UserAvatar.vue";
import { t } from "@/i18n/index.js";

const CHIP = "inline-flex max-w-xs truncate rounded-md px-2 py-0.5 text-xs font-medium";
const CHIP_LINK = "bg-indigo-50 text-indigo-700 hover:bg-indigo-100";
const NUMBER_TYPES = ["decimal", "number", "calculations"];
const PERSON_TYPES = ["assignee", "default_assignee", "user"];

const props = defineProps({
    header: { type: Object, required: true },
    value: { type: [String, Number, Boolean, Object, Array], default: null },
});

const emit = defineEmits(["openLinked", "openFile"]);

const { getDate, getTimestampFromDateString } = useDateOperations();

const isFiles = computed(() => props.header.field_type === "file" && Array.isArray(props.value));

const linkTable = computed(() => props.header.linked_id);

const singleTable = computed(() => props.header.parent_table_id || props.header.linked_id);

// A linked task the viewer may not see comes without its name, as in Grid.
const opensLinked = (item, table) => Boolean(table && item?.id && !item.restricted);

const isMasterLink = computed(() => props.header.field_type === "master link");

// A table the viewer may not see, or one deleted, comes without its name.
const masterLinkText = computed(() =>
    props.value?.name && !props.value.restricted
        ? props.value.name
        : t.value("projects.full_task_navigation.unknown_table"),
);

const isOption = computed(() => ["single select", "status"].includes(props.header.field_type));

const isPerson = computed(() => PERSON_TYPES.includes(props.header.field_type));

const personName = computed(() =>
    [props.value?.name, props.value?.lastname].filter(Boolean).join(" "),
);

const chipLabel = (item) => {
    if (item?.restricted) return t.value("projects.grid_view.restricted_record");
    if (item && typeof item === "object")
        return item.name || t.value("projects.grid_view.unnamed_record");

    return item;
};

const isDate = computed(() => ["date", "default_date"].includes(props.header.field_type));

// A calculation may give text, TRUE/FALSE or an error value, shown as it is.
const isNumber = computed(
    () =>
        NUMBER_TYPES.includes(props.header.field_type) &&
        String(props.value ?? "").trim() !== "" &&
        Number.isFinite(Number(props.value)),
);

// A calculation shows as the grid shows it: Advanced with two decimals.
const numberText = computed(() => {
    const n = Number(props.value);

    if (props.header.field_type === "calculations") {
        return formatCellValue(n, {
            formula: props.header.formula,
            decimals: props.header.decimals,
        });
    }

    return n.toFixed(props.header.field_type === "number" ? 0 : 2);
});

const day = computed(() =>
    props.value ? getDate(getTimestampFromDateString(props.value)) || "–" : "–",
);

const text = computed(() => {
    const val = props.value;

    if (val === null || val === undefined) return "";
    if (typeof val === "object" && val.name !== undefined) {
        return [val.name, val.lastname].filter(Boolean).join(" ") || val.name;
    }

    return String(val);
});
</script>
