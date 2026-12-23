// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

export function hasAppPerm(perms, appId, action) {
    return perms.some((p) => p.app_id === appId && p.action === action);
}

// Switching a role to Custom grants view on every app, so nothing changes for
// its users until an app is unticked.
export function customAppPerms(apps) {
    return apps.map((app) => ({ app_id: app.id, action: "view" }));
}

export function setAppView(perms, appId, visible) {
    const others = perms.filter((p) => p.app_id !== appId);

    if (!visible) {
        return [...others, { app_id: appId, action: "hidden" }];
    }

    return [...others, { app_id: appId, action: "view" }];
}
