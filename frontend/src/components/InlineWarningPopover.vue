<!--
Copyright (c) 2022 Twigex, SIA.
SPDX-License-Identifier: AGPL-3.0-only
-->

<template>
    <Teleport to="body">
        <TransitionRoot :show="visible" as="template">
            <TransitionChild
                as="div"
                class="fixed bg-gray-800 text-white text-sm rounded py-2 px-4 z-[9999] max-w-xs"
                :style="fixedStyle"
                enter="transition ease-out duration-150"
                enter-from="opacity-0 scale-95"
                enter-to="opacity-100 scale-100"
                leave="transition ease-in duration-100"
                leave-from="opacity-100 scale-100"
                leave-to="opacity-0 scale-95"
            >
                {{ message }}
            </TransitionChild>
        </TransitionRoot>
    </Teleport>
</template>

<script setup>
import { ref, computed, onBeforeUnmount } from "vue";
import { TransitionRoot, TransitionChild } from "@headlessui/vue";

// An imperatively-shown warning bubble, positioned next to whichever element
// triggered it — same look as BaseTooltip's floating bubble, but shown on an
// event (an edit that was rejected) rather than on hover.
const props = defineProps({
    offset: { type: Number, default: 8 },
    autoHideMs: { type: Number, default: 4000 },
});

const visible = ref(false);
const message = ref("");
const coords = ref({ top: 0, left: 0 });
let hideTimeout = null;

const fixedStyle = computed(() => ({
    top: `${coords.value.top}px`,
    left: `${coords.value.left}px`,
    transform: coords.value.transform,
}));

function show(anchorEl, text) {
    const r = anchorEl?.getBoundingClientRect();

    if (!r) return;
    coords.value = {
        top: r.bottom + props.offset,
        left: r.left,
        transform: "translateY(0)",
    };
    message.value = text;
    visible.value = true;
    clearTimeout(hideTimeout);
    hideTimeout = setTimeout(hide, props.autoHideMs);
}

function hide() {
    visible.value = false;
    clearTimeout(hideTimeout);
}

onBeforeUnmount(() => clearTimeout(hideTimeout));

defineExpose({ show, hide });
</script>
