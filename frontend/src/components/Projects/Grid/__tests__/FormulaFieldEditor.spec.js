// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick, ref } from "vue";
import FormulaFieldEditor from "@/components/Projects/Grid/FormulaFieldEditor.vue";
import { useFormulaEditor } from "@/composables/projects/useFormulaEditor";
import { POPULAR_FORMULAS } from "@/constants/formulasCatalog.js";

function mountEditor() {
    const editor = useFormulaEditor(
        ref([{ name: "qty", display_name: "Qty", header_usage: "number" }]),
    );

    return { editor, w: mount(FormulaFieldEditor, { props: { editor } }) };
}

describe("FormulaFieldEditor", () => {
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
