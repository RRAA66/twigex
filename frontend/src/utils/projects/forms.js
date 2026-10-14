// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { t } from "@/i18n/index.js";

const DEFAULT_FIELD_NAMES = {
    id: "projects.grid_view.id",
    name: "projects.grid_view.name",
    status: "projects.grid_view.status",
    assignee: "projects.grid_view.assignee",
    description: "projects.grid_view.description",
    start_date: "projects.grid_view.start_date",
    due_date: "projects.grid_view.due_date",
    created_at: "projects.grid_view.created_at",
    updated_at: "projects.grid_view.updated_at",
    created_by: "projects.grid_view.created_by",
};

// A table field's label: the built-in default field's translated name, else
// its own display name (unwrapped from the backend's nullable string shape,
// same as fieldLabel in rows.js), else its column name.
export function resolveDisplayName(h) {
    if (!h) return "";
    if (DEFAULT_FIELD_NAMES[h.name]) return t.value(DEFAULT_FIELD_NAMES[h.name]);
    const display = typeof h.display_name === "string" ? h.display_name : h.display_name?.String;

    return display || h.name;
}

export function getHeader(allHeaders, headerId) {
    return allHeaders.find((h) => h.id === headerId) || null;
}

export function getHeaderName(allHeaders, headerId) {
    const h = getHeader(allHeaders, headerId);

    return h ? resolveDisplayName(h) : headerId;
}

// Looks up a header by field object. Falls back to header_name if header_id
// is empty (Go omitempty).
export function getHeaderByField(allHeaders, field) {
    if (!field) return null;
    if (field.header_id) {
        const h = allHeaders.find((h) => h.id === field.header_id);

        if (h) return h;
    }

    if (field.header_name) {
        return allHeaders.find((h) => h.name === field.header_name) || null;
    }

    return null;
}

// resolveFieldType maps a table field's usage token — a header's
// header_usage, or a public form field-def's field_type — to the one
// category a form input renders by. linkedId disambiguates the two tokens
// that mean "linked to another table" between a single and a multi pick.
export function resolveFieldType(usage, linkedId) {
    const value = (usage || "").toLowerCase();

    if (value === "bool" || value === "checkbox") return "checkbox";
    if (value === "date" || value === "default_date") return "date";
    if (value === "assignee" || value === "default_assignee") return "assignee";
    if (value === "url") return "url";
    if (value === "master link") return "master-link";
    if ((value === "single select" || value === "status") && linkedId) return "single-select";
    if (value === "link") return "multi-select";
    if (value === "number") return "number";
    if (value === "decimal") return "decimal";
    if (value === "file") return "file";

    return "text";
}

// fieldInputType is the form-builder's view of a header's type: it reads
// header_type/header_usage directly, since header_name "color" and the
// linked_id + single_select combination aren't expressed in resolveFieldType's
// usage-token vocabulary.
export function fieldInputType(allHeaders, field) {
    const h =
        typeof field === "string"
            ? getHeader(allHeaders, field)
            : getHeaderByField(allHeaders, field);

    if (!h) return "text";
    if (h.header_type === "TINYINT") return "checkbox";
    if (h.header_type === "DATE") return "date";
    if (h.header_usage === "default_date" || ["start_date", "due_date"].includes(h.header_name))
        return "date";
    if (h.header_usage === "color" || h.header_name === "color") return "color";
    if (h.header_usage === "master link") return "master-link";
    if (h.linked_id && h.linked_id !== "")
        return h.single_select ? "single-select" : "multi-select";
    if (h.header_type === "INT" || h.header_type === "BIGINT") return "number";
    if (h.header_type === "DECIMAL") return "decimal";

    return resolveFieldType(h.header_usage);
}

// normalizeLinkedSelection reads a linked-field value, which may be null, a
// single {id, name, ...} item or an array of them, into one shape every
// linked-field display reads from.
export function normalizeLinkedSelection(modelValue) {
    const items = !modelValue
        ? []
        : Array.isArray(modelValue)
          ? modelValue.filter(Boolean)
          : [modelValue];
    const ids = items.map((i) => (i && typeof i === "object" ? i.id : i));

    return {
        ids,
        items,
        isEmpty: items.length === 0,
        single: items[0] ?? null,
        multiple: items,
    };
}

