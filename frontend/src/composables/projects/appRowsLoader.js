// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import appService from "@/services/appService";

// The app link counts a linked field's rows, so the total tells whether more
// follow. Given allowedIds, only those rows are offered.
export function appRowsLoader(token, tableId, allowedIds = null) {
    return async ({ page, limit, search }) => {
        const { data } = await appService.getPublicLinkedItems(token, tableId, search, page, limit);
        const items = data?.items || [];

        return {
            items: allowedIds ? items.filter((item) => allowedIds.includes(item.id)) : items,
            has_more: page * limit < (data?.total || 0),
        };
    };
}
