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

export function automationWarningTexts(warnings) {
    return (warnings || []).map((w) =>
        w.code === "duplicate"
            ? t.value("projects.automations.warn_duplicate", { name: w.name })
            : t.value("projects.automations.warn_busy_table", { count: w.count }),
    );
}
