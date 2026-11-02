CREATE TABLE IF NOT EXISTS workspace_app_members (
    id                    VARCHAR(36)  NOT NULL,
    app_id                VARCHAR(36)  NOT NULL,
    user_id               VARCHAR(36)  NOT NULL,
    can_view_submissions  TINYINT(1)   NOT NULL DEFAULT 0,
    max_perm_level        TINYINT      NOT NULL DEFAULT 0,
    created_at            BIGINT(20)   NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    UNIQUE KEY uq_app_member (app_id, user_id),
    KEY idx_app_members_app (app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
