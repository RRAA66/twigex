// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Accessors accept both the builder's camelCase and the API's snake_case
// shapes.

import { formFieldType } from "./forms";
import { headerKey } from "./formulas";

const fieldTypeOf = (f) => f.field_type || f.fieldType;
const linkedIdOf = (f) => f.linked_id || f.linkedId;
const singleSelectOf = (f) => f.single_select || f.singleSelect;
const parentTableIdOf = (f) => f.parent_table_id || f.parentTableId;

const COLUMN_POSITIONS = ["full", "left", "right"];

// The placeholder an auto-number field shows before any row has been
// submitted, e.g. prefix "INV-" and padding 4 -> "INV-0001".
export function formatAutoNumberPreview(prefix, padding) {
    return (prefix || "") + String(1).padStart(padding || 4, "0");
}

// A field in either shape, as the form's inputs read one.
export function appFormField(field) {
    const name = headerKey(field);

    return {
        header_name: name,
        label: field.label || name,
        placeholder: field.placeholder || "",
        description: field.description || "",
        required: Boolean(field.required),
        column_position:
            COLUMN_POSITIONS[field.column_position] || field.columnWidth || COLUMN_POSITIONS[0],
        field_type: fieldTypeOf(field) || "",
        linked_id: linkedIdOf(field) || "",
        parent_table_id: parentTableIdOf(field) || "",
        single_select: Boolean(singleSelectOf(field)),
        formula: field.formula || null,
    };
}

export function appFieldType(field) {
    return formFieldType(appFormField(field));
}
