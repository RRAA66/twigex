// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

const TOKEN = /\{\{\s*([^{}]+?)\s*\}\}/g;
const FIXED = new Set(["link", "automation", "table"]);

export function fieldLabel(header) {
    return header.display_name || header.name;
}

// Templates keep fields by id, so a rename does not break them; the editor
// shows their names.
export function templateForEditor(stored, headers) {
    return (stored || "").replace(TOKEN, (token, key) => {
        if (!key.startsWith("f:")) return token;

        const header = headers.find((h) => h.name === key.slice(2));

        return header ? `{{${fieldLabel(header)}}}` : token;
    });
}

export function templateForSave(text, headers) {
    return (text || "").replace(TOKEN, (token, key) => {
        if (FIXED.has(key) || key.startsWith("f:")) return token;

        const header = headers.find((h) => fieldLabel(h) === key);

        return header ? `{{f:${header.name}}}` : token;
    });
}
