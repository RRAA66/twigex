// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Accessors accept both the builder's camelCase and the API's snake_case
// shapes.

import { formFieldType, headerLabel } from "./forms";
import {
    evaluateFormulaForRow,
    formatCellValue,
    headerKey,
    normalizeFormulaSpec,
    roundDecimals,
    stripQuotes,
    toNumber,
} from "./formulas";
import { setFieldDay } from "./setFields";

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
const setFormulaOf = (f) => f.set_formula || f.setFormula || null;
const visibilityRuleOf = (f) => f.visibility_rule || f.visibilityRule;
const triggerFieldOf = (r) => r.trigger_field || r.triggerField;
const conditionsOf = (r) => r.conditions;
const columnWidthOf = (f) => f.column_width || f.columnWidthPx;
const tableColumnOf = (f) => (f.table_column !== undefined ? f.table_column : f.tableColumn);
const singleSelectOf = (f) => f.single_select || f.singleSelect;
const displayNameOf = (f) => f.display_name || f.displayName;
const parentTableIdOf = (f) => f.parent_table_id || f.parentTableId;
const tableIdOf = (s) => s.table_id || s.tableId;
const linesLinkFieldOf = (s) => s.lines_link_field || s.linesLinkField;

const COLUMN_POSITIONS = ["full", "left", "right"];

// A field's saved width in px, else a default for its type.
const DEFAULT_TABLE_COLUMN_WIDTHS = {
    "single-select": 160,
    link: 180,
    assignee: 150,
    "master-link": 160,
    url: 160,
    date: 130,
    decimal: 100,
    calculated: 100,
    number: 80,
    checkbox: 70,
};

// The placeholder an auto-number field shows before any row has been
// submitted, e.g. prefix "INV-" and padding 4 -> "INV-0001".
export function formatAutoNumberPreview(prefix, padding) {
    return (prefix || "") + String(1).padStart(padding || 4, "0");
}

// withoutServerFilledLinks hides a repeating row's link to the row the
// app's form section creates: the server links it to that new row whatever
// is picked. Like the server, it does so only when there is one form, so the
// parent is plain.
export function withoutServerFilledLinks(sections) {
    const forms = sections.filter(
        (s) => sectionType(s) === "form" && (s.fields || []).some((f) => f.visible),
    );

    if (forms.length !== 1) return sections;

    const parentTable = forms[0].table_id || forms[0].tableId;
    const filled = (f) =>
        linkedIdOf(f) &&
        !["status", "single select"].includes(fieldTypeOf(f)) &&
        parentTableIdOf(f) === parentTable;

    return sections.map((s) =>
        sectionType(s) === "repeating" && (s.fields || []).some(filled)
            ? { ...s, fields: s.fields.map((f) => (filled(f) ? { ...f, visible: false } : f)) }
            : s,
    );
}

const MONEY_FUNCTIONS = [
    "SUM",
    "AVERAGE",
    "MIN",
    "MAX",
    "PRODUCT",
    "SUBTRACT",
    "DIVIDE",
    "ABS",
    "TAX_TOTAL",
    "TAX_AMOUNT",
];

// withCalcDecimals gives a Simple calculation that works out an amount from
// a decimal field that field's two decimals, so 3.5 shows as 3.50 beside it.
export function withCalcDecimals(fields) {
    const decimals = new Set(
        fields.filter((f) => fieldTypeOf(f) === "decimal").map((f) => headerKey(f)),
    );

    return fields.map((f) => {
        if (fieldTypeOf(f) !== "calculations") return f;

        const spec = normalizeFormulaSpec(f.formula);

        if (!MONEY_FUNCTIONS.includes(String(spec?.name || "").toUpperCase())) return f;

        const readsDecimal = (spec.args || []).some(
            (a) => a?.type === "field" && decimals.has(stripQuotes(a.value)),
        );

        return readsDecimal ? { ...f, decimals: 2 } : f;
    });
}

