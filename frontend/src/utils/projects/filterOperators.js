// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// The operators a filter row offers for a field, by what the field holds. The
// server's model/workspace_filter_operators.go decides the same, and refuses
// an operator the field does not take.
const OTHER_USAGES = [
    "bool",
    "status",
    "single select",
    "assignee",
    "default_assignee",
    "link",
    "master link",
    "file",
];
const NUMBER_TYPES = [
    "DECIMAL",
    "NUMERIC",
    "INT",
    "BIGINT",
    "SMALLINT",
    "MEDIUMINT",
    "FLOAT",
    "DOUBLE",
];
const TEXT_TYPES = ["TEXT", "VARCHAR", "CHAR", "LONGTEXT", "MEDIUMTEXT", "TINYTEXT"];

export const TEXT_OPERATORS = ["contains", "not_contains", "starts_with", "ends_with"];
export const NUMBER_OPERATORS = ["greater_than", "greater_or_equal", "less_than", "less_or_equal"];
export const DATE_OPERATORS = ["before", "after", "on_or_before", "on_or_after"];

const BASIC = ["is", "is_not", "is_set", "is_not_set"];

export function filterKind(header) {
    if (!header) return "other";

    if (header.linked_id || header.parent_table_id || header.single_select) return "other";

    const usage = header.header_usage || "";

    if (usage === "calculations") {
        if (header.rollup_result === "date") return "date";
        if (header.rollup_result === "text") return "text";

        return "calculated";
    }

    if (OTHER_USAGES.includes(usage)) return "other";

    const type = String(header.header_type || "").toUpperCase();

    if (type === "DATE") return "date";

    if (NUMBER_TYPES.includes(type)) return usage === "default_date" ? "other" : "number";

    if (TEXT_TYPES.includes(type)) return "text";

    return "other";
}

// operatorsFor lists the operators for a kind of field in the order the row
// shows them.
export function operatorsFor(kind) {
    const [is, isNot, isSet, isNotSet] = BASIC;

    switch (kind) {
        case "text":
            return [is, isNot, ...TEXT_OPERATORS, isSet, isNotSet];
        case "number":
            return [is, isNot, ...NUMBER_OPERATORS, "between", isSet, isNotSet];
        case "date":
            return [is, isNot, ...DATE_OPERATORS, "between", isSet, isNotSet];
        case "calculated":
            return [is, isNot, ...TEXT_OPERATORS, ...NUMBER_OPERATORS, "between", isSet, isNotSet];
    }

    return BASIC;
}

// An operator that compares to a day, not to one of the presets the date
// filter of a start or due date offers.
export const isDayOperator = (op, kind) =>
    kind === "date" && (DATE_OPERATORS.includes(op) || op === "between");

export const needsSecondValue = (op) => op === "between";
