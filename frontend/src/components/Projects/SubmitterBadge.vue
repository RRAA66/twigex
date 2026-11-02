<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div v-if="submitterInfo" class="sub-member">
        <img
            v-if="submitterInfo.photo"
            :src="userStore.getPhotoSrc(submitterInfo.id)"
            class="sub-avatar"
            :alt="submitterInfo.name"
        />
        <div v-else class="sub-avatar sub-avatar--initials">
            {{ (submitterInfo.name?.[0] || "") + (submitterInfo.lastname?.[0] || "") }}
        </div>
        <span>{{ submitterInfo.name }} {{ submitterInfo.lastname }}</span>
    </div>
    <span v-else-if="submittedBy" class="sub-unknown">{{ submittedBy }}</span>
    <span v-else class="sub-public-badge">
        <svg
            xmlns="http://www.w3.org/2000/svg"
            fill="none"
            viewBox="0 0 24 24"
            stroke-width="1.5"
            stroke="currentColor"
            aria-hidden="true"
        >
            <path
                stroke-linecap="round"
                stroke-linejoin="round"
                d="M13.19 8.688a4.5 4.5 0 0 1 1.242 7.244l-4.5 4.5a4.5 4.5 0 0 1-6.364-6.364l1.757-1.757m13.35-.622 1.757-1.757a4.5 4.5 0 0 0-6.364-6.364l-4.5 4.5a4.5 4.5 0 0 0 1.242 7.244"
            />
        </svg>
        {{ t("projects.form_view.submissions.public_link") }}
    </span>
</template>

<script setup>
import { t } from "@/i18n/index.js";
import { useUserStore } from "@/store/user";

defineProps({
    // A workspace member's {id, name, lastname, photo} — present when the
    // submission was made by someone logged in.
    submitterInfo: { type: Object, default: null },
    // A raw user id string, for a submission recorded before submitter_info
    // was resolved. Ignored once submitterInfo is set.
    submittedBy: { type: String, default: "" },
});

const userStore = useUserStore();
</script>

<style scoped>
.sub-member {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 0.75rem;
}

.sub-avatar {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    object-fit: cover;
    flex-shrink: 0;
}

.sub-avatar--initials {
    background: #e0e7ff;
    color: #4338ca;
    font-size: 0.7rem;
    font-weight: 600;
    display: flex;
    align-items: center;
    justify-content: center;
    text-transform: uppercase;
}

.sub-unknown {
    font-size: 0.8rem;
    color: #6b7280;
    font-family: monospace;
}

.sub-public-badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 0.8rem;
    color: #6b7280;
    background: #f3f4f6;
    border-radius: 12px;
    padding: 2px 10px 2px 8px;
}

.sub-public-badge svg {
    width: 13px;
    height: 13px;
    flex-shrink: 0;
}
</style>
