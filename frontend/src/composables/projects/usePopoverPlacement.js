// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from "vue";

// Flips a popover to open upward when it would otherwise overflow the
// viewport. updatePlacement reads the trigger's position at the moment the
// caller opens the popover, not continuously.
export function usePopoverPlacement(triggerRef, estimatedHeight) {
    const openUpward = ref(false);

    function updatePlacement() {
        const rect = triggerRef.value?.getBoundingClientRect();

        openUpward.value = rect ? rect.bottom + estimatedHeight > window.innerHeight : false;
    }

    return { openUpward, updatePlacement };
}
