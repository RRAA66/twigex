// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

export function submissionCellText(value) {
    if (value === null || value === undefined) return "";

    if (Array.isArray(value)) {
        return value
            .map(submissionCellText)
            .filter((text) => text !== "")
            .join(", ");
    }

    if (typeof value === "object") {
        return [value.name, value.lastname].filter(Boolean).join(" ");
    }

    const text = String(value);

    // A day stored as a date comes back as midnight UTC.
    return /^\d{4}-\d{2}-\d{2}T00:00:00Z$/.test(text) ? text.slice(0, 10) : text;
}
