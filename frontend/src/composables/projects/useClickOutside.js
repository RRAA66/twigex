// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { onMounted, onBeforeUnmount } from "vue";

// Calls onOutside when a mousedown lands outside elementRef.value, for as
// long as the calling component is mounted.
export function useClickOutside(elementRef, onOutside) {
    function handleMousedown(e) {
        if (elementRef.value && !elementRef.value.contains(e.target)) {
            onOutside(e);
        }
    }

    onMounted(() => document.addEventListener("mousedown", handleMousedown));
    onBeforeUnmount(() => document.removeEventListener("mousedown", handleMousedown));
}