// emptyFormData is a new, unsaved form's starting shape.
export function emptyFormData(route) {
    return {
        id: "",
        workspace_id: route.params.id,
        table_id: route.params.tid,
        name: "",
        title: "",
        description: "",
        cover_image: "",
        cover_position: 50,
        logo: "",
        accent_color: "#4f46e5",
        public_token: "",
        requires_login: false,
        active: true,
        created_by: "",
    };
}

// normalizeFormData shapes a form as the API returns it (freshly saved or
// freshly loaded) into the same fields emptyFormData starts with.
export function normalizeFormData(data, route) {
    return {
        id: data.id || "",
        workspace_id: data.workspace_id || route.params.id,
        table_id: data.table_id || route.params.tid,
        name: data.name || "",
        title: data.title || "",
        description: data.description || "",
        cover_image: data.cover_image || "",
        cover_position: data.cover_position ?? 50,
        logo: data.logo || "",
        accent_color: data.accent_color || "#4f46e5",
        public_token: data.public_token || "",
        requires_login: data.requires_login || false,
        active: data.active !== undefined ? data.active : true,
        created_by: data.created_by || "",
    };
}

// mergeFormFields merges a table's current headers into a form's saved
// field list: each saved field keeps its config, each header newly added to
// the table defaults to hidden, and the result is sorted by sort_order with
// "name" always required and visible.
export function mergeFormFields(allHeaders, formFields, formId) {
    const SYSTEM_SKIP = new Set(["id", "created_by", "created_at", "updated_at", "deleted_at"]);
    const savedMap = new Map(formFields.map((f) => [f.header_name, f]));

    const merged = allHeaders
        .filter(
            (h) =>
                !SYSTEM_SKIP.has(h.name) && (h.header_usage || "").toLowerCase() !== "calculations",
        )
        .map((h, i) => {
            const saved = savedMap.get(h.name);

            if (saved) return { ...saved };

            // New field added to table after form was created — toggle off by default.
            return {
                id: "",
                form_id: formId || "",
                header_id: h.id || h.name,
                header_name: h.name,
                label: resolveDisplayName(h),
                placeholder: "",
                description: "",
                required: h.name === "name",
                visible: h.name === "name",
                sort_order: 9000 + i,
                column_position: "full",
            };
        });

    // Sort saved fields by their stored sort_order, new ones go last.
    merged.sort((a, b) => a.sort_order - b.sort_order);

    // Always enforce name: required + visible.
    const nameField = merged.find((f) => f.header_name === "name");

    if (nameField) {
        nameField.required = true;
        nameField.visible = true;
    }

    return merged;
}

// Mirrors app/workspace.go's visibilityRuleMet exactly, so the live
// builder/preview/public-page show-hide matches what the backend will
// actually enforce for a required field's conditional requirement.
// A linked/single-select field's live row value is the picker's own
// {id, name} object (or an array of them for multi-select) until the row is
// normalized for submission, so comparing it against a condition's stored
// value (the picked record's id) must unwrap it the same way the submit
// composable does, not stringify the object itself.
function fieldValueText(raw) {
    if (raw == null) return "";
    if (Array.isArray(raw)) {
        return raw.map((v) => (v && typeof v === "object" ? (v.id ?? v.name ?? "") : v)).join(",");
    }

    if (typeof raw === "object") return String(raw.id ?? raw.name ?? "");

    return String(raw);
}

export function isFieldVisible(field, row) {
    const rule = field?.visibility_rule;

    if (!rule) return true;
    const val = fieldValueText(row?.[rule.trigger_field]);

    switch (rule.operator) {
        case "equals":
            return val === rule.value;
        case "not_equals":
            return val !== rule.value;
        case "contains":
            return val.includes(rule.value);
        case "is_empty":
            return val === "";
        case "is_not_empty":
            return val !== "";
        default:
            return true;
    }
}
