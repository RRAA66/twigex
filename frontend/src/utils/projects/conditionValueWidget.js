// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// conditionValueWidgetKind decides which value-input widget a visibility
// condition should show, from the trigger field's type and the chosen
// operator — shared by App Builder's and Form View's condition editors.
// Mirrors Grid View's Filter panel: a link-style field is detected by
// having a resolvable target table (linkedId/parentTableId), not by its
// field_type string, since that string can be blank even on a real linked
// field (seen on demo data) while the relationship ids are still present.
export function conditionValueWidgetKind(fieldType, operator, linkedId, parentTableId) {
    if (["is_empty", "is_not_empty"].includes(operator)) return "none";
    if (operator === "contains") return "text";

    if (fieldType === "status") return "status";
    if (linkedId || parentTableId) return "linked";

    switch (fieldType) {
        case "date":
        case "default_date":
            return "date";
        case "assignee":
        case "default_assignee":
            return "assignee";
        case "bool":
        case "checkbox":
            return "checkbox";
        default:
            return "text";
    }
}
