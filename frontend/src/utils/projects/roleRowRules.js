// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// rulesByTable groups a role's row rules, one {table_id, field_name,
// record_id} entry per allowed record, into one rule per table and field.
export function rulesByTable(rules) {
    const groups = [];

    for (const rule of rules) {
        let group = groups.find((g) => g.tableId === rule.table_id && g.field === rule.field_name);

        if (!group) {
            group = { tableId: rule.table_id, field: rule.field_name, recordIds: [] };
            groups.push(group);
        }

        group.recordIds.push(rule.record_id);
    }

    return groups;
}

// setTableRule replaces whatever rule the table had with one on field
// allowing recordIds; no records removes the table's rule.
export function setTableRule(rules, tableId, field, recordIds) {
    const others = rules.filter((r) => r.table_id !== tableId);

    return [
        ...others,
        ...recordIds.map((id) => ({ table_id: tableId, field_name: field, record_id: id })),
    ];
}
