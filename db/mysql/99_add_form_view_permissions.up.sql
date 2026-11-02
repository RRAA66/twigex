UPDATE workspace_roles
SET permissions = JSON_ARRAY_APPEND(
    CASE
        WHEN permissions IS NULL OR TRIM(permissions) = '' OR NOT JSON_VALID(permissions)
        THEN '[]'
        ELSE permissions
    END,
    '$', 'views_form')
WHERE name IN ('user', 'admin');

INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, created_at, updated_at)
SELECT UUID(), id, 'viewer', 'authentication.roles.viewer.name', 'authentication.roles.viewer.description',
  '["views_grid","views_kanban","views_calendar","show_assigned_tasks_only"]',
  UNIX_TIMESTAMP() * 1000, UNIX_TIMESTAMP() * 1000
FROM workspaces
WHERE id NOT IN (SELECT workspace_id FROM workspace_roles WHERE name = 'viewer');

INSERT INTO workspace_roles (id, workspace_id, name, displayname, description, permissions, created_at, updated_at)
SELECT UUID(), id, 'editor', 'authentication.roles.editor.name', 'authentication.roles.editor.description',
  '["create_task","update_task","create_single_select_field","update_workspace_view","views_grid","views_kanban","views_calendar","views_gantt","views_form"]',
  UNIX_TIMESTAMP() * 1000, UNIX_TIMESTAMP() * 1000
FROM workspaces
WHERE id NOT IN (SELECT workspace_id FROM workspace_roles WHERE name = 'editor');
