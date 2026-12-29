// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { ref } from "vue";
import { useLeaveGuard } from "@/composables/projects/useLeaveGuard";

function unloadEvent() {
    return new Event("beforeunload", { cancelable: true });
}

describe("useLeaveGuard", () => {
    it("lets a clean page go without asking", () => {
        const { answerLeave, confirmLeave } = useLeaveGuard(ref(false));

        expect(confirmLeave()).toBe(true);
        expect(answerLeave.value).toBe(null);
    });

    it("asks before a dirty page goes and passes the answer on", async () => {
        const { answerLeave, confirmLeave } = useLeaveGuard(ref(true));

        const stay = confirmLeave();

        expect(answerLeave.value).toBeTypeOf("function");
        answerLeave.value(false);
        expect(answerLeave.value).toBe(null);
        await expect(stay).resolves.toBe(false);

        const leave = confirmLeave();

        answerLeave.value(true);
        await expect(leave).resolves.toBe(true);
    });

    it("warns the browser only while the page is dirty", () => {
        const dirty = ref(false);
        const { warnBeforeUnload } = useLeaveGuard(dirty);

        const clean = unloadEvent();

        warnBeforeUnload(clean);
        expect(clean.defaultPrevented).toBe(false);

        dirty.value = true;
        const changed = unloadEvent();

        warnBeforeUnload(changed);
        expect(changed.defaultPrevented).toBe(true);
    });
});
