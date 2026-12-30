// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

const SECTIONS = [
    { key: "rows", permissions: ["create_task", "update_task", "delete_task"] },
    {
        key: "tables",
        permissions: ["create_table", "update_workspace_table", "delete_workspace_table"],
    },
    { key: "fields", permissions: ["create_fields", "edit_fields"] },
    {
        key: "views",
        permissions: ["create_workspace_view", "update_workspace_view", "delete_table_view"],
    },
    { key: "folders", permissions: ["update_workspace_folder", "delete_workspace_folder"] },
    { key: "members", permissions: ["add_member_to_workspace", "delete_workspace_member"] },
    { key: "roles", permissions: ["create_roles", "update_roles", "delete_roles"] },
    { key: "workspace", permissions: ["update_workspace"] },
    { key: "apps", permissions: ["create_app", "update_app", "delete_app"] },
    { key: "automations", permissions: ["manage_automations"] },
    { key: "other", permissions: ["show_assigned_tasks_only"] },
];

// rolePermissionGroups lists the workspace permissions a role can be given,
// by section. A role restricted to chosen tables gets its field permissions
// per table, so the workspace-wide ones are left out.
export function rolePermissionGroups(translate, perTable) {
    return SECTIONS.map(({ key, permissions }) => ({
        key,
        label: translate(`projects.create_role.section.${key}`),
        items:
            key === "fields" && perTable
                ? []
                : permissions.map((value) => ({
                      value,
                      label: translate(`projects.create_role.${value}.label`),
                      description: translate(`projects.create_role.${value}.description`),
                  })),
    }));
}

const VIEW_TYPES = ["grid", "kanban", "calendar", "gantt", "form"];

// Permissions a built-in role holds that the role editor never offers.
const UNOFFERED_PERMISSIONS = ["create_single_select_field"];

// rolePermissionLabels names a role's permissions as the role editor shows
// them. The view types it opens make one entry. A role set per table gets
// its row rights in each table, so its list says that instead of being
// left with the view types alone.
export function rolePermissionLabels(translate, permissions, perTable) {
    const labels = [];
    const views = [];

    for (const permission of permissions) {
        const viewType = permission.replace(/^views_/, "");

        if (UNOFFERED_PERMISSIONS.includes(permission)) {
            continue;
        }

        if (permission.startsWith("views_") && VIEW_TYPES.includes(viewType)) {
            views.push(translate(`projects.create_role.view_types.${viewType}`));
        } else if (SECTIONS.some((section) => section.permissions.includes(permission))) {
            labels.push(translate(`projects.create_role.${permission}.label`));
        } else if (permission === "edit_locked_fields") {
            labels.push(translate("projects.create_role.per_table.action.edit_locked_fields"));
        } else {
            labels.push(permission);
        }
    }

    if (perTable) {
        labels.unshift(
            `${translate("projects.create_role.section.rows")}: ${translate("projects.create_role.section.rows_per_table")}`,
        );
    }

    if (views.length > 0) {
        labels.push(`${translate("projects.create_role.view_types.title")}: ${views.join(", ")}`);
    }

    return labels;
}

// Permissions only App Builder gives meaning to.
const APP_BUILDER_PERMISSIONS = ["edit_locked_fields", "create_app", "update_app", "delete_app"];

// shownRolePermissions is what a role's permission list shows: App Builder's
// own permissions only while App Builder is available, and the automations
// one only while automations are.
export const shownRolePermissions = (permissions, appBuilder, automations) =>
    (permissions || []).filter(
        (p) =>
            (appBuilder || !APP_BUILDER_PERMISSIONS.includes(p)) &&
            (automations || p !== "manage_automations"),
    );