// withNewRowStatuses narrows a section's status picker to the statuses the
// server says the user's role lets a new row start in.
export function withNewRowStatuses(sections) {
    if (!sections.some((s) => Array.isArray(s.new_row_statuses))) return sections;

    return sections.map((s) =>
        Array.isArray(s.new_row_statuses)
            ? {
                  ...s,
                  fields: (s.fields || []).map((f) =>
                      headerKey(f) === "status" ? { ...f, allowed_options: s.new_row_statuses } : f,
                  ),
              }
            : s,
    );
}

// The submitter must give the Name of a row no rule of its table names, so
// the page shows it and marks it as it marks a required field, also in an
// app saved hiding it before the server asked for a Name.
export function withNameRequired(sections) {
    return sections.map((s) => {
        const named = nameFillField(s) || !["form", "repeating"].includes(sectionType(s));
        const asked = (f) => headerKey(f) === "name" && !f.read_only;

        if (named || !(s.fields || []).some(asked)) return s;

        const shown = (f) =>
            f.visible
                ? { ...f, required: true }
                : { ...f, visible: true, required: true, table_column: true };

        return { ...s, fields: s.fields.map((f) => (asked(f) ? shown(f) : f)) };
    });
}

// Shared by the header, every row and the resize handler so they stay in
// step.
export function tableColumns(section) {
    return (section.fields || []).filter(
        (f) => f.visible && !SYSTEM_FIELDS.includes(headerKey(f)) && tableColumnOf(f) !== false,
    );
}

export function rowFields(section, row) {
    return (section.fields || []).filter(
        (f) =>
            f.visible &&
            !SYSTEM_FIELDS.includes(headerKey(f)) &&
            isFieldVisible(f, row, section.fields),
    );
}

// What an auto-number field shows before the server fills it in. autoNumber
// is {field, text, cellText}, cellText for the narrow table cells.
export function autoNumberText(autoNumber, field, cell = false) {
    if (!autoNumber || headerKey(field) !== autoNumber.field) return null;

    return cell ? autoNumber.cellText : autoNumber.text;
}

export function tableColumnWidth(field) {
    return columnWidthOf(field) || DEFAULT_TABLE_COLUMN_WIDTHS[appFieldType(field)] || 180;
}

// The labels the built-in columns get when they are added to a section, as
// the server or the builder names them.
const BUILT_IN_LABELS = {
    name: "Name",
    status: "Status",
    assignee: "Assignee",
    start_date: "Start Date",
    due_date: "Due Date",
    description: "Description",
};

const plainLabel = (label) =>
    label
        .trim()
        .toLowerCase()
        .replace(/[\s_]+/g, " ");

// appFieldLabel is the label an app shows for a field: a built-in column's
// default label in the user's language, a label someone typed as typed, or
// else the table field's name.
export function appFieldLabel(field, translate) {
    const name = headerKey(field);
    const label = field.label || "";
    const builtIn = BUILT_IN_LABELS[name];

    if (builtIn && (!label || [name, builtIn].some((d) => plainLabel(d) === plainLabel(label)))) {
        return headerLabel({ name }, translate);
    }

    return label || displayNameOf(field) || name;
}

