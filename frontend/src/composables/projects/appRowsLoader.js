// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import appService from "@/services/appService";

// The app link counts a linked field's rows, so the total tells whether more
// follow.
export function appRowsLoader(token, tableId) {
    return async ({ page, limit, search }) => {
        const { data } = await appService.getPublicLinkedItems(token, tableId, search, page, limit);

        return { items: data?.items || [], has_more: page * limit < (data?.total || 0) };
    };
}
