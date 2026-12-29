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

    it("opens no field of a closed document, not even for a role that may override", () => {
        const { guard, warn } = setup(true);
        const open = vi.fn();

        guard.guard(
            header,
            { id: "r1", locked_fields: [], document_state: "submitted" },
            "anchor",
            open,
        );

        expect(warn).toHaveBeenCalledWith("anchor", "submitted");
        expect(open).not.toHaveBeenCalled();
        expect(guard.confirmOpen.value).toBe(false);
    });

    it("lets one save of the confirmed field override the lock", async () => {
        const { guard } = setup();
        const open = vi.fn();

        guard.guard(header, locked, null, open);
        expect(open).not.toHaveBeenCalled();

        guard.confirm();
        // The editor opens once the dialog has gone, or the dialog takes
        // the focus back from it as it closes.
        expect(open).not.toHaveBeenCalled();

        guard.closed();
        await new Promise((resolve) => setTimeout(resolve));

        expect(open).toHaveBeenCalled();
        expect(guard.consumeApproval({ id: "r1" }, "other")).toBe(false);
        expect(guard.consumeApproval(locked, "total")).toBe(true);
        expect(guard.consumeApproval(locked, "total")).toBe(false);
    });

    it("forgets an approval no save used once another edit starts", async () => {
        const { guard } = setup();

        guard.guard(header, locked, null, () => {});
        guard.confirm();
        guard.closed();
        await new Promise((resolve) => setTimeout(resolve));
        guard.guard({ name: "notes" }, { id: "r2", locked_fields: [] }, null, () => {});

        expect(guard.consumeApproval(locked, "total")).toBe(false);
    });

    it("opens nothing when the confirmation is cancelled", () => {
        const { guard } = setup();
        const open = vi.fn();

        guard.guard(header, locked, null, open);
        guard.cancel();
        guard.closed();

        expect(open).not.toHaveBeenCalled();
        expect(guard.confirmOpen.value).toBe(false);
        expect(guard.consumeApproval(locked, "total")).toBe(false);
    });
});
