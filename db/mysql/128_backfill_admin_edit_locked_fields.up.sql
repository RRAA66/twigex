UPDATE workspace_roles SET permissions = CONCAT(permissions, ' edit_locked_fields') WHERE name = 'admin' AND permissions NOT LIKE '%edit_locked_fields%';
