INSERT INTO workspace_app_members (id, app_id, user_id, can_view_submissions, max_perm_level, created_at)
SELECT REPLACE(UUID(), '-', ''), wa.id, wa.created_by, 1, 127, UNIX_TIMESTAMP()
FROM workspace_apps wa
WHERE NOT EXISTS (
    SELECT 1 FROM workspace_app_members wam
    WHERE wam.app_id = wa.id AND wam.user_id = wa.created_by
);
