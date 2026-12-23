// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

export const RELOAD_QUIET_MS = 1000;
export const RELOAD_MAX_WAIT_MS = 5000;

// coalescedReload reads the open table again once the changes asking for it
// pause, so a burst of them costs one reload rather than a reload each that
// the next one cancels. A burst that never pauses still reloads every
// RELOAD_MAX_WAIT_MS.
export function coalescedReload(route, workspaceStore) {
    const pending = new Map();

    function reload(tableId) {
        pending.delete(tableId);
        if (String(route.params.tid) === String(tableId))
            workspaceStore.bumpGridReloadToken(workspaceStore.gridPage);
    }

    function request(tableId) {
        if (String(route.params.tid) !== String(tableId)) return;

        const now = Date.now();
        const waiting = pending.get(tableId);
        const since = waiting ? waiting.since : now;

        clearTimeout(waiting?.timer);

        const wait = Math.min(RELOAD_QUIET_MS, Math.max(0, since + RELOAD_MAX_WAIT_MS - now));

        pending.set(tableId, { since, timer: setTimeout(() => reload(tableId), wait) });
    }

    function stop() {
        for (const { timer } of pending.values()) clearTimeout(timer);
        pending.clear();
    }

    return { request, stop };
}
