UPDATE workspace_roles
SET permissions = TRIM(CONCAT(COALESCE(permissions, ''), ' manage_automations'))
WHERE name = 'admin'
  AND CONCAT(' ', COALESCE(permissions, ''), ' ') NOT LIKE '% manage_automations %';
