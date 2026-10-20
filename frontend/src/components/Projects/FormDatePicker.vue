<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
    <div class="fdp-wrap" ref="wrapEl">
        <button
            class="fdp-trigger"
            :class="{ 'fdp-trigger--underline': floating }"
            ref="triggerEl"
            type="button"
            @click="toggle"
        >
            <span v-if="modelValue" class="fdp-value">{{ modelValue }}</span>
            <span v-else class="fdp-placeholder">{{
                placeholder || t("projects.form_view.placeholder.pick_date")
            }}</span>
            <svg
                class="fdp-icon"
                xmlns="http://www.w3.org/2000/svg"
                fill="none"
                viewBox="0 0 24 24"
                stroke-width="1.5"
                stroke="currentColor"
            >
                <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="M6.75 3v2.25M17.25 3v2.25M3 18.75V7.5a2.25 2.25 0 0 1 2.25-2.25h13.5A2.25 2.25 0 0 1 21 7.5v11.25m-18 0A2.25 2.25 0 0 0 5.25 21h13.5A2.25 2.25 0 0 0 21 18.75m-18 0v-7.5A2.25 2.25 0 0 1 5.25 9h13.5A2.25 2.25 0 0 1 21 11.25v7.5"
                />
            </svg>
        </button>

        <Teleport to="body" :disabled="!floating">
            <div
                v-if="open"
                ref="popoverEl"
                class="fdp-popover"
                :class="{ 'fdp-popover--up': !floating && openUpward }"
                :style="floating ? style : null"
            >
                <div
                    class="fdp-calendar-frame"
                    :style="{ width: targetW + 'px', height: targetH + 'px' }"
                >
                    <div
                        ref="contentEl"
                        :style="{
                            transform: `scale(${scale})`,
                            transformOrigin: 'top center',
                            width: 'max-content',
                        }"
                    >
                        <DatePicker v-model="draft" />
                    </div>
                </div>

                <div class="fdp-actions">
                    <button type="button" class="fdp-btn fdp-btn--ghost" @click="clear">
                        {{ t("projects.form_view.action.clear") }}
                    </button>
                    <div class="fdp-actions-right">
                        <button type="button" class="fdp-btn fdp-btn--ghost" @click="open = false">
                            {{ t("projects.form_view.action.cancel") }}
                        </button>
                        <button type="button" class="fdp-btn fdp-btn--primary" @click="save">
                            {{ confirmLabel || t("common.button.save") }}
                        </button>
                    </div>
                </div>
            </div>
        </Teleport>
    </div>
</template>

<script setup>
import { ref, watch, onMounted, onBeforeUnmount, nextTick } from "vue";
import DatePicker from "@/components/DatePicker/DatePicker.vue";
import { t } from "@/i18n/index.js";
import { useConditionalClickOutside } from "@/composables/useClickOutside";
import { usePopoverPlacement } from "@/composables/projects/usePopoverPlacement";

// Shared by Form View (inline popover, boxed trigger) and App Builder
// (Teleport-based popover, underline trigger) — App Builder's pickers live
// inside repeating-section table cells that clip overflow, so their popover
// needs to escape via Teleport; Form View's plain vertical layout doesn't.
const props = defineProps({
    modelValue: { type: String, default: "" },
    placeholder: { type: String, default: "" },
    confirmLabel: { type: String, default: "" },
    floating: { type: Boolean, default: false },
    // App Builder's picker seeds an empty value with today's date when
    // opened; Form View leaves it blank. A real, if small, UX difference
    // kept exactly as each caller already had it.
    defaultToToday: { type: Boolean, default: false },
});
const emit = defineEmits(["update:modelValue"]);

const open = ref(false);
const draft = ref(props.modelValue || null);
const wrapEl = ref(null);
const triggerEl = ref(null);
const popoverEl = ref(null);
const contentEl = ref(null);

const targetW = 300;
const targetH = 300;
const scale = ref(1);

const { openUpward, style, updatePlacement } = usePopoverPlacement(
    props.floating ? triggerEl : wrapEl,
    props.floating ? 360 : 340,
    props.floating ? { teleport: true, isOpenRef: open } : {},
);

