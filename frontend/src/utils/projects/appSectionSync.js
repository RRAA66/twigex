// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Shared by AppBuilderView.vue's Preview tab and PublicApp.vue's live public
// page: the same section-sync/totals logic applied to two different reactive
// data stores (previewData vs formData). Field/section accessors fall back
// between the builder's internal camelCase shape and the public API's raw
// snake_case shape, so one implementation serves both without either side
// remapping its data. Each function takes the section list to operate over
// as a parameter rather than assuming one — the two callers intentionally
// pass different lists (all sections vs. visible-only) and that difference
// is preserved, not unified.
//
// Deliberately NOT included here: makeEmptyRow/makePreviewRow — the pair
// differs in actual behavior (one filters hidden/system fields, the other
// doesn't), so they stay separate rather than risk changing either one.
//
// applyLinkedFieldChange was ALSO found to differ between the two callers
// (PublicApp.vue narrowed a multi-select field's own value down to its
// last-picked item, losing every other selection; the Preview tab's version
// below did not) — confirmed to be a real bug in PublicApp.vue, not an
// intentional difference, and fixed here to the Preview tab's behavior, the
// one consistent with how Grid view's own linked fields work (ChangeTaskLinks
// takes a list of ids to add/remove, not a single value).

import { evaluateFormulaForRow, headerKey, toNumber } from "./formulas";

// Columns every workspace task table has that a section never shows as one
// of its own fields.
export const SYSTEM_FIELDS = ["created_by", "created_at", "updated_at", "deleted_at", "id"];

const sectionType = (s) => s.section_type || s.sectionType;
const aggregationRules = (s) => s.aggregation_rules || s.aggregationRules || [];
const nameFillSectionId = (s) => s.name_fill_section_id || s.nameFillSectionId;
const nameFillField = (s) => s.name_fill_field || s.nameFillField;
const fieldTypeOf = (f) => f.field_type || f.fieldType;
const linkedIdOf = (f) => f.linked_id || f.linkedId;
const fetchFromFieldOf = (f) => f.fetch_from_field || f.fetchFromField;
const fetchFromColOf = (f) => f.fetch_from_col || f.fetchFromCol;
const visibilityRuleOf = (f) => f.visibility_rule || f.visibilityRule;
const triggerFieldOf = (r) => r.trigger_field || r.triggerField;
const conditionsOf = (r) => r.conditions;
const columnWidthOf = (f) => f.column_width || f.columnWidthPx;
const tableColumnOf = (f) => (f.table_column !== undefined ? f.table_column : f.tableColumn);
const singleSelectOf = (f) => f.single_select || f.singleSelect;
const parentTableIdOf = (f) => f.parent_table_id || f.parentTableId;

// Repeating-table column width, in px: a field's own saved width if it's
// ever been resized, else a sensible default for its type — a linked/
// assignee picker needs more room than a checkbox, for instance. Mirrors
// how Airtable/monday-style tables pick a default before the user resizes.
const DEFAULT_TABLE_COLUMN_WIDTHS = {
    "single-select": 160,
    "multi-select": 180,
    assignee: 150,
    "master-link": 160,
    url: 160,
    date: 130,
    decimal: 100,
    calculated: 100,
    number: 90,
    checkbox: 70,
};

// The placeholder an auto-number field shows before any row has been
// submitted, e.g. prefix "INV-" and padding 4 -> "INV-0001".
export function formatAutoNumberPreview(prefix, padding) {
    return (prefix || "") + String(1).padStart(padding || 4, "0");
}

// A repeating section's table columns, in display order — shared by the
// header row and every data row so both stay in sync, and by the resize
// handler so it can look a column up by field.
export function tableColumns(section) {
    return (section.fields || []).filter(
        (f) => f.visible && !SYSTEM_FIELDS.includes(headerKey(f)) && tableColumnOf(f) !== false,
    );
}

export function tableColumnWidth(field) {
    return (
        columnWidthOf(field) || DEFAULT_TABLE_COLUMN_WIDTHS[resolveSectionFieldType(field)] || 140
    );
}

export function resolveSectionFieldType(field) {
    const ft = fieldTypeOf(field) || "";

    if (ft === "calculations") return "calculated";
    if (ft === "default_date" || ft === "date") return "date";
    if (ft === "assignee" || ft === "default_assignee") return "assignee";
    if (ft === "url") return "url";
    if (ft === "bool" || ft === "checkbox") return "checkbox";
    if (ft === "number") return "number";
    if (ft === "decimal") return "decimal";
    if (ft === "master link") return "master-link";
    if (ft === "file") return "file";
    // Keyed off the relationship's own single-select flag, not the
    // field_type string — a real field can have an empty field_type
    // despite a real linked_id (seen in demo data), and a "link" field
    // constrained to one record (single_link) is single-select too, not
    // just the dedicated "single select"/"status" field types.
    if (linkedIdOf(field)) return singleSelectOf(field) ? "single-select" : "multi-select";

    return "text";
}

