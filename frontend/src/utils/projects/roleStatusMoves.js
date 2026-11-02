// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// movesByTable groups a role's status moves, one {table_id, from_status,
// to_status, locks_row} entry each, by table.
export function movesByTable(moves) {
    const groups = [];

    for (const move of moves) {
        let group = groups.find((g) => g.tableId === move.table_id);

        if (!group) {
            group = { tableId: move.table_id, moves: [] };
            groups.push(group);
        }

        group.moves.push({ from: move.from_status, to: move.to_status, locks: move.locks_row });
    }

    return groups;
}

// setTableMoves replaces the table's moves; a move without a target status,
// or one that goes nowhere, is dropped.
export function setTableMoves(moves, tableId, tableMoves) {
    const others = moves.filter((m) => m.table_id !== tableId);
    const kept = tableMoves
        .filter((m) => m.to && m.from !== m.to)
        .map((m) => ({
            table_id: tableId,
            from_status: m.from || "",
            to_status: m.to,
            locks_row: !!m.locks,
        }));

    return [...others, ...kept];
}
