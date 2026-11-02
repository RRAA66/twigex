ALTER TABLE workspace_tables ADD COLUMN created_at BIGINT(20) NOT NULL DEFAULT 0;

UPDATE workspace_tables t
JOIN (
    SELECT table_id, MIN(created_at) AS created_at
    FROM workspace_view
    WHERE view_type = 'grid'
      AND deleted_at IS NULL
    GROUP BY table_id
) v ON v.table_id = t.id
SET t.created_at = v.created_at
WHERE t.created_at = 0;

UPDATE workspace_tables SET created_at = UNIX_TIMESTAMP() WHERE created_at = 0;
