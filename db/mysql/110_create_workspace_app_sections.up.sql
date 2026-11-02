CREATE TABLE IF NOT EXISTS workspace_app_sections (
    id           VARCHAR(36)  NOT NULL,
    app_id       VARCHAR(36)  NOT NULL,
    table_id     VARCHAR(36)  NOT NULL,
    name         VARCHAR(255) NOT NULL DEFAULT '',
    section_type VARCHAR(32)  NOT NULL DEFAULT 'form',
    sort_order   INT          NOT NULL DEFAULT 0,
    allow_create TINYINT(1)   NOT NULL DEFAULT 1,
    allow_edit   TINYINT(1)   NOT NULL DEFAULT 0,
    allow_delete TINYINT(1)   NOT NULL DEFAULT 0,
    columns      TINYINT      NOT NULL DEFAULT 1,
    created_at   BIGINT(20)   NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_app_sections_app (app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