// The linked-item picker's table id: a field linking to another real table
// (field_type "link", or no field_type recorded at all — seen on a real
// field created before field_type was always set) has linked_id set to
// the relationship's own id, not a real workspace_tables row, so the picker
// needs parent_table_id instead — regardless of whether the relationship is
// constrained to one record (single_link) or not. "status" and the
// dedicated "single select" field type are the opposite: linked_id already
// is their real backing options table, and parent_table_id (though present
// on them too) points elsewhere and must not be used for item lookup.
export function linkedPickerTableId(field) {
    const ft = fieldTypeOf(field);

    if (ft === "status" || ft === "single select") {
        return linkedIdOf(field);
    }

    return parentTableIdOf(field) || linkedIdOf(field);
}

// Recomputes every "calculations"-type field in a section's rows via the
// formula engine, writing the result back onto each row in place.
export function recomputeSectionCalcFields(dataStore, sectionId, section) {
    const rows = dataStore[sectionId] || [];
    const calcFields = (section.fields || []).filter((f) => fieldTypeOf(f) === "calculations");

    if (!calcFields.length) return;
    for (const row of rows) {
        for (const field of calcFields) {
            const val = evaluateFormulaForRow(field, row, section.fields || []);

            row[headerKey(field)] = val === "" ? "" : String(val);
        }
    }
}

// Reduces a list of numbers the same way for every aggregation op, so the
// client-side live preview and the server's authoritative recompute
// (app/workspace_apps.go) agree on the exact same result.
export function reduceAggregateValues(op, values) {
    if (!values.length) return 0;
    if (op === "AVERAGE") return values.reduce((a, b) => a + b, 0) / values.length;
    if (op === "MIN") return Math.min(...values);
    if (op === "MAX") return Math.max(...values);

    return values.reduce((a, b) => a + b, 0); // SUM, and the default for an unknown op
}

// Aggregates a repeating section's rows into a (usually hidden) field on a
// form section, per that form section's configured aggregation rules.
export function syncCrossSectionAggregation(dataStore, sections) {
    for (const section of sections) {
        const rules = aggregationRules(section);

        if (!rules.length || sectionType(section) !== "form") continue;
        const formRow = (dataStore[section.id] || [])[0];

        if (!formRow) continue;
        for (const rule of rules) {
            const srcRows = dataStore[rule.source_section_id] || [];
            const values = srcRows.map((row) => toNumber(row[rule.source_field]) || 0);
            const result = reduceAggregateValues(rule.op, values);

            formRow[rule.target_field] = String(Math.round(result * 100) / 100);
        }
    }
}

// A name-fill (or fetch-from) source field can be a linked-record picker,
// whose value is the picked item's object (or, for multi-select, an array of
// them) rather than a plain scalar — fall back to the item's own display
// name instead of stringifying the object itself.
function displayValueOf(val) {
    const item = Array.isArray(val) ? val[val.length - 1] : val;

    if (item != null && typeof item === "object") return item.name ?? "";

    return item;
}

// If a section's "name" field is hidden and a name-fill source is
// configured, copies that source value into "name" on each row.
export function syncNameFill(dataStore, sections) {
    for (const section of sections) {
        const fillSectionId = nameFillSectionId(section);
        const fillField = nameFillField(section);

        if (!fillSectionId || !fillField) continue;
        const nameField = (section.fields || []).find((f) => headerKey(f) === "name");

        if (!nameField || nameField.visible !== false) continue;
        const srcRows = dataStore[fillSectionId] || [];
        const dstRows = dataStore[section.id] || [];

        if (fillSectionId === section.id) {
            for (const row of dstRows) {
                const val = displayValueOf(row[fillField]);

                if (val != null && val !== "") row["name"] = String(val);
            }
        } else {
            const srcVal = displayValueOf(srcRows[0]?.[fillField]);

            if (srcVal == null || srcVal === "") continue;
            for (const row of dstRows) {
                if (row["name"] !== String(srcVal)) row["name"] = String(srcVal);
            }
        }
    }
}

// [{label, value}] for the form section's aggregation rules, zero values
// filtered out — what the "totals" summary block displays.
export function computeAggregatedTotals(dataStore, sections) {
    const formSection = sections.find((s) => sectionType(s) === "form");

    if (!formSection) return [];
    const rules = aggregationRules(formSection);

    if (!rules.length) return [];
    const formRow = (dataStore[formSection.id] || [])[0];

    if (!formRow) return [];
    const fieldMap = Object.fromEntries((formSection.fields || []).map((f) => [headerKey(f), f]));

    return rules
        .map((rule) => ({
            label: fieldMap[rule.target_field]?.label || rule.target_field,
            value: Math.round((toNumber(formRow[rule.target_field]) || 0) * 100) / 100,
        }))
        .filter((item) => item.value !== 0);
}

