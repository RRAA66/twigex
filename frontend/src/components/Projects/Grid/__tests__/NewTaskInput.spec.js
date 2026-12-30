// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import NewTaskInput from "@/components/Projects/Grid/NewTaskInput.vue";

describe("NewTaskInput", () => {
    it("adds a task without a name on Enter where a rule names it", async () => {
        const w = mount(NewTaskInput, { props: { allowEmpty: true } });

        await w.find("input").trigger("keydown", { key: "Enter" });

        expect(w.emitted("submit")).toEqual([[""]]);
    });

    it("adds nothing on an empty Enter where no rule names the task", async () => {
        const w = mount(NewTaskInput);

        await w.find("input").trigger("keydown", { key: "Enter" });

        expect(w.emitted("submit")).toBeUndefined();
    });

    it("leaves without adding when an empty input loses focus, rule or not", async () => {
        const w = mount(NewTaskInput, { props: { allowEmpty: true } });

        await w.find("input").trigger("blur");

        expect(w.emitted("submit")).toBeUndefined();
        expect(w.emitted("cancel")).toHaveLength(1);
    });
});

describe("NewTaskInput pressed twice", () => {
    it("adds one task on a quick second Enter", async () => {
        const w = mount(NewTaskInput, { props: { allowEmpty: true } });
        const input = w.find("input");

        await input.setValue("INV typed");
        await input.trigger("keydown", { key: "Enter" });
        await input.trigger("keydown", { key: "Enter" });

        expect(w.emitted("submit")).toEqual([["INV typed"]]);
    });
});
