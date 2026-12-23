// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { ref } from "vue";
import RollupFieldEditor from "../RollupFieldEditor.vue";
import BaseSelect from "@/components/BaseSelect.vue";

const getRollupSources = vi.hoisted(() => vi.fn());

vi.mock("@/services/appService", () => ({ default: { getRollupSources } }));
vi.mock("vue-router", () => ({ useRoute: () => ({ params: { id: "ws" } }) }));

const fields = [{ name: "total", display_name: "Total" }];

const source = (over) => ({
    table_id: "t-b",
    table_name: "Bs",
    link_field: "bs",
    link_display: "Bs link",
    lookup: false,
    pair_key: "k1",
    fields,
    ...over,
});

const picked = { table_id: "t-b", link_field: "bs", op: "SUM" };

const mirrored = [
    source({ lookup: true, link_field: "bs", link_display: "Bs link" }),
    source({ lookup: false, link_field: "as", link_display: "As link" }),
];

async function open(sources, saved) {
    getRollupSources.mockResolvedValue({ data: sources });

    const rollup = ref({ table_id: "", link_field: "", field: "", op: "SUM", ...saved });
    const wrapper = mount(RollupFieldEditor, {
        props: { editor: { rollup }, tableId: "t-a" },
    });

    await flushPromises();

    const [linked, calc] = wrapper.findAllComponents(BaseSelect);

    return { rollup, linked, calc, wrapper };
}

const values = (select) => select.props("options").map((o) => o.value);
const labels = (select) => select.props("options").map((o) => o.label);

describe("RollupFieldEditor", () => {
    beforeEach(() => getRollupSources.mockReset());

    it("shows one entry for the two sides of a mirrored link, named by the table", async () => {
        const { linked } = await open(mirrored);

        expect(labels(linked)).toEqual(["Bs"]);
    });

    it("lists Copy value first, then the row calculations, for a mirrored link", async () => {
        const { calc } = await open(mirrored, picked);

        expect(values(calc)).toEqual([
            "LOOKUP",
            "SUM",
            "AVERAGE",
            "MIN",
            "MAX",
            "COUNT",
            "COUNTA",
            "COUNT_DISTINCT",
            "JOIN",
        ]);
        expect(labels(calc)[0]).toBe("Copy value (lookup)");
    });

    it("names the link in brackets when the same table is linked more than once", async () => {
        const { linked } = await open([
            source({ pair_key: "k1", link_field: "first", link_display: "First" }),
            source({ pair_key: "k2", link_field: "second", link_display: "Second" }),
            source({ pair_key: "k3", table_id: "t-c", table_name: "Cs", link_field: "c" }),
        ]);

        expect(labels(linked)).toEqual(["Bs (First)", "Bs (Second)", "Cs"]);
    });

    it("only offers what the available side supports", async () => {
        const lookupOnly = await open([source({ lookup: true })], picked);
        const rowsOnly = await open([source({ lookup: false })], { ...picked, link_field: "bs" });

        expect(values(lookupOnly.calc)).toEqual(["LOOKUP"]);
        expect(values(rowsOnly.calc)).not.toContain("LOOKUP");
        expect(values(rowsOnly.calc)[0]).toBe("SUM");
    });

    it("opens a saved lookup with its entry and Copy value selected, and saves it unchanged", async () => {
        const saved = { table_id: "t-b", link_field: "bs", field: "total", op: "LOOKUP" };
        const { rollup, linked, calc } = await open(mirrored, saved);

        expect(linked.props("modelValue")).toBe("k1");
        expect(calc.props("modelValue")).toBe("LOOKUP");
        expect(rollup.value).toEqual(saved);
    });

    it("opens a saved sum with its entry and Sum selected, and saves it unchanged", async () => {
        const saved = { table_id: "t-b", link_field: "as", field: "total", op: "SUM" };
        const { rollup, linked, calc } = await open(mirrored, saved);

        expect(linked.props("modelValue")).toBe("k1");
        expect(calc.props("modelValue")).toBe("SUM");
        expect(rollup.value).toEqual(saved);
    });

    it("uses the lookup side for Copy value and the rows side for anything else", async () => {
        const { rollup, calc } = await open(mirrored, {
            table_id: "t-b",
            link_field: "as",
            field: "total",
            op: "SUM",
        });

        calc.vm.$emit("update:modelValue", "LOOKUP");
        await flushPromises();
        expect(rollup.value).toMatchObject({ link_field: "bs", op: "LOOKUP", field: "total" });

        calc.vm.$emit("update:modelValue", "MAX");
        await flushPromises();
        expect(rollup.value).toMatchObject({ link_field: "as", op: "MAX", field: "total" });
    });

    it("picking an entry sets its table and link, defaulting to Copy value when it can", async () => {
        const { rollup, linked } = await open([
            ...mirrored,
            source({ pair_key: "k2", table_id: "t-c", table_name: "Cs", link_field: "c" }),
        ]);

        linked.vm.$emit("update:modelValue", "k1");
        await flushPromises();
        expect(rollup.value).toMatchObject({ table_id: "t-b", link_field: "bs", op: "LOOKUP" });

        linked.vm.$emit("update:modelValue", "k2");
        await flushPromises();
        expect(rollup.value).toMatchObject({ table_id: "t-c", link_field: "c", op: "SUM" });
    });
});
