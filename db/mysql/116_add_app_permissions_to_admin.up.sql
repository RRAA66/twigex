UPDATE workspace_roles
SET permissions = TRIM(CONCAT(COALESCE(permissions, ''), ' create_app'))
WHERE name = 'admin'
  AND CONCAT(' ', COALESCE(permissions, ''), ' ') NOT LIKE '% create_app %';
UPDATE workspace_roles
SET permissions = TRIM(CONCAT(COALESCE(permissions, ''), ' update_app'))
WHERE name = 'admin'
  AND CONCAT(' ', COALESCE(permissions, ''), ' ') NOT LIKE '% update_app %';
UPDATE workspace_roles
SET permissions = TRIM(CONCAT(COALESCE(permissions, ''), ' delete_app'))
WHERE name = 'admin'
  AND CONCAT(' ', COALESCE(permissions, ''), ' ') NOT LIKE '% delete_app %';
