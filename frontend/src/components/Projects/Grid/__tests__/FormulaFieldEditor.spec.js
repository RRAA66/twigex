// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { nextTick, ref } from "vue";
import FormulaFieldEditor from "@/components/Projects/Grid/FormulaFieldEditor.vue";
import { useFormulaEditor } from "@/composables/projects/useFormulaEditor";
import { useSettingsStore } from "@/store/settings";

function appBuilder(on) {
    const settingsStore = useSettingsStore();

    settingsStore.setConfig({ FeatureFlags: { AppBuilder: on }, EnterpriseModule: true });
    settingsStore.setLicense({ workspace_roles: true });
}

function mountEditor() {
    const editor = useFormulaEditor(
        ref([{ name: "qty", display_name: "Qty", header_usage: "number" }]),
    );

    return { editor, w: mount(FormulaFieldEditor, { props: { editor } }) };
}

describe("FormulaFieldEditor", () => {
    beforeEach(() => {
        setActivePinia(createPinia());
        appBuilder(true);
    });

    it("shows only the Simple editor, without the mode switch, while App Builder is off", () => {
        appBuilder(false);
        const { w } = mountEditor();

        expect(w.text()).not.toContain("Advanced");
        expect(w.find("[aria-pressed]").exists()).toBe(false);
        expect(w.find("textarea").exists()).toBe(false);
    });

    it("names the expression box and says which mode is on", async () => {
        const { editor, w } = mountEditor();

        editor.mode.value = "advanced";
        await nextTick();

        const [simple, advanced] = w.findAll("button");
        const box = w.find("textarea");

        expect(simple.attributes("aria-pressed")).toBe("false");
        expect(advanced.attributes("aria-pressed")).toBe("true");
        expect(w.find(`label[for='${box.attributes("id")}']`).text()).toBe("Expression");
    });

    it("says a TAX function takes the rate in percent once the expression uses one", async () => {
        const { editor, w } = mountEditor();

        editor.mode.value = "advanced";
        await nextTick();
        expect(w.text()).not.toContain("21 for 21%");

        await w.find("textarea").setValue("TAX_TOTAL([Qty], 3.5, 21)");
        expect(w.text()).toContain("21 for 21%");
    });

    describe("a half-typed expression", () => {
        afterEach(() => vi.useRealTimers());

        it("is not called wrong while being typed, only after a pause or on leaving", async () => {
            vi.useFakeTimers();
            const { editor, w } = mountEditor();

            editor.mode.value = "advanced";
            await nextTick();

            const box = w.find("textarea");

            await box.setValue("1 +");
            expect(w.find("[role='alert']").exists()).toBe(false);

            await vi.advanceTimersByTimeAsync(1000);
            expect(w.find("[role='alert']").exists()).toBe(true);

            // Picking a field from the list is still under way.
            await box.setValue("1 + [Qt");
            await vi.advanceTimersByTimeAsync(1000);
            expect(w.find("li").text()).toBe("Qty");
            expect(w.find("[role='alert']").exists()).toBe(false);

            await box.setValue("2 *");
            expect(w.find("[role='alert']").exists()).toBe(false);

            await box.trigger("blur");
            expect(w.find("[role='alert']").exists()).toBe(true);
        });
    });
});
