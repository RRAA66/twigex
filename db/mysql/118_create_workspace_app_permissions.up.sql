SET @wap_role_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_roles' AND column_name = 'id'
);
SET @wap_app_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_apps' AND column_name = 'id'
);

SET @wap_ddl = CONCAT('CREATE TABLE IF NOT EXISTS workspace_app_permissions (
    id            VARCHAR(36)  NOT NULL,
    role_id       VARCHAR(36)  ', @wap_role_type, ' NOT NULL,
    workspace_id  VARCHAR(36)  NOT NULL,
    app_id        VARCHAR(36)  ', @wap_app_type, ' NOT NULL,
    action        VARCHAR(64)  NOT NULL,
    created_at    BIGINT       NOT NULL,
    updated_at    BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_role_app_action (role_id, app_id, action),
    KEY idx_wap_app_id (app_id),
    CONSTRAINT fk_wap_role FOREIGN KEY (role_id) REFERENCES workspace_roles (id) ON DELETE CASCADE,
    CONSTRAINT fk_wap_app FOREIGN KEY (app_id) REFERENCES workspace_apps (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4');

PREPARE create_wap FROM @wap_ddl;
EXECUTE create_wap;
DEALLOCATE PREPARE create_wap;

ALTER TABLE workspace_roles ADD COLUMN apps_custom TINYINT(1) NOT NULL DEFAULT 0;
