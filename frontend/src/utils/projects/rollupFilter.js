// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

const COMPARES = [
    { value: "=", label: "=" },
    { value: "!=", label: "≠" },
    { value: ">", label: ">" },
    { value: ">=", label: "≥" },
    { value: "<", label: "<" },
    { value: "<=", label: "≤" },
];

// The compares a rollup or lookup column can be filtered by besides is, is
// not, is set and is not set. A list of joined texts is not compared.
export function rollupCompareOperators(header) {
    const formula = header?.formula;

    if (formula?.type !== "rollup") return [];

    const op = (formula.args || []).find((a) => a.type === "op")?.value;

    return op === "JOIN" ? [] : COMPARES;
}
