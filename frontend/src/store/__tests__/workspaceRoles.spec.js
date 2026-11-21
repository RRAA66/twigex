// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

import { beforeEach, describe, expect, it } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { useWorkspaceRolesStore } from "../workspaceRoles";

describe("canRowAction", () => {
    let roles;

    beforeEach(() => {
        setActivePinia(createPinia());
        roles = useWorkspaceRolesStore();
    });

    it("allows everything before a role is loaded", () => {
        expect(roles.canRowAction("t1", "update_task")).toBe(true);
    });

    it("follows the workspace role outside per-table mode", () => {
        roles.setUser({ permissions: ["create_task"] });

        expect(roles.canRowAction("t1", "create_task")).toBe(true);
        expect(roles.canRowAction("t1", "update_task")).toBe(false);
    });

    it("follows each table's own permissions in per-table mode", () => {
        roles.setUser({
            permissions: ["update_task"],
            per_table_mode: true,
            table_permissions: [
                { table_id: "t1", action: "update_task" },
                { table_id: "t2", action: "create_task" },
            ],
        });

        expect(roles.canRowAction("t1", "update_task")).toBe(true);
        expect(roles.canRowAction("t2", "update_task")).toBe(false);
    });

    it("adds a per-table role's grants to the workspace role", () => {
        roles.setUser({
            permissions: ["create_task"],
            per_table_mode: false,
            table_permissions: [{ table_id: "t1", action: "delete_task" }],
        });

        expect(roles.canRowAction("t2", "create_task")).toBe(true);
        expect(roles.canRowAction("t1", "delete_task")).toBe(true);
        expect(roles.canRowAction("t2", "delete_task")).toBe(false);
    });

    it("allows nothing on a table a per-table role has no entries for", () => {
        roles.setUser({
            permissions: [],
            per_table_mode: true,
            table_permissions: [{ table_id: "t1", action: "update_task" }],
        });

        for (const action of ["create_task", "update_task", "delete_task"]) {
            expect(roles.canRowAction("t2", action)).toBe(false);
        }
    });
});

describe("hasTablePermission", () => {
    let roles;

    beforeEach(() => {
        setActivePinia(createPinia());
        roles = useWorkspaceRolesStore();
    });

    it("shows every table but allows no action without an entry while no table is picked", () => {
        roles.setUser({
            per_table_mode: true,
            table_permissions: [{ table_id: "t1", action: "create_task" }],
        });

        expect(roles.hasTablePermission("t2", "view")).toBe(true);
        expect(roles.hasTablePermission("t1", "view")).toBe(true);
        expect(roles.hasTablePermission("t2", "create_task")).toBe(false);
        expect(roles.hasTablePermission("t2", "edit_fields")).toBe(false);
    });

    it("shows only the picked tables once any is picked", () => {
        roles.setUser({
            per_table_mode: true,
            table_permissions: [
                { table_id: "t1", action: "view" },
                { table_id: "t2", action: "create_task" },
            ],
        });

        expect(roles.hasTablePermission("t1", "view")).toBe(true);
        expect(roles.hasTablePermission("t2", "view")).toBe(false);
        expect(roles.hasTablePermission("t3", "view")).toBe(false);
    });
});

describe("canEditLockedFields", () => {
    let roles;

    beforeEach(() => {
        setActivePinia(createPinia());
        roles = useWorkspaceRolesStore();
    });

    it("is never implied before a role is loaded", () => {
        expect(roles.canEditLockedFields("t1")).toBe(false);
    });

    it("follows the workspace permission", () => {
        roles.setUser({ permissions: ["edit_locked_fields"] });

        expect(roles.canEditLockedFields("t1")).toBe(true);
    });

    it("is always granted to the workspace's admin role", () => {
        roles.setUser({ role: "admin", permissions: ["update_task"] });

        expect(roles.canEditLockedFields("t1")).toBe(true);
    });

    it("follows each table's own entry in per-table mode", () => {
        roles.setUser({
            permissions: ["update_task"],
            per_table_mode: true,
            table_permissions: [{ table_id: "t1", action: "edit_locked_fields" }],
        });

        expect(roles.canEditLockedFields("t1")).toBe(true);
        expect(roles.canEditLockedFields("t2")).toBe(false);
    });
});

describe("canManageOptions", () => {
    let roles;

    beforeEach(() => {
        setActivePinia(createPinia());
        roles = useWorkspaceRolesStore();
    });

    it("refuses the default User role, which may edit fields but not create them", () => {
        roles.setUser({ permissions: ["create_task", "update_task", "edit_fields"] });

        expect(roles.canManageOptions("t1")).toBe(false);
    });

    it("allows a role that may create fields", () => {
        roles.setUser({ permissions: ["create_fields"] });

        expect(roles.canManageOptions("t1")).toBe(true);
    });

    it("follows the table's own permissions in per-table mode", () => {
        roles.setUser({
            permissions: ["update_task"],
            per_table_mode: true,
            table_permissions: [
                { table_id: "t1", action: "create_fields" },
                { table_id: "t2", action: "update_task" },
            ],
        });

        expect(roles.canManageOptions("t1")).toBe(true);
        expect(roles.canManageOptions("t2")).toBe(false);
    });
});
