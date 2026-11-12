// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package model

// TablePermission is one row in workspace_table_permissions.
type TablePermission struct {
	ID          string `json:"id"`
	RoleID      string `json:"role_id"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
	Action      string `json:"action"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// AppPermission is one row in workspace_app_permissions. Level only matters
// on a view row: it is the highest app section perm level the role sees.
type AppPermission struct {
	ID          string `json:"id"`
	RoleID      string `json:"role_id"`
	WorkspaceID string `json:"workspace_id"`
	AppID       string `json:"app_id"`
	Action      string `json:"action"`
	Level       int    `json:"level"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// RowRule is one row in workspace_role_row_rules: in TableID the role sees
// only rows whose link field FieldName links to one of its rules' records.
type RowRule struct {
	ID          string `json:"id"`
	RoleID      string `json:"role_id"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
	FieldName   string `json:"field_name"`
	RecordID    string `json:"record_id"`
	CreatedAt   int64  `json:"created_at"`
}

// FieldPermission is one row in workspace_field_permissions: in TableID the
// role may only read FieldName, or not see it at all. A field without a row
// stays editable.
type FieldPermission struct {
	ID          string `json:"id"`
	RoleID      string `json:"role_id"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
	FieldName   string `json:"field_name"`
	Access      string `json:"access"`
	CreatedAt   int64  `json:"created_at"`
}

const (
	FieldAccessReadOnly = "read_only"
	FieldAccessHidden   = "hidden"
)

// StatusMove is one row in workspace_role_status_moves: in TableID the role
// may change a row's status from FromStatus, or from any status when it is
// empty, to ToStatus. LocksRow locks the row's fields when it arrives.
type StatusMove struct {
	ID          string `json:"id"`
	RoleID      string `json:"role_id"`
	WorkspaceID string `json:"workspace_id"`
	TableID     string `json:"table_id"`
	FromStatus  string `json:"from_status"`
	ToStatus    string `json:"to_status"`
	LocksRow    bool   `json:"locks_row"`
	CreatedAt   int64  `json:"created_at"`
}

// RowCondition is a table's row rule as the roles resolve it: the rows whose
// link field Field links to any of RecordIDs.
type RowCondition struct {
	Field     string
	RecordIDs []string
}

// RowScope is the rows of a table one role shows: those whose OwnerColumn,
// assignee or created_by, holds the user, that meet any of Conditions, and
// whose links to a table in RecordLimits point only at the records listed
// for it. An empty part limits nothing.
type RowScope struct {
	OwnerColumn  string
	Conditions   []RowCondition
	RecordLimits map[string][]string
}

const (
	AppActionView            = "view"
	AppActionHidden          = "hidden"
	AppActionViewSubmissions = "view_submissions"
	MaxAppPermLevel          = 5
)

const (
	PermissionCreateTask              = "create_task"
	PermissionUpdateTask              = "update_task"
	PermissionDeleteTask              = "delete_task"
	PermissionCreateRoles             = "create_roles"
	PermissionUpdateRoles             = "update_roles"
	PermissionDeleteRoles             = "delete_roles"
	PermissionUpdateWorkspaceFolder   = "update_workspace_folder"
	PermissionDeleteWorkspaceFolder   = "delete_workspace_folder"
	PermissionDeleteWorkspaceMember   = "delete_workspace_member"
	PermissionCreateWorkspaceView     = "create_workspace_view"
	PermissionUpdateWorkspaceView     = "update_workspace_view"
	PermissionCreateSingleSelectField = "create_single_select_field"
	PermissionUpdateWorkspaceTable    = "update_workspace_table"
	PermissionUpdateWorkspace         = "update_workspace"
	PermissionDeleteTableView         = "delete_table_view"
	PermissionDeleteWorkspaceTable    = "delete_workspace_table"
	PermissionAddMemberToWorkspace    = "add_member_to_workspace"
	PermissionCreateTable             = "create_table"
	PermissionShowAssignedTasksOnly   = "show_assigned_tasks_only"
	PermissionShowCreatedTasksOnly    = "show_created_tasks_only"
	PermissionCreateFields            = "create_fields"
	PermissionEditFields              = "edit_fields"
	PermissionCreateApp               = "create_app"
	PermissionUpdateApp               = "update_app"
	PermissionDeleteApp               = "delete_app"
	PermissionCreateForm              = "create_form"
	PermissionUpdateForm              = "update_form"
	PermissionDeleteForm              = "delete_form"
	PermissionEditLockedFields        = "edit_locked_fields"

	// View-type permissions use the format "views_{type}".
	PermissionViewGrid     = "views_grid"
	PermissionViewKanban   = "views_kanban"
	PermissionViewCalendar = "views_calendar"
	PermissionViewGantt    = "views_gantt"
	PermissionViewForm     = "views_form"
)