// {fields, totals} for a repeating section's footer row — sums only visible
// "calculations"-type fields, since summing raw qty/price is meaningless.
export function computeSectionTotals(dataStore, section) {
    const rows = dataStore[section.id] || [];

    if (!rows.length) return null;
    const numFields = (section.fields || []).filter(
        (f) => f.visible && fieldTypeOf(f) === "calculations",
    );

    if (!numFields.length) return null;
    const totals = {};

    for (const f of numFields) {
        const key = headerKey(f);

        totals[key] = rows.reduce((sum, row) => sum + (toNumber(row[key]) || 0), 0);
    }

    return { fields: numFields, totals };
}

// Whether a field's visibility_rule (if any) currently holds against a row
// in the same section. A field with no rule is always visible. Mirrors
// app/workspace_apps.go's visibilityRuleMet exactly, so the live builder/
// preview/public-page show-hide matches what the backend will actually
// enforce for a required field's conditional requirement.
// A linked/single-select field's live row value is the picker's own
// {id, name} object (or an array of them for multi-select) until the row is
// normalized for submission — the same shape normalizeRow in
// usePublicAppSubmit.js flattens, so a condition comparing against a picked
// record's id must unwrap it the same way, not stringify the object itself.
function fieldValueText(raw) {
    if (raw == null) return "";
    if (Array.isArray(raw)) {
        return raw.map((v) => (v && typeof v === "object" ? (v.id ?? v.name ?? "") : v)).join(",");
    }

    if (typeof raw === "object") return String(raw.id ?? raw.name ?? "");

    return String(raw);
}

// A field's value as the backend submission payload expects it: a linked
// field's {id, name} (or array of them) flattened to an id/comma-joined-ids
// string, anything else passed through as-is (unlike fieldValueText above,
// this keeps a number a number — it's for the value actually submitted, not
// for comparing against a condition's stored string).
export function normalizeFieldValue(v) {
    if (v && typeof v === "object" && !Array.isArray(v)) {
        return v.id || v.name || "";
    }

    if (Array.isArray(v)) {
        return v.map((x) => (x && typeof x === "object" ? x.id || x.name : x)).join(",");
    }

    return v ?? "";
}

function conditionMet(triggerField, operator, value, row) {
    const val = fieldValueText(row?.[triggerField]);

    switch (operator) {
        case "equals":
            return val === value;
        case "not_equals":
            return val !== value;
        case "contains":
            return val.includes(value);
        case "is_empty":
            return val === "";
        case "is_not_empty":
            return val !== "";
        default:
            return true;
    }
}

// Mirrors app/workspace.go's visibilityRuleMet exactly, including the
// AND/OR multi-condition shape — see VisibilityRule's doc there for the
// two mutually-exclusive shapes a rule can hold.
export function isFieldVisible(field, row) {
    const rule = visibilityRuleOf(field);

    if (!rule) return true;
    const conditions = conditionsOf(rule);

    if (Array.isArray(conditions) && conditions.length) {
        const or = (rule.combinator || "").toLowerCase() === "or";

        for (const c of conditions) {
            const met = conditionMet(triggerFieldOf(c), c.operator, c.value, row);

            if (or && met) return true;
            if (!or && !met) return false;
        }

        return !or;
    }

    return conditionMet(triggerFieldOf(rule), rule.operator, rule.value, row);
}

// Applies a linked/single-select field's new value to a row. The field's own
// value is always exactly what the picker emitted (the full array for a
// multi-select field, matching Grid view's own linked fields, which store a
// set of ids via a junction table, not a single value). If the picked value
// resolves to an object (the single-select case, or the last-picked item for
// multi-select), any sibling field configured to "fetch from" this one has
// its value copied from that object's matching column.
export function applyLinkedFieldChange(dataStore, section, rowIdx, field, newValue) {
    const key = headerKey(field);
    const row = dataStore[section.id][rowIdx];

    row[key] = newValue;
    const item = Array.isArray(newValue)
        ? newValue[newValue.length - 1]
        : newValue && typeof newValue === "object"
          ? newValue
          : null;

    for (const f of section.fields || []) {
        if (fetchFromFieldOf(f) !== key) continue;
        const col = fetchFromColOf(f);

        if (!col) continue;
        const val = item ? item[col] : "";

        row[headerKey(f)] = val != null ? String(val) : "";
    }
}
