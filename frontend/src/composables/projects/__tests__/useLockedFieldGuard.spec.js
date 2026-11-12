// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import { useLockedFieldGuard } from "@/composables/projects/useLockedFieldGuard";

const header = { name: "total" };
const locked = { id: "r1", locked_fields: ["total"] };

function setup(canOverride = true) {
    const warn = vi.fn();

    return { warn, guard: useLockedFieldGuard({ canOverride: ref(canOverride), warn }) };
}

describe("useLockedFieldGuard", () => {
    it("opens an unlocked field straight away, with no override for its save", () => {
        const { guard } = setup();
        const open = vi.fn();

        guard.guard(header, { id: "r1", locked_fields: [] }, null, open);

        expect(open).toHaveBeenCalled();
        expect(guard.confirmOpen.value).toBe(false);
        expect(guard.consumeApproval({ id: "r1" }, "total")).toBe(false);
    });

    it("tells a role that may not override why, and opens nothing", () => {
        const { guard, warn } = setup(false);
        const open = vi.fn();

        guard.guard(header, locked, "anchor", open);

        expect(warn).toHaveBeenCalledWith("anchor");
        expect(open).not.toHaveBeenCalled();
    });

    it("lets one save of the confirmed field override the lock", () => {
        const { guard } = setup();
        const open = vi.fn();

        guard.guard(header, locked, null, open);
        expect(open).not.toHaveBeenCalled();

        guard.confirm();

        expect(open).toHaveBeenCalled();
        expect(guard.consumeApproval({ id: "r1" }, "other")).toBe(false);
        expect(guard.consumeApproval(locked, "total")).toBe(true);
        expect(guard.consumeApproval(locked, "total")).toBe(false);
    });

    it("forgets an approval no save used once another edit starts", () => {
        const { guard } = setup();

        guard.guard(header, locked, null, () => {});
        guard.confirm();
        guard.guard({ name: "notes" }, { id: "r2", locked_fields: [] }, null, () => {});

        expect(guard.consumeApproval(locked, "total")).toBe(false);
    });

    it("opens nothing when the confirmation is cancelled", () => {
        const { guard } = setup();
        const open = vi.fn();

        guard.guard(header, locked, null, open);
        guard.cancel();

        expect(open).not.toHaveBeenCalled();
        expect(guard.confirmOpen.value).toBe(false);
        expect(guard.consumeApproval(locked, "total")).toBe(false);
    });
});
