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

export function automationWarningTexts(warnings) {
    return (warnings || []).map((w) =>
        w.code === "duplicate"
            ? t.value("projects.automations.warn_duplicate", { name: w.name })
            : t.value("projects.automations.warn_busy_table", { count: w.count }),
    );
}
