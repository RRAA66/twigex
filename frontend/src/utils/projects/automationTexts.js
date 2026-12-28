// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { t } from "@/i18n/index.js";

// automationReason names why the system turned an automation off; a reason
// this build does not know is shown as it came.
export function automationReason(code) {
    const key = `projects.automations.reason_${code}`;
    const text = t.value(key);

    return text === key ? code : text;
}

// automationRunReason words why a run was skipped or failed, from the code
// the server keeps, such as "members_blocked:2"; a run kept before codes
// shows its text as it came.
export function automationRunReason(text) {
    if (!text) return "";

    const [code, count] = text.split(":");
    const key = `projects.automations.run_reason_${code}`;
    const worded = t.value(key, { count: Number(count) || 0 });

    return worded === key ? text : worded;
}

const unnamedWhen = {
    cannot_see_field: (r) => !r.field_name,
    cannot_see_rollup: (r) => !r.field_name,
    owner_lost_permission: (r) => !r.user_name,
    owner_left_workspace: (r) => !r.user_name,
    owner_inactive: (r) => !r.user_name,
    channel_public: (r) => !r.channel_name,
};

// automationWhy words who and what kept a run's message from someone. The
// server leaves out a name the viewer may not see, which gives the generic
// text; a code this build does not know gives none.
export function automationWhy(reason) {
    if (!reason?.code) return "";

    const unnamed = unnamedWhen[reason.code]?.(reason);
    const key = `projects.automations.why_${reason.code}${unnamed ? "_unnamed" : ""}`;
    const permissionKey = `projects.create_role.${reason.permission}.label`;
    const permission = t.value(permissionKey);

    const text = t.value(key, {
        user: reason.user_name || t.value("projects.automations.why_someone"),
        field: reason.field_name,
        channel: reason.channel_name,
        permission: permission === permissionKey ? reason.permission : permission,
    });

    return text === key ? "" : text;
}

export function automationWarningTexts(warnings) {
    return (warnings || []).map((w) =>
        w.code === "duplicate"
            ? t.value("projects.automations.warn_duplicate", { name: w.name })
            : t.value("projects.automations.warn_busy_table", { count: w.count }),
    );
}
