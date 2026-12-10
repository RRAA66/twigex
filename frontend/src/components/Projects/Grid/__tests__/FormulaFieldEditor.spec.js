// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { nextTick, ref } from "vue";
import FormulaFieldEditor from "@/components/Projects/Grid/FormulaFieldEditor.vue";
import { useFormulaEditor } from "@/composables/projects/useFormulaEditor";
import { POPULAR_FORMULAS } from "@/constants/formulasCatalog.js";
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

    it("names each argument's control after the argument", async () => {
        const { editor, w } = mountEditor();

        editor.chosenFormula.value = POPULAR_FORMULAS.find((f) => f.name === "ROUND");
        await nextTick();

        const labels = editor.chosenFormula.value.args.map((a) => a.label);
        const named = w
            .findAll("[aria-label]")
            .map((el) => el.attributes("aria-label"))
            .filter((label) => labels.includes(label));

        expect(named).toEqual(labels);
    });

    it("groups the formula list under Numbers, Dates and Text", async () => {
        const { w } = mountEditor();

        await w.find("button[aria-label='Formula']").trigger("click");

        const headings = w.findAll("li[role='presentation']").map((li) => li.text());

        expect(headings).toEqual(["Numbers", "Dates", "Text"]);
    });

    it("sends a person who needs more to the Advanced tab", async () => {
        const { editor, w } = mountEditor();

        await w.find("[data-testid='formula-need-more']").trigger("click");

        expect(editor.mode.value).toBe("advanced");
    });

    it("offers no way to Advanced while App Builder is off", () => {
        appBuilder(false);
        const { w } = mountEditor();

        expect(w.find("[data-testid='formula-need-more']").exists()).toBe(false);
    });

    it("asks for a separator when joining, and keeps it in the formula", async () => {
        const { editor, w } = mountEditor();

        editor.chosenFormula.value = POPULAR_FORMULAS.find((f) => f.name === "JOIN");
        await nextTick();

        await w.find("input[id$='-separator']").setValue(" / ");

        expect(editor.joinSeparator.value).toBe(" / ");
    });

    it("lets the amount of DATEADD be negative", async () => {
        const { editor, w } = mountEditor();

        editor.chosenFormula.value = POPULAR_FORMULAS.find((f) => f.name === "DATEADD");
        await nextTick();

        expect(w.find("input[aria-label='Amount']").attributes("min")).toBeUndefined();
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
