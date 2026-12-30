<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <FormLinkedPicker
        :model-value="picked"
        :multiple="multiple"
        :loader="loadMembers"
        @update:model-value="pick"
    >
        <template #leading="{ item }">
            <span class="ml-0.5 size-5 shrink-0"><UserAvatar :user-id="item.id" /></span>
        </template>
    </FormLinkedPicker>
</template>

<script setup>
import { computed, watch } from "vue";
import { useUserState } from "@/composables/useUser";
import workspaceService from "@/services/workspaceService";
import { useUserStore } from "@/store/user";
import FormLinkedPicker from "@/components/Projects/Form/FormLinkedPicker.vue";
import UserAvatar from "@/components/UserAvatar.vue";

const props = defineProps({
    modelValue: { type: [String, Array], default: "" },
    multiple: { type: Boolean, default: false },
    workspaceId: { type: String, required: true },
    // Lists these in place of the workspace's members, as an app does.
    members: { type: Array, default: null },
});

const emit = defineEmits(["update:modelValue"]);

const userStore = useUserStore();

const { user } = useUserState(() => (props.multiple ? null : props.modelValue || null));

const picked = computed(() => {
    if (props.multiple) {
        return (props.modelValue || []).map((id) => ({
            id,
            name: memberName(userStore.getUserById(id)) || id,
        }));
    }

    if (!props.modelValue) return null;

    const member = props.members?.find((m) => m.id === props.modelValue) || user.value;

    return { id: props.modelValue, name: memberName(member) };
});

function pick(value) {
    emit("update:modelValue", props.multiple ? value.map((item) => item.id) : value?.id || "");
}

function memberName(member) {
    if (!member) return "";

    return [member.name, member.lastname].filter(Boolean).join(" ") || member.username || "";
}

function listedMembers({ page, limit, search }) {
    const query = (search || "").toLowerCase();
    const found = props.members.filter((m) =>
        [memberName(m), m.email].some((text) => (text || "").toLowerCase().includes(query)),
    );
    const start = (page - 1) * limit;

    return {
        items: found.slice(start, start + limit).map((m) => ({ id: m.id, name: memberName(m) })),
        has_more: found.length > start + limit,
    };
}

// The members are searched on the server, as a workspace can have thousands.
// One past the page tells whether another follows. The server matches one
// name at a time, so a full name is searched by its first word and the
// others are matched here.
async function loadMembers({ page, limit, search }) {
    if (props.members) return listedMembers({ page, limit, search });

    const words = (search || "").toLowerCase().split(/\s+/).filter(Boolean);
    const { data } = await workspaceService.searchWorkspaceMembers(
        props.workspaceId,
        words[0] || "",
        limit + 1,
        (page - 1) * limit,
    );
    const users = data || [];

    userStore.addUsers(users);

    const found = users
        .slice(0, limit)
        .filter((u) =>
            words.every((word) =>
                [memberName(u), u.email, u.username].some((text) =>
                    (text || "").toLowerCase().includes(word),
                ),
            ),
        );

    return {
        items: found.map((u) => ({ id: u.id, name: memberName(u) })),
        has_more: users.length > limit,
    };
}

watch(
    () => (props.multiple ? props.modelValue : []),
    (ids) => userStore.ensureUsers(ids || []),
    { immediate: true },
);
</script>
