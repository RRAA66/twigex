// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Date ranges come with thin spaces around the dash, or, from newer ICU
// versions (Node 24), none between two days of one month. Compare with one
// plain space on each side so the expected labels stay readable and hold on
// either.
export function plainSpaces(labels) {
    return labels.map((label) => label.replaceAll(" ", " ").replace(/\s*–\s*/g, " – "));
}
