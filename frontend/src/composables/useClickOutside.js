// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { watch, onBeforeUnmount } from "vue";

// targetRef may also be an array of refs (e.g. a trigger and a popover
// rendered via `<Teleport to="body">`, which sits outside the trigger's own
// DOM subtree) — callback fires only when the click lands outside all of them.
export function useConditionalClickOutside(targetRef, isOpen, callback) {
    const refs = Array.isArray(targetRef) ? targetRef : [targetRef];
    let listener = null;

    const add = () => {
        if (!listener) {
            listener = (event) => {
                const inside = refs.some((r) => {
                    const el = r.value?.$el ?? r.value;

                    return el instanceof Element && el.contains(event.target);
                });

                if (!inside) {
                    callback(event);
                }
            };

            document.addEventListener("click", listener);
        }
    };

    const remove = () => {
        if (listener) {
            document.removeEventListener("click", listener);
            listener = null;
        }
    };

    // Add/remove listener depending on open state
    watch(isOpen, (value) => {
        if (value) add();
        else remove();
    });

    onBeforeUnmount(remove);
}