// A field in either shape, as the form's inputs read one.
export function appFormField(field) {
    const name = headerKey(field);

    return {
        header_name: name,
        label: field.label || displayNameOf(field) || name,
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

// storedNumber is a number or decimal answer as its column keeps it: no
// decimals or two, rounded half away from zero as the database does, from
// the digits typed rather than a float. Anything else is left as it is.
export function storedNumber(value, type) {
    const text = String(value ?? "").trim();
    const m = /^(-?)(\d*)(?:\.(\d*))?$/.exec(text);

    if (!m || (!m[2] && !m[3])) return value;
    const places = type === "number" ? 0 : 2;
    const digits = (m[2] || "0") + (m[3] || "").padEnd(places + 1, "0").slice(0, places + 1);
    let scaled = BigInt(digits.slice(0, -1));

    if (Number(digits.slice(-1)) >= 5) scaled += 1n;
    const whole = scaled.toString().padStart(places + 1, "0");
    const sign = m[1] && scaled !== 0n ? "-" : "";

    return places ? `${sign}${whole.slice(0, -places)}.${whole.slice(-places)}` : `${sign}${whole}`;
}

// A calculation reads only the answers the row shows, as the server does,
// and numbers as they will be stored, as the grid then shows them.
export function recomputeSectionCalcFields(dataStore, sectionId, section) {
    const rows = dataStore[sectionId] || [];
    // A rollup or lookup is filled from the linked rows, not from the row,
    // which may not show it.
    const calcFields = (section.fields || []).filter(
        (f) =>
            fieldTypeOf(f) === "calculations" && normalizeFormulaSpec(f.formula)?.type !== "rollup",
    );
    const setFields = (section.fields || []).filter(setFormulaOf);

    if (!calcFields.length && !setFields.length) return;
    for (const row of rows) {
        for (const field of calcFields) {
            const val = evaluateFormulaForRow(
                field,
                shownRowOf(section, row),
                section.fields || [],
            );

            if (val instanceof Date) row[headerKey(field)] = formatCellValue(val);
            else row[headerKey(field)] = val === "" ? "" : String(val);
        }

        // The table's rules set the field on save; the page shows the day
        // they will.
        for (const field of setFields) {
            row[headerKey(field)] = setFieldDay(
                setFormulaOf(field),
                shownRowOf(section, row),
                section.fields || [],
            );
        }
    }
}

function shownRowOf(section, row) {
    // A hidden field fetched from a picked record is still saved, and a
    // hidden lookup still read, so the calculation reads it as the server
    // does.
    const fetched = (section.fields || []).filter(
        (f) =>
            !f.visible &&
            (fetchFromFieldOf(f) || isLookup(f)) &&
            !SYSTEM_FIELDS.includes(headerKey(f)),
    );
    const shown = [...rowFields(section, row), ...fetched];

    return Object.fromEntries(
        shown.map((f) => {
            const type = fieldTypeOf(f);
            const v = row[headerKey(f)];

            return [
                headerKey(f),
                type === "number" || type === "decimal" ? storedNumber(v, type) : v,
            ];
        }),
    );
}

// Must match reduceAggregateValues in app/workspace_apps.go, or the preview
// and the saved total disagree.
export function reduceAggregateValues(op, values) {
    if (!values.length) return 0;
    if (op === "AVERAGE") return values.reduce((a, b) => a + b, 0) / values.length;
    if (op === "MIN") return Math.min(...values);
    if (op === "MAX") return Math.max(...values);

    return values.reduce((a, b) => a + b, 0);
}

// A whole number or decimal answer adds up as its column will keep it.
function savedNumber(value, field) {
    const type = field ? fieldTypeOf(field) : "";

    return toNumber(type === "number" || type === "decimal" ? storedNumber(value, type) : value);
}

export function syncCrossSectionAggregation(dataStore, sections, keepRow = () => true) {
    for (const section of sections) {
        const rules = aggregationRules(section);

        if (!rules.length || sectionType(section) !== "form") continue;
        const formRow = (dataStore[section.id] || [])[0];

        if (!formRow) continue;
        for (const rule of rules) {
            const srcSection = sections.find((s) => s.id === rule.source_section_id);
            const srcRows = (dataStore[rule.source_section_id] || []).filter(
                (row) => !srcSection || keepRow(srcSection, row),
            );
            const source = (srcSection?.fields || []).find(
                (f) => headerKey(f) === rule.source_field,
            );
            const values = srcRows.map((row) => savedNumber(row[rule.source_field], source) || 0);
            const result = reduceAggregateValues(rule.op, values);

            formRow[rule.target_field] = String(Math.round(result * 100) / 100);
        }
    }
}

const NUMERIC_TYPES = ["number", "decimal", "calculations"];

// What a form's rollup of the lines the page adds with it will be once they
// are saved, as rollupText in app/workspace_rollups.go shows it; null for a
// rollup the page cannot work out, which then shows after the save.
function lineRollupOf(field, sections, dataStore, keepRow) {
    if (fieldTypeOf(field) !== "calculations") return null;
    const spec = normalizeFormulaSpec(field.formula);

    if (spec?.type !== "rollup") return null;
    const arg = (type) => (spec.args || []).find((a) => a.type === type)?.value;
    const op = arg("op");
    const lines = sections.find(
        (s) =>
            sectionType(s) === "repeating" &&
            tableIdOf(s) === arg("table") &&
            (!linesLinkFieldOf(s) || linesLinkFieldOf(s) === arg("link")),
    );

    if (!lines) return null;
    const rows = (dataStore[lines.id] || []).filter((row) => keepRow(lines, row));

    if (op === "COUNT") return String(rows.length);
    const source = (lines.fields || []).find((f) => headerKey(f) === arg("source"));

    if (!source) return null;
    const values = rows
        .map((row) => row[headerKey(source)])
        .filter((v) => v != null && String(v).trim() !== "");

    if (op === "COUNTA") return String(values.length);
    if (!["SUM", "AVERAGE", "MIN", "MAX"].includes(op)) return null;
    if (!NUMERIC_TYPES.includes(fieldTypeOf(source))) return null;
    const numbers = values.map((v) => savedNumber(v, source)).filter(Number.isFinite);

    if (!numbers.length) return op === "SUM" ? "0" : "";

    return String(roundDecimals(reduceAggregateValues(op, numbers), 2));
}

// Fills in each form's rollups of the lines the page adds with it, and gives
// the form sections it filled, whose calculations then read them.
export function syncLineRollups(dataStore, sections, keepRow = () => true) {
    const filled = [];

    for (const section of sections) {
        if (sectionType(section) !== "form") continue;
        const formRow = (dataStore[section.id] || [])[0];

        if (!formRow) continue;
        let changed = false;

        for (const field of section.fields || []) {
            const value = lineRollupOf(field, sections, dataStore, keepRow);

            if (value === null) continue;
            formRow[headerKey(field)] = value;
            changed = true;
        }

        if (changed) filled.push(section);
    }

    return filled;
}

// A linked picker's value is the picked record, so use its name rather than
// stringify it.
function displayValueOf(val) {
    const item = Array.isArray(val) ? val[val.length - 1] : val;

    if (item != null && typeof item === "object") return item.name ?? "";

    return item;
}

// A section that adds rows to a table that names none by a rule needs the
// Name field shown: every row gets a Name, and the submitter gives it.
export function sectionLacksName(section) {
    if (sectionType(section) === "list" || nameFillField(section)) return false;

    return !(section.fields || []).some((f) => headerKey(f) === "name" && f.visible !== false);
}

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

// The fields a section's totals fill in on submit.
export function aggregationTargets(section) {
    return new Set(aggregationRules(section).map((rule) => rule.target_field));
}

// The totals the forms work out from sourceSectionId's rows, shown once
// below those rows: each shown total, and a hidden one only when not 0.
export function computeAggregatedTotals(dataStore, sections, sourceSectionId) {
    const items = [];

    for (const section of sections) {
        if (sectionType(section) !== "form") continue;
        const formRow = (dataStore[section.id] || [])[0];

        if (!formRow) continue;
        const fieldMap = Object.fromEntries((section.fields || []).map((f) => [headerKey(f), f]));

        for (const rule of aggregationRules(section)) {
            if (rule.source_section_id !== sourceSectionId) continue;
            const field = fieldMap[rule.target_field];
            const value = Math.round((toNumber(formRow[rule.target_field]) || 0) * 100) / 100;

            if (field?.visible || value !== 0) {
                items.push({
                    label: field?.label || (field && displayNameOf(field)) || rule.target_field,
                    value,
                });
            }
        }
    }

    return items;
}

// The columns of sourceSectionId a form adds up into one of its totals: their
// own column total would show the same figure twice.
export function summedColumns(sections, sourceSectionId) {
    const columns = new Set();

    for (const section of sections) {
        for (const rule of aggregationRules(section)) {
            if (rule.source_section_id === sourceSectionId && (rule.op || "SUM") === "SUM") {
                columns.add(rule.source_field);
            }
        }
    }

    return columns;
}

// A calculation's error value as its cell holds it.
const ERROR_TEXT = /^#(?:DIV\/0!|VALUE!|NUM!|N\/A|REF!|NAME\?)$/;

// columnTotal adds up a calculation's column as a spreadsheet does: an error
// value in a column of numbers is its total, and a calculation that gives
// text or TRUE/FALSE has none (null).
export function columnTotal(values) {
    let total = null;
    let error = null;

    for (const v of values) {
        const text = String(v ?? "").trim();

        if (ERROR_TEXT.test(text)) error ??= text;
        else if (text !== "" && Number.isFinite(Number(text))) total = (total ?? 0) + Number(text);
    }

    return total !== null && error ? error : total;
}

// A total shows with two decimals, an error value as it is.
export function totalText(value) {
    return typeof value === "number" ? value.toFixed(2) : String(value ?? "");
}

// Only calculations fields are summed: a sum of raw qty or price means
// nothing.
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
        const total = columnTotal(rows.map((row) => row[key]));

        if (total !== null) totals[key] = total;
    }

    const totaled = numFields.filter((f) => headerKey(f) in totals);

    return totaled.length ? { fields: totaled, totals } : null;
}