useConditionalClickOutside(props.floating ? [wrapEl, popoverEl] : wrapEl, open, () => {
    open.value = false;
});

watch(
    () => props.modelValue,
    (v) => {
        draft.value = v || null;
    },
);

function todayStr() {
    return new Date().toISOString().slice(0, 10);
}

function toggle() {
    draft.value = props.modelValue || (props.defaultToToday ? todayStr() : null);
    open.value = !open.value;
}

function save() {
    emit("update:modelValue", draft.value || "");
    open.value = false;
}

function clear() {
    draft.value = null;
    emit("update:modelValue", "");
    open.value = false;
}

function measureAndScale() {
    const el = contentEl.value;

    if (!el) return;
    const prev = el.style.transform;

    el.style.transform = "scale(1)";
    const w = el.scrollWidth || el.getBoundingClientRect().width;
    const h = el.scrollHeight || el.getBoundingClientRect().height;

    scale.value = Math.min(targetW / w, targetH / h, 1);
    el.style.transform = prev;
}

watch(open, async (v) => {
    if (v) {
        if (props.floating) updatePlacement();
        await nextTick();
        if (!props.floating) updatePlacement();
        measureAndScale();
    }
});

let ro;

onMounted(() => {
    ro = new ResizeObserver(() => {
        if (open.value) measureAndScale();
    });
});
onBeforeUnmount(() => {
    if (ro) ro.disconnect();
});
</script>

<style scoped>
.fdp-wrap {
    position: relative;
    width: 100%;
}

.fdp-trigger {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: 100%;
    background: #fff;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    padding: 6px 10px;
    font-size: 0.875rem;
    color: #111827;
    cursor: pointer;
    font-family: inherit;
    min-height: 36px;
    text-align: left;
    box-sizing: border-box;
}

.fdp-trigger:hover {
    border-color: #9ca3af;
}
.fdp-trigger:focus {
    outline: none;
    border-color: #6366f1;
    box-shadow: 0 0 0 1px #6366f1;
}

.fdp-trigger--underline {
    background: none;
    border: none;
    border-bottom: 1px solid #dadce0;
    border-radius: 0;
    padding: 6px 4px;
    font-size: 0.9rem;
    color: #202124;
    box-shadow: none;
}
.fdp-trigger--underline:hover {
    border-color: transparent;
    border-bottom-color: #9ca3af;
}
.fdp-trigger--underline:focus {
    border-bottom-color: #4f46e5;
    box-shadow: none;
}

.fdp-placeholder {
    color: #9aa0a6;
}

.fdp-icon {
    width: 16px;
    height: 16px;
    color: #5f6368;
    flex-shrink: 0;
}

.fdp-popover {
    position: absolute;
    top: calc(100% + 4px);
    bottom: auto;
    left: 0;
    z-index: 9999;
    background: #fff;
    border-radius: 6px;
    box-shadow:
        0 0 0 1px rgba(0, 0, 0, 0.05),
        0 4px 16px rgba(0, 0, 0, 0.1);
    padding-bottom: 8px;
    overflow: visible;
}

.fdp-popover--up {
    top: auto;
    bottom: calc(100% + 4px);
}

.fdp-calendar-frame {
    position: relative;
    overflow: visible;
    display: flex;
    justify-content: center;
    margin: 8px auto 0;
}

.fdp-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 16px 4px;
    gap: 8px;
}

.fdp-actions-right {
    display: flex;
    gap: 8px;
}

.fdp-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 6px;
    padding: 5px 12px;
    font-size: 0.8125rem;
    font-weight: 500;
    cursor: pointer;
    font-family: inherit;
}

.fdp-btn--ghost {
    background: #fff;
    border: 1px solid #d1d5db;
    color: #374151;
}
.fdp-btn--ghost:hover {
    background: #f9fafb;
}

.fdp-btn--primary {
    background: #4f46e5;
    border: none;
    color: #fff;
}
.fdp-btn--primary:hover {
    background: #4338ca;
}
</style>
