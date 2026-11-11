// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// fieldAccessByTable groups a role's field access, one {table_id, field_name,
// access} entry per limited field, into one map of field to access per table.
export function fieldAccessByTable(perms) {
    const groups = [];

    for (const perm of perms) {
        let group = groups.find((g) => g.tableId === perm.table_id);

        if (!group) {
            group = { tableId: perm.table_id, fields: {} };
            groups.push(group);
        }

        group.fields[perm.field_name] = perm.access;
    }

    return groups;
}

// setTableFieldAccess replaces the table's limits with accessByField; an
// editable field needs no entry.
export function setTableFieldAccess(perms, tableId, accessByField) {
    const others = perms.filter((p) => p.table_id !== tableId);
    const limited = Object.entries(accessByField)
        .filter(([, access]) => access !== "editable")
        .map(([field, access]) => ({ table_id: tableId, field_name: field, access }));

    return [...others, ...limited];
}
