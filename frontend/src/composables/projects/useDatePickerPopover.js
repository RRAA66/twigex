// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref, shallowRef } from "vue";
import { t } from "@/i18n/index.js";
import { useAlertStore } from "@/store/alerts";

// The date picker a task's date field opens: which task and field it is for,
// and the element it is anchored to. Toggling it on the field it is already
// open for closes it. A read-only field opens nothing and says nothing, as
// the field shows it is locked; canOpen says it for a user who may not edit.
export function useDatePickerPopover({ canOpen, isReadOnly, onOpen } = {}) {
    const visible = ref(false);
    const anchor = shallowRef(null);
    const item = ref(null);
    const colIndex = ref(null);

    function toggle(event, forItem, forColIndex) {
        if (isReadOnly?.(forItem, forColIndex)) return;

        if (canOpen && !canOpen(forItem, forColIndex)) {
            useAlertStore().showError(t.value("projects.grid_view.no_permission_edit_fields"));

            return;
        }

        if (visible.value && item.value === forItem && colIndex.value === forColIndex) {
            visible.value = false;

            return;
        }

        anchor.value = event.currentTarget;
        item.value = forItem;
        colIndex.value = forColIndex;
        visible.value = true;
        onOpen?.(forItem);
    }

    return { visible, anchor, item, colIndex, toggle };
}
