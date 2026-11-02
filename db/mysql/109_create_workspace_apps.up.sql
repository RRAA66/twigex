CREATE TABLE IF NOT EXISTS workspace_apps (
    id              VARCHAR(36)  NOT NULL,
    workspace_id    VARCHAR(36)  NOT NULL,
    name            VARCHAR(255) NOT NULL DEFAULT '',
    description     TEXT,
    cover_image     VARCHAR(500),
    cover_position  INT          NOT NULL DEFAULT 50,
    logo            VARCHAR(500),
    accent_color    VARCHAR(20)  NOT NULL DEFAULT '#4F46E5',
    public_token    VARCHAR(64)  UNIQUE,
    requires_login  TINYINT(1)   NOT NULL DEFAULT 0,
    active          TINYINT(1)   NOT NULL DEFAULT 1,
    created_by      VARCHAR(36)  NOT NULL DEFAULT '',
    created_at      BIGINT(20)   NOT NULL DEFAULT 0,
    updated_at      BIGINT(20)   NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_apps_workspace (workspace_id),
    KEY idx_apps_token (public_token)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
