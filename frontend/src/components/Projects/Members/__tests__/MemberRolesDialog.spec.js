// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { h, ref } from "vue";
import MemberRolesDialog from "@/components/Projects/Members/MemberRolesDialog.vue";

function mountDialog(start) {
    const roles = ref(start);
    const confirmed = [];
    const w = mount(
        {
            setup: () => () =>
                h(MemberRolesDialog, {
                    open: true,
                    roles: roles.value,
                    "onUpdate:roles": (v) => (roles.value = v),
                    options: ["user", "admin", "clerk"],
                    roleName: (r) => r,
                    onConfirm: () => confirmed.push([...roles.value]),
                }),
        },
        { attachTo: document.body },
    );

    return { w, roles, confirmed };
}

const chipRemove = (role) =>
    [...document.querySelectorAll("span.rounded-full")]
        .find((s) => s.textContent.trim().startsWith(role))
        .querySelector("button");

const updateButton = () =>
    [...document.querySelectorAll("button")].find((b) => b.textContent.trim() === "Update Role");

describe("MemberRolesDialog", () => {
    beforeEach(() => {
        vi.stubGlobal(
            "ResizeObserver",
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            },
        );
    });

    it("drops the role whose chip x is clicked from what Update sends", async () => {
        const { w, roles, confirmed } = mountDialog(["user", "clerk"]);

        await flushPromises();

        chipRemove("user").click();
        await flushPromises();

        expect(roles.value).toEqual(["clerk"]);
        updateButton().click();
        await flushPromises();
        expect(confirmed).toEqual([["clerk"]]);
        w.unmount();
    });

    it("drops the role whose chip x is clicked while the role list is open", async () => {
        const { w, roles } = mountDialog(["user", "clerk"]);

        await flushPromises();

        document.querySelector("[id^='headlessui-listbox-button']").click();
        await flushPromises();
        chipRemove("user").click();
        await flushPromises();

        expect(roles.value).toEqual(["clerk"]);
        w.unmount();
    });

    // An open list that floats over the chips and Update takes their clicks:
    // a chip's x then ticks a role instead of dropping one.
    it("keeps the chips and Update below the open role list rather than under it", async () => {
        const { w } = mountDialog(["user", "clerk"]);

        await flushPromises();

        document.querySelector("[id^='headlessui-listbox-button']").click();
        await flushPromises();

        expect(document.querySelector("[role='listbox']").classList).not.toContain("absolute");
        w.unmount();
    });
});
