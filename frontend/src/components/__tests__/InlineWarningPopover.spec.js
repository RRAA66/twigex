// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
import InlineWarningPopover from "@/components/InlineWarningPopover.vue";

describe("InlineWarningPopover", () => {
    it("announces the warning it shows", async () => {
        const w = mount(InlineWarningPopover, { attachTo: document.body });

        w.vm.show(document.body, "This field is locked");
        await nextTick();

        const alert = document.body.querySelector("[role='alert']");

        expect(alert?.textContent.trim()).toBe("This field is locked");
        w.unmount();
    });
});
