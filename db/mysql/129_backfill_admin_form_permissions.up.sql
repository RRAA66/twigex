UPDATE workspace_roles SET permissions = CONCAT(permissions, ' create_form update_form delete_form') WHERE name = 'admin' AND permissions NOT LIKE '%create_form%';
