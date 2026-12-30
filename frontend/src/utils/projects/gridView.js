// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { fieldLabel } from "./rows";

const DEFAULT_WIDTH = 150;

// pickView finds the view a grid opens: the one named, or the table's first.
export function pickView(table, viewId) {
    const options = Array.isArray(table?.options) ? table.options : [];
    const views = Array.isArray(table?.views) ? table.views : [];

    return (
        options.find((o) => o.id === viewId) ||
        views.find((v) => v.id === viewId) ||
        options[0] ||
        null
    );
}

// viewHeaders gives the table's fields as the view shows them, named,
// shown or hidden, in its saved order, with each column's width. Widths are
// matched by field name, as the saved order may hold columns the table no
// longer has.
export function viewHeaders(table, view) {
    if (!Array.isArray(table?.headers)) {
        return { headers: null, widths: Array(table?.headers?.length || 0).fill(DEFAULT_WIDTH) };
    }

    const order = view?.order ? JSON.parse(view.order) : null;
    const saved = Array.isArray(order) ? new Map(order.map((o) => [o.name, o])) : null;
    const headerOrder = Array.isArray(order)
        ? order.find((o) => o?.name === "headerOrder")?.value
        : null;

    let headers = table.headers.map((h) => {
        const o = saved?.get(h.name);

        return {
            ...h,
            display_name: fieldLabel(h, o?.display_name),
            view_label: typeof o?.display_name === "string" ? o.display_name : "",
            visible: h.name === "name" ? true : (o?.visible ?? true),
        };
    });

    if (Array.isArray(headerOrder)) {
        const byName = Object.fromEntries(headers.map((h) => [h.name, h]));

        headers = headerOrder.map((name) => byName[name]).filter(Boolean);
        // An order saved without the name still shows it: a grid can't lose it.
        if (byName.name && !headers.includes(byName.name)) headers.unshift(byName.name);
        // The grid's sticky columns and row controls assume id, then name, come first.
        headers = [
            ...["id", "name"].map((n) => headers.find((h) => h.name === n)).filter(Boolean),
            ...headers.filter((h) => h.name !== "id" && h.name !== "name"),
        ];
    }

    const widths = headers.map((h) => {
        const o = saved?.get(h.name);

        return o ? Number(o.width) || DEFAULT_WIDTH : DEFAULT_WIDTH;
    });

    return { headers, widths };
}

// keepServedColumns keeps only the columns the server sent with a page of
// rows. The table list a grid opens from can still name a field the user's
// role hides, and the rows never carry it.
export function keepServedColumns(headers, widths, served) {
    if (!Array.isArray(served)) return { headers, widths };

    const names = new Set(served.map((h) => h.name));
    const keep = headers.map((h) => names.has(h.name));

    if (keep.every(Boolean)) return { headers, widths };

    return {
        headers: headers.filter((_, i) => keep[i]),
        widths: widths.filter((_, i) => keep[i]),
    };
}

// readOnlyFieldNames are the fields the server marks the user's role as
// seeing but not changing.
export function readOnlyFieldNames(served) {
    return new Set((served || []).filter((h) => h.read_only).map((h) => h.name));
}

// fixedLineParent is whether header is the link of a line to its document
// and the line has one: the server never moves a line to another document.
export function fixedLineParent(header, value) {
    if (!header?.lines_parent) return false;

    if (Array.isArray(value)) return value.length > 0;

    return !!value && value !== "0";
}

// withReadOnly marks the headers the server named read-only, with the rule
// that fills each in, so the task panel opened from a grid locks the same
// fields the grid does and says why.
export function withReadOnly(headers, names, served = []) {
    return headers.map((h) => {
        if (!names.has(h.name)) return h;

        const own = served.find((s) => s.name === h.name);

        return { ...h, read_only: true, filled_by: own?.filled_by, filled_from: own?.filled_from };
    });
}

// readOnlyReason is the message, and its values, that says why a read-only
// field can't be changed: the table rule that fills it in, or the user's role.
export function readOnlyReason(header, headers = []) {
    switch (header?.filled_by) {
        case "numbering":
            return ["projects.grid_view.filled_by_numbering", {}];
        case "calculated":
            return ["projects.grid_view.filled_by_calculated", {}];
        case "fetch": {
            const link = headers.find((h) => h.name === header.filled_from);

            return [
                "projects.grid_view.filled_by_fetch",
                { field: link?.display_name || header.filled_from },
            ];
        }
    }

    return ["projects.grid_view.read_only_field", {}];
}

// rowLocksField answers whether a row's field is locked: by the row's rules,
// or as the row is, or belongs to, a submitted or cancelled document.
export function rowLocksField(item, name) {
    return Boolean(item?.document_state) || Boolean(item?.locked_fields?.includes(name));
}

// rowLockHint is the reason a locked field of the row gives.
export function rowLockHint(item) {
    return item?.document_state
        ? "projects.grid_view.document_closed"
        : "projects.grid_view.locked_field_hint";
}

export function tableDisplayName(table) {
    const display = table.display_name?.String;

    return table.display_name?.Valid && display?.trim() ? display : table.name;
}

// tableDisplayNames maps each table's id to the name it is shown by.
export function tableDisplayNames(tables) {
    const names = {};

    for (const t of tables) names[t.id] = tableDisplayName(t);

    return names;
}

const withLinkedOptions = (f) => ({ ...f, linkedOptions: f.linkedOptions || [] });

// viewFilterState is the filter a view opens with: the saved filter that is
// active and matches the view's own, or else the view's own, made ready for
// the filter builder and returned as built too. It is null for a view
// without a filter.
export function viewFilterState(savedFilters, groups, flatFilters) {
    if (groups.length === 0 && flatFilters.length === 0) return null;

    const active = savedFilters.find(
        (f) =>
            f.is_active &&
            JSON.stringify(f.filters?.flatFilters) === JSON.stringify(flatFilters) &&
            JSON.stringify(f.filters?.groups) === JSON.stringify(groups),
    );

    if (active) return { filter: active, built: null };

    const built = {
        groups: groups.map((group) => ({
            ...group,
            filters: (group.filters || []).map(withLinkedOptions),
        })),
        flatFilters: flatFilters.map(withLinkedOptions),
    };

    return { filter: { filters: built }, built };
}

// parseViewSort reads a view's saved sort, which may be stored as text.
export function parseViewSort(raw) {
    try {
        const sort = typeof raw === "string" && raw ? JSON.parse(raw) : raw;

        return Array.isArray(sort) ? sort : [];
    } catch {
        return [];
    }
}
