// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { t } from "@/i18n/index.js";
import workspaceService from "@/services/workspaceService";

// linesDeletedNote asks the server how many lines go with the rows a delete
// takes, and says so; it says nothing when none go or the count cannot be read.
export async function linesDeletedNote(workspaceId, tableId, ids) {
    if (!ids?.length) return "";

    try {
        const { data } = await workspaceService.countLinesOf({
            workspace_id: workspaceId,
            table_id: tableId,
            ids,
        });
        const count = Number(data?.count) || 0;

        return count > 0 ? t.value("projects.grid_view.delete_lines_too", { count }) : "";
    } catch {
        return "";
    }
}

export function withLinesNote(message, note) {
    return note ? `${message} ${note}` : message;
}
