// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { ref } from "vue";

// A role that may edit locked fields confirms before an edit of one starts;
// any other role is told why it cannot. canOverride is a ref, warn(anchor)
// shows the reason, and warn(anchor, state) that of a closed document.
export function useLockedFieldGuard({ canOverride, warn }) {
    const confirmOpen = ref(false);
    const pending = ref(null);

    // One confirmed override covers exactly one save of that field, so the
    // save does not ask again.
    const approvedKey = ref(null);

    function consumeApproval(item, fieldName) {
        const key = `${item?.id}:${fieldName}`;

        if (approvedKey.value !== key) return false;

        approvedKey.value = null;

        return true;
    }

    function clearApproval() {
        approvedKey.value = null;
    }

    function askOverride(onApproved) {
        pending.value = onApproved;
        confirmOpen.value = true;
    }

    function guard(header, item, anchor, onApproved) {
        clearApproval();

        // A submitted or cancelled document changes for no one.
        if (item?.document_state) {
            warn(anchor, item.document_state);

            return;
        }

        if (!item?.locked_fields?.includes(header?.name)) {
            onApproved();

            return;
        }

        if (!canOverride.value) {
            warn(anchor);

            return;
        }

        askOverride(() => {
            approvedKey.value = `${item.id}:${header.name}`;
            onApproved();
        });
    }

    // The approved edit waits for closed(), the dialog's leave, and then for
    // the dialog to give the focus back to where it was: opened sooner, its
    // editor would lose the focus.
    let approvedRun = null;

    function confirm() {
        approvedRun = pending.value;
        confirmOpen.value = false;
        pending.value = null;
    }

    function cancel() {
        confirmOpen.value = false;
        pending.value = null;
        approvedRun = null;
    }

    function closed() {
        const run = approvedRun;

        approvedRun = null;
        if (run) setTimeout(run);
    }

    return {
        confirmOpen,
        guard,
        consumeApproval,
        clearApproval,
        askOverride,
        confirm,
        cancel,
        closed,
    };
}
