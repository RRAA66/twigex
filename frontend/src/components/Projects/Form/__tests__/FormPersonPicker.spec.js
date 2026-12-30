// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import FormPersonPicker from "@/components/Projects/Form/FormPersonPicker.vue";
import workspaceService from "@/services/workspaceService";
import { useUserStore } from "@/store/user";

vi.mock("@/services/workspaceService", () => ({
    default: { searchWorkspaceMembers: vi.fn() },
}));

const ann = { id: "u1", name: "Ann", lastname: "Lee" };
const ben = { id: "u2", name: "Ben", lastname: "" };

function mountPicker(modelValue = "") {
    return mount(FormPersonPicker, {
        props: { workspaceId: "w1", modelValue },
        attachTo: document.body,
    });
}

async function open(w) {
    await w.find("input").trigger("click");
    await flushPromises();
}

describe("FormPersonPicker", () => {
    let w;

    beforeEach(() => {
        setActivePinia(createPinia());
        vi.clearAllMocks();
    });

    afterEach(() => w?.unmount());

    it("searches the workspace's members a page at a time", async () => {
        workspaceService.searchWorkspaceMembers.mockResolvedValue({ data: [ann, ben] });
        w = mountPicker();

        await open(w);

        expect(workspaceService.searchWorkspaceMembers).toHaveBeenCalledWith("w1", "", 51, 0);
        expect(document.body.textContent).toContain("Ann Lee");
        expect(document.body.textContent).toContain("Ben");
    });

    it("finds a member by their full name", async () => {
        const annSmith = { id: "u3", name: "Ann", lastname: "Smith" };

        workspaceService.searchWorkspaceMembers.mockResolvedValue({ data: [ann, annSmith] });
        w = mountPicker();

        const page = await w.findComponent({ name: "FormLinkedPicker" }).props("loader")({
            page: 1,
            limit: 50,
            search: " Ann  Lee ",
        });

        expect(workspaceService.searchWorkspaceMembers).toHaveBeenCalledWith("w1", "ann", 51, 0);
        expect(page.items).toEqual([{ id: "u1", name: "Ann Lee" }]);
    });

    it("shows each member and the picked one with their avatar", async () => {
        useUserStore().addUsers([ann]);
        workspaceService.searchWorkspaceMembers.mockResolvedValue({ data: [ann, ben] });
        w = mountPicker("u1");

        await open(w);

        const avatars = w.findAllComponents({ name: "UserAvatar" }).map((a) => a.props("userId"));

        expect(avatars).toEqual(["u1", "u1", "u2"]);
    });

    it("answers the picked member's id", async () => {
        workspaceService.searchWorkspaceMembers.mockResolvedValue({ data: [ann] });
        w = mountPicker();

        await open(w);
        document
            .querySelector("[role=option]")
            .dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0 }));
        await flushPromises();

        expect(w.emitted("update:modelValue")[0]).toEqual(["u1"]);
    });

    it("names a member picked before by their id", async () => {
        useUserStore().addUsers([ann]);
        w = mountPicker("u1");
        await flushPromises();

        expect(w.find("input").element.value).toBe("Ann Lee");
    });

    it("lists the given members in place of the workspace's, matching the search", async () => {
        w = mount(FormPersonPicker, {
            props: { workspaceId: "w1", members: [ann, ben] },
            attachTo: document.body,
        });

        await open(w);
        await w.find("input").setValue("lee");
        await new Promise((resolve) => setTimeout(resolve, 300));
        await flushPromises();

        const options = [...document.querySelectorAll("[role=option]")].map((o) =>
            o.textContent.trim(),
        );

        expect(workspaceService.searchWorkspaceMembers).not.toHaveBeenCalled();
        expect(options).toEqual(["Ann Lee"]);
    });

    it("names a picked member from the given members", async () => {
        w = mount(FormPersonPicker, {
            props: { workspaceId: "w1", members: [ann], modelValue: "u1" },
            attachTo: document.body,
        });
        await flushPromises();

        expect(w.find("input").element.value).toBe("Ann Lee");
    });

    it("answers no one when cleared", async () => {
        useUserStore().addUsers([ann]);
        w = mountPicker("u1");
        await flushPromises();

        await w
            .findAll("button")
            .find((b) => b.text() === "Clear")
            .trigger("click");

        expect(w.emitted("update:modelValue")[0]).toEqual([""]);
    });

    it("names the picked members and answers their ids when it picks many", async () => {
        useUserStore().addUsers([ann]);
        workspaceService.searchWorkspaceMembers.mockResolvedValue({ data: [ann, ben] });
        w = mount(FormPersonPicker, {
            props: { workspaceId: "w1", modelValue: ["u1"], multiple: true },
            attachTo: document.body,
        });
        await flushPromises();

        expect(w.text()).toContain("Ann Lee");

        await open(w);
        [...document.querySelectorAll("[role=option]")]
            .find((o) => o.textContent.includes("Ben"))
            .dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0 }));
        await flushPromises();

        expect(w.emitted("update:modelValue").at(-1)).toEqual([["u1", "u2"]]);
    });
});
