CREATE TABLE IF NOT EXISTS workspace_app_permissions (
    id            VARCHAR(36)  NOT NULL,
    role_id       VARCHAR(36)  NOT NULL,
    workspace_id  VARCHAR(36)  NOT NULL,
    app_id        VARCHAR(36)  NOT NULL,
    action        VARCHAR(64)  NOT NULL,
    level         TINYINT      NOT NULL DEFAULT 0,
    created_at    BIGINT       NOT NULL,
    updated_at    BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_role_app_action (role_id, app_id, action),
    KEY idx_wap_app_id (app_id),
    CONSTRAINT fk_wap_role FOREIGN KEY (role_id) REFERENCES workspace_roles (id) ON DELETE CASCADE,
    CONSTRAINT fk_wap_app FOREIGN KEY (app_id) REFERENCES workspace_apps (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

ALTER TABLE workspace_roles ADD COLUMN apps_custom TINYINT(1) NOT NULL DEFAULT 0;

UPDATE workspace_roles
SET apps_custom = 1
WHERE id IN (SELECT role_id FROM workspace_app_permissions);
