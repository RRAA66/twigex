// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, onMounted, onBeforeUnmount } from "vue";

// Flips a popover to open upward when it would otherwise overflow the
// viewport. updatePlacement reads the trigger's position at the moment the
// caller opens the popover, not continuously, unless `isOpenRef` is passed
// (see below).
//
// Options:
// - teleport: also computes a `style` ref (fixed position + left/top or
//   bottom, matching the trigger's left edge) for a popover rendered via
//   `<Teleport to="body">`, which can't rely on a relatively-positioned
//   ancestor for inline placement the way a non-teleported dropdown can.
// - matchTriggerWidth: include the trigger's width as the popover's
//   `minWidth` in that style (for a dropdown that should be at least as
//   wide as its trigger; omit for a fixed-size popover like a date picker).
// - isOpenRef: when given, also re-measures live on window scroll/resize
//   for as long as isOpenRef.value is true, instead of only once per open.
export function usePopoverPlacement(
    triggerRef,
    estimatedHeight,
    { teleport = false, matchTriggerWidth = false, isOpenRef = null } = {},
) {
    const openUpward = ref(false);
    const style = ref({});

    function updatePlacement() {
        const rect = triggerRef.value?.getBoundingClientRect();

        if (!rect) {
            openUpward.value = false;

            return;
        }

        if (teleport) {
            // A teleported popover has room to reconsider: only flip up when
            // there's also more room above than below, so it doesn't flip
            // into a spot that's worse than where it started.
            const spaceBelow = window.innerHeight - rect.bottom;

            openUpward.value = spaceBelow < estimatedHeight && rect.top > spaceBelow;
            style.value = {
                position: "fixed",
                left: rect.left + "px",
                zIndex: 9999,
                ...(matchTriggerWidth ? { minWidth: rect.width + "px" } : {}),
                ...(openUpward.value
                    ? { bottom: window.innerHeight - rect.top + 4 + "px", top: "auto" }
                    : { top: rect.bottom + 4 + "px", bottom: "auto" }),
            };
        } else {
            openUpward.value = rect.bottom + estimatedHeight > window.innerHeight;
        }
    }

    if (isOpenRef) {
        const onWindowScroll = () => {
            if (isOpenRef.value) updatePlacement();
        };

        onMounted(() => {
            window.addEventListener("scroll", onWindowScroll, true);
            window.addEventListener("resize", updatePlacement);
        });
        onBeforeUnmount(() => {
            window.removeEventListener("scroll", onWindowScroll, true);
            window.removeEventListener("resize", updatePlacement);
        });
    }

    return { openUpward, style, updatePlacement };
}
