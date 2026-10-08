// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// formatDate renders a Unix timestamp (seconds) the way a submissions table
// or activity log shows it, in the viewer's own locale.
export function formatDate(ts) {
    if (!ts) return "-";

    return new Date(ts * 1000).toLocaleString();
}
