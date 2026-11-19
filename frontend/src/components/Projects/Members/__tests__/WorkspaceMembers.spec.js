// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { describe, it, expect, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import { useWorkspaceRolesStore } from "@/store/workspaceRoles";
import WorkspaceMembers from "@/components/Projects/Members/WorkspaceMembers.vue";

const workspace = {
    id: "w1",
    title: "Sales",
    members: [
        { user_id: "u2", role: "user", user_info: { id: "u2", name: "Ann", lastname: "Lee" } },
    ],
};

vi.mock("@/services/workspaceService", () => ({
    default: {
        me: () => Promise.resolve({ data: null }),
        getWorkspaceNav: () => Promise.resolve({ data: workspace }),
        getWorkspaceRoles: () => Promise.resolve({ data: [] }),
        getWorkspaceGroups: () => Promise.resolve({ data: [] }),
    },
}));

describe("WorkspaceMembers", () => {
    it("names a member by their full name when changing their roles", async () => {
        const pinia = createPinia();

        setActivePinia(pinia);
        useWorkspaceRolesStore().setUser({ permissions: ["update_roles"] });

        const router = createRouter({
            history: createMemoryHistory(),
            routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div/>" } }],
        });

        const wrapper = mount(WorkspaceMembers, {
            props: { workspaceId: "w1" },
            global: {
                plugins: [pinia, router],
                stubs: {
                    MembersTable: {
                        props: ["members"],
                        template: `<div><div v-for="m in members" :key="m.user_id"><slot name="actions" :item="m" /></div></div>`,
                    },
                    MemberRolesDialog: {
                        props: ["title"],
                        template: "<p class='role-title'>{{ title }}</p>",
                    },
                    AddMemberGroupDialog: true,
                    DataTable: true,
                },
            },
        });

        await flushPromises();
        await wrapper
            .findAll("button")
            .find((b) => b.text() === "Edit")
            .trigger("click");

        expect(wrapper.find(".role-title").text()).toContain("Ann Lee");
        wrapper.unmount();
    });
});