export function sectionTotalItems(dataStore, section, skip = new Set()) {
    const result = computeSectionTotals(dataStore, section);

    if (!result) return [];

    return result.fields
        .filter((f) => !skip.has(headerKey(f)))
        .map((f) => ({
            label: f.label || displayNameOf(f) || headerKey(f),
            value: result.totals[headerKey(f)],
        }));
}

export function normalizeFieldValue(v) {
    if (v && typeof v === "object" && !Array.isArray(v)) {
        return v.id || v.name || "";
    }

    if (Array.isArray(v)) {
        return v.map((x) => (x && typeof x === "object" ? x.id || x.name : x)).join(",");
    }

    return v ?? "";
}

// A select field is read by its option's name, as the server and the
// builder's picker keep it.
function ruleValue(raw, trigger) {
    if (trigger && appFieldType(trigger) === "single-select") {
        const item = Array.isArray(raw) ? raw[0] : raw;

        if (item && typeof item === "object") return item.name ?? "";
    }

    return normalizeFieldValue(raw);
}

// The server compares a value as it was sent, a link's ids joined by commas,
// so the form's own reading, one value per linked row, would not agree.
function conditionMet(triggerField, operator, value, row, fields) {
    const trigger = fields?.find((f) => headerKey(f) === triggerField);
    const val = String(ruleValue(row?.[triggerField], trigger));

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

// Must match visibilityRuleMet in app/workspace.go. fields are the
// section's, to tell a select field by its type.
export function isFieldVisible(field, row, fields = []) {
    const rule = visibilityRuleOf(field);

    if (!rule) return true;
    const conditions = conditionsOf(rule);

    if (Array.isArray(conditions) && conditions.length) {
        const or = (rule.combinator || "").toLowerCase() === "or";

        for (const c of conditions) {
            const met = conditionMet(triggerFieldOf(c), c.operator, c.value, row, fields);

            if (or && met) return true;
            if (!or && !met) return false;
        }

        return !or;
    }

    return conditionMet(triggerFieldOf(rule), rule.operator, rule.value, row, fields);
}

function isLookup(field) {
    if (fieldTypeOf(field) !== "calculations") return false;
    const spec = normalizeFormulaSpec(field.formula);

    return (
        spec?.type === "rollup" &&
        (spec.args || []).some((a) => a.type === "op" && a.value === "LOOKUP")
    );
}

// The field of the picked record a lookup of the section shows, when it
// looks up through the link key; "" for any other field.
function lookupSourceOf(field, key) {
    if (fieldTypeOf(field) !== "calculations") return "";
    const spec = normalizeFormulaSpec(field.formula);

    if (spec?.type !== "rollup") return "";
    const arg = (type) => (spec.args || []).find((a) => a.type === type)?.value;

    return arg("op") === "LOOKUP" && arg("link") === key ? arg("source") || "" : "";
}

// A multi-select keeps the whole picked array, as Grid's junction-table
// links do; fetch-from fields and lookups copy from the last picked record.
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
        const source = lookupSourceOf(f, key);

        if (source) {
            const val = item ? item[source] : "";

            row[headerKey(f)] = val != null ? String(val) : "";
            continue;
        }

        if (fetchFromFieldOf(f) !== key) continue;
        const col = fetchFromColOf(f);

        if (!col) continue;
        const val = item ? item[col] : "";

        row[headerKey(f)] = val != null ? String(val) : "";
    }
}
