// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from "vue";

export function useLeaveGuard(isDirty) {
    const answerLeave = ref(null);

    function confirmLeave() {
        if (!isDirty.value) return true;

        return new Promise((resolve) => {
            answerLeave.value = (leave) => {
                answerLeave.value = null;
                resolve(leave);
            };
        });
    }

    function warnBeforeUnload(event) {
        if (!isDirty.value) return;
        event.preventDefault();
        event.returnValue = "";
    }

    return { answerLeave, confirmLeave, warnBeforeUnload };
}
