<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="fmp-wrap" ref="wrapRef">
        <div class="fmp-display" @click="toggle">
            <template v-if="selectedUser">
                <img
                    v-if="selectedUser.photo"
                    :src="userStore.getPhotoSrc(selectedUser.id)"
                    class="fmp-avatar"
                    alt=""
                />
                <span class="fmp-initials" v-else>{{ initials(selectedUser) }}</span>
                <span class="fmp-name">{{ selectedUser.name }} {{ selectedUser.lastname }}</span>
                <button class="fmp-clear" @click.stop="clear" type="button">✕</button>
            </template>
            <span v-else class="fmp-placeholder">{{
                placeholder || t("projects.form_view.placeholder.select_person")
            }}</span>
            <svg
                class="fmp-chevron"
                xmlns="http://www.w3.org/2000/svg"
                fill="none"
                viewBox="0 0 24 24"
                stroke-width="1.5"
                stroke="currentColor"
            >
                <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="m19.5 8.25-7.5 7.5-7.5-7.5"
                />
            </svg>
        </div>

        <div v-if="open" class="fmp-dropdown" :class="{ 'fmp-dropdown--up': openUpward }">
            <input
                v-model="search"
                class="fmp-search"
                :placeholder="t('projects.form_view.placeholder.search')"
                autofocus
                @click.stop
            />
            <div class="fmp-options">
                <div
                    v-for="u in filtered"
                    :key="u.id"
                    class="fmp-option"
                    :class="{ 'fmp-option--selected': modelValue === u.id }"
                    @click="select(u)"
                >
                    <img
                        v-if="u.photo"
                        :src="userStore.getPhotoSrc(u.id)"
                        class="fmp-avatar"
                        alt=""
                    />
                    <span class="fmp-initials" v-else>{{ initials(u) }}</span>
                    <span>{{ u.name }} {{ u.lastname }}</span>
                </div>
                <div v-if="filtered.length === 0" class="fmp-empty">
                    {{ t("projects.form_view.no_members_found") }}
                </div>
            </div>
        </div>
    </div>
</template>

<script setup>
import { ref, computed, onMounted, onBeforeUnmount } from "vue";
import { useUserStore } from "@/store/user";
import workspaceService from "@/services/workspaceService";
import { t } from "@/i18n/index.js";
import { useAlertStore } from "@/store/alerts";

const props = defineProps({
    modelValue: { type: String, default: "" },
    workspaceId: { type: String, default: "" },
    placeholder: { type: String, default: "" },
    // Optional pre-loaded members list (used when caller already has them)
    members: { type: Array, default: null },
});

const emit = defineEmits(["update:modelValue"]);

const userStore = useUserStore();
const alertStore = useAlertStore();
const open = ref(false);
const openUpward = ref(false);
const search = ref("");
const loadedMembers = ref([]);
const wrapRef = ref(null);

const memberList = computed(() => props.members ?? loadedMembers.value);

const selectedUser = computed(() =>
    props.modelValue ? memberList.value.find((m) => m.id === props.modelValue) || null : null,
);

const filtered = computed(() => {
    const q = search.value.toLowerCase();
    if (!q) return memberList.value;
    return memberList.value.filter(
        (m) =>
            `${m.name} ${m.lastname}`.toLowerCase().includes(q) ||
            (m.email || "").toLowerCase().includes(q),
    );
});

function initials(u) {
    return `${(u.name || "")[0] || ""}${(u.lastname || "")[0] || ""}`.toUpperCase();
}

function toggle() {
    open.value = !open.value;
    if (open.value) {
        const rect = wrapRef.value?.getBoundingClientRect();
        openUpward.value = rect ? rect.bottom + 260 > window.innerHeight : false;
    }
}

function select(u) {
    emit("update:modelValue", u.id);
    open.value = false;
    search.value = "";
}

function clear() {
    emit("update:modelValue", "");
}

function onOutsideClick(e) {
    if (wrapRef.value && !wrapRef.value.contains(e.target)) {
        open.value = false;
    }
}

onMounted(async () => {
    document.addEventListener("mousedown", onOutsideClick);
    // If caller passed members prop, no need to load
    if (props.members !== null) return;
    if (!props.workspaceId) return;
    try {
        const res = await workspaceService.getWorkspaceMembers(props.workspaceId);
        loadedMembers.value = (res.data || []).map((m) => m.user_info || m.user || m);
    } catch {
        alertStore.showError(t.value("projects.form_view.error.members_load_failed"));
    }
});

onBeforeUnmount(() => {
    document.removeEventListener("mousedown", onOutsideClick);
});
</script>

<style scoped>
.fmp-wrap {
    position: relative;
}

.fmp-display {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    cursor: pointer;
    min-height: 36px;
    background: #fff;
}

.fmp-display:hover {
    border-color: #9ca3af;
}

.fmp-placeholder {
    font-size: 0.9rem;
    color: #9aa0a6;
    flex: 1;
}

.fmp-name {
    font-size: 0.875rem;
    flex: 1;
}

.fmp-chevron {
    width: 14px;
    height: 14px;
    color: #9ca3af;
    margin-left: auto;
    flex-shrink: 0;
}

.fmp-clear {
    font-size: 0.7rem;
    color: #9ca3af;
    background: none;
    border: none;
    cursor: pointer;
    padding: 0 2px;
    line-height: 1;
}

.fmp-clear:hover {
    color: #374151;
}

.fmp-avatar {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    object-fit: cover;
    flex-shrink: 0;
}

.fmp-initials {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    background: #e0e7ff;
    color: #3730a3;
    font-size: 0.65rem;
    font-weight: 600;
    display: flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
}

.fmp-dropdown {
    position: absolute;
    top: calc(100% + 4px);
    bottom: auto;
    left: 0;
    z-index: 9999;
    background: #fff;
    border: 1px solid #e5e7eb;
    border-radius: 8px;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.1);
    min-width: 220px;
    max-width: 320px;
}

.fmp-dropdown--up {
    top: auto;
    bottom: calc(100% + 4px);
}

.fmp-search {
    width: 100%;
    box-sizing: border-box;
    padding: 8px 10px;
    border: none;
    border-bottom: 1px solid #f3f4f6;
    font-size: 0.85rem;
    outline: none;
}

.fmp-options {
    max-height: 220px;
    overflow-y: auto;
    padding: 4px 0;
}

.fmp-option {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    cursor: pointer;
    font-size: 0.875rem;
}

.fmp-option:hover {
    background: #f9fafb;
}

.fmp-option--selected {
    background: #eff6ff;
    color: #1d4ed8;
}

.fmp-empty {
    padding: 10px;
    font-size: 0.85rem;
    color: #9ca3af;
    text-align: center;
}
</style>
