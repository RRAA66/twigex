UPDATE workspace_roles
SET permissions = TRIM(CONCAT(COALESCE(permissions, ''), ' edit_locked_fields'))
WHERE name = 'admin'
  AND CONCAT(' ', COALESCE(permissions, ''), ' ') NOT LIKE '% edit_locked_fields %';
