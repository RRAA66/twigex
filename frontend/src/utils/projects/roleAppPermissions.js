// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

export const MAX_APP_PERM_LEVEL = 5;

export function hasAppPerm(perms, appId, action) {
    return perms.some((p) => p.app_id === appId && p.action === action);
}

export function appPermLevel(perms, appId) {
    return perms.find((p) => p.app_id === appId && p.action === "view")?.level ?? 0;
}

// Switching a role to Custom grants view and submit on every app, so nothing
// changes for its users until an app is unticked.
export function customAppPerms(apps) {
    return apps.flatMap((app) => [
        { app_id: app.id, action: "view", level: 0 },
        { app_id: app.id, action: "submit", level: 0 },
    ]);
}

// An unticked app keeps a "hidden" entry, which keeps the role in Custom mode
// even when it grants no app at all.
export function setAppView(perms, appId, visible) {
    const others = perms.filter((p) => p.app_id !== appId);

    if (!visible) {
        return [...others, { app_id: appId, action: "hidden", level: 0 }];
    }

    return [...others, { app_id: appId, action: "view", level: 0 }];
}

export function setAppAction(perms, appId, action, enabled) {
    const others = perms.filter((p) => !(p.app_id === appId && p.action === action));

    if (!enabled) {
        return others;
    }

    return [...others, { app_id: appId, action, level: 0 }];
}

export function setAppPermLevel(perms, appId, level) {
    return perms.map((p) => (p.app_id === appId && p.action === "view" ? { ...p, level } : p));
}
