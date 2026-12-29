// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import ConfirmDialog from "@/components/ConfirmDialog.vue";

async function dialogClasses(props) {
    globalThis.ResizeObserver = class {
        observe() {}
        unobserve() {}
        disconnect() {}
    };

    const w = mount(ConfirmDialog, { props: { open: true, ...props }, attachTo: document.body });

    await flushPromises();

    const classes = document.body.querySelector("[role=dialog]")?.closest(".relative")?.className;

    w.unmount();

    return classes || "";
}

async function buttonTexts(props) {
    const w = mount(ConfirmDialog, { props: { open: true, ...props }, attachTo: document.body });

    await flushPromises();

    const texts = [...document.body.querySelectorAll("[role=dialog] button")].map((b) =>
        b.textContent.trim(),
    );

    w.unmount();

    return texts;
}

describe("ConfirmDialog", () => {
    it("stays at its usual layer", async () => {
        expect(await dialogClasses({})).toContain("z-50");
    });

    it("rises above popovers only when asked", async () => {
        expect(await dialogClasses({ aboveAll: true })).toContain("z-[10000]");
    });

    it("names its way out Cancel unless told otherwise", async () => {
        expect(await buttonTexts({})).toEqual(["Confirm", "Cancel"]);
        expect(
            await buttonTexts({ confirmLabel: "Cancel document", cancelLabel: "Keep document" }),
        ).toEqual(["Cancel document", "Keep document"]);
    });
});
