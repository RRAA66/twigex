// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { computed, ref, watch } from "vue";
import { t } from "@/i18n/index.js";
import { validateExpression } from "@/utils/projects/expressionParser";
import {
    expressionWithIds,
    expressionWithLabels,
    fieldRefLabel,
    resolveFieldRef,
} from "@/utils/projects/formulas";

const EXCLUDED_USAGE = new Set(["link", "master link", "status", "assignee", "default_assignee"]);
const DEFAULT_SEPARATOR = ", ";
const USAGE_KEY = "calc_header_usage_v1";

const headerKey = (h) => h?.header_name || h?.name || "";
const displayName = (h) => h?.display_name || h?.display_name?.String || headerKey(h);
const usageOf = (h) => (h.header_usage || "").toLowerCase();

// useFormulaEditor holds what a calculation field's formula editor shows: the
// formula picked, its arguments, and whether a formula over many columns
// reads several of them or its own column. Fields a person picks often are
// offered first, remembered in this browser.
export function useFormulaEditor(tableHeaders) {
    const chosenFormula = ref(null);
    const formulaArgs = ref([]);
    const useMultipleFields = ref(false);
    const joinSeparator = ref(DEFAULT_SEPARATOR);

    // Both modes save to the formula column, in the two shapes payload()
    // returns.
    const mode = ref("simple");
    // A rollup takes its value from linked rows; it names the table, the link
    // field, what to take and how.
    const rollup = ref({ table_id: "", link_field: "", field: "", op: "SUM" });
    const expressionSource = ref("");
    const isField = (refText) => !!resolveFieldRef(refText, tableHeaders.value);
    const expressionValidation = computed(() =>
        expressionSource.value.trim()
            ? validateExpression(expressionSource.value, isField)
            : { ok: true },
    );

    const usageCounts = ref({});

    try {
        usageCounts.value = JSON.parse(localStorage.getItem(USAGE_KEY) || "{}");
    } catch {
        usageCounts.value = {};
    }

    const getUsage = (h) => usageCounts.value[headerKey(h)] || 0;
    const bumpUsage = (h) => {
        const k = headerKey(h);

        if (!k) return;
        usageCounts.value[k] = (usageCounts.value[k] || 0) + 1;
        try {
            localStorage.setItem(USAGE_KEY, JSON.stringify(usageCounts.value));
        } catch {
            // Remembering is only a convenience.
        }
    };
    const byUsageThenName = (a, b) =>
        getUsage(b) - getUsage(a) || (displayName(a) || "").localeCompare(displayName(b) || "");

    const allHeaders = computed(() =>
        (tableHeaders.value || []).filter((h) => !EXCLUDED_USAGE.has(usageOf(h))),
    );
    const fieldsOf = (usages) =>
        computed(() =>
            allHeaders.value.filter((h) => usages.includes(usageOf(h))).sort(byUsageThenName),
        );
    const numberFields = fieldsOf(["number", "decimal"]);
    const dateFields = fieldsOf(["default_date", "date"]);
    const boolFields = fieldsOf(["bool"]);
    const textFields = fieldsOf(["text", "url"]);

    // Built from this table's own fields so the hint names fields that exist.
    const exampleExpression = computed(() => {
        const [a, b] = numberFields.value;

        if (a && b)
            return `[${fieldRefLabel(a, allHeaders.value)}] * [${fieldRefLabel(b, allHeaders.value)}]`;
        if (a) return `[${fieldRefLabel(a, allHeaders.value)}] * 1.2`;

        return t.value("projects.grid_view.formula_expression_example_default");
    });

    const fieldOptionsForArg = (arg) => {
        const typ = (arg?.type || "").toLowerCase();

        if (typ === "number") return numberFields.value;
        if (typ === "date") return dateFields.value;
        if (typ === "boolean") return boolFields.value;
        if (typ === "text") return textFields.value;

        return [
            ...numberFields.value,
            ...dateFields.value,
            ...textFields.value,
            ...boolFields.value,
        ];
    };

    watch(
        () => formulaArgs.value.map((v) => v && headerKey(v)),
        (curr, prev) => {
            const specs = chosenFormula.value?.args || [];

            curr.forEach((key, i) => {
                if (specs[i]?.kind === "field" && key && key !== prev?.[i])
                    bumpUsage(formulaArgs.value[i]);
            });
        },
        { deep: true },
    );

    watch(chosenFormula, (formula) => {
        useMultipleFields.value = false;
        if (formula?.arity === "variadic") formulaArgs.value = [];
    });

    const payload = () => {
        if (mode.value === "rollup") {
            const r = rollup.value;

            if (!r.table_id || !r.link_field || (r.op !== "COUNT" && !r.field)) return null;

            return {
                type: "rollup",
                name: "ROLLUP",
                args: [
                    { type: "table", value: r.table_id },
                    { type: "link", value: r.link_field },
                    ...(r.op === "COUNT" ? [] : [{ type: "source", value: r.field }]),
                    { type: "op", value: r.op },
                ],
            };
        }

        if (mode.value === "advanced") {
            const source = expressionSource.value.trim();

            return source
                ? { type: "expression", source: expressionWithIds(source, tableHeaders.value) }
                : null;
        }

        const f = chosenFormula.value;

        if (!f) return null;

        if (f.arity === "variadic") {
            const args =
                (useMultipleFields.value || f.fieldsOnly) && Array.isArray(formulaArgs.value)
                    ? formulaArgs.value.map((v) => ({
                          type: "field",
                          value: v ? headerKey(v) : "",
                      }))
                    : [];

            if (f.separator) args.unshift({ type: "const", value: joinSeparator.value });

            return { name: f.name, args };
        }

        const args = (f.args || []).map((spec, i) => {
            const v = formulaArgs.value[i];

            if (spec.kind === "field") return { type: "field", value: v ? headerKey(v) : "" };

            return { type: "const", value: String(v ?? spec.default ?? "") };
        });

        return { name: f.name, args };
    };

    const loadExpression = (source) => {
        expressionSource.value = expressionWithLabels(source || "", tableHeaders.value);
    };

    const loadRollup = (spec) => {
        const arg = (type) => spec.args?.find((a) => a.type === type)?.value || "";

        rollup.value = {
            table_id: arg("table"),
            link_field: arg("link"),
            field: arg("source"),
            op: arg("op") || "SUM",
        };
    };

    const reset = () => {
        rollup.value = { table_id: "", link_field: "", field: "", op: "SUM" };
        chosenFormula.value = null;
        formulaArgs.value = [];
        useMultipleFields.value = false;
        joinSeparator.value = DEFAULT_SEPARATOR;
        mode.value = "simple";
        expressionSource.value = "";
    };

    return {
        chosenFormula,
        formulaArgs,
        useMultipleFields,
        joinSeparator,
        mode,
        expressionSource,
        rollup,
        loadRollup,
        expressionValidation,
        exampleExpression,
        allHeaders,
        fieldOptionsForArg,
        payload,
        loadExpression,
        reset,
    };
}
