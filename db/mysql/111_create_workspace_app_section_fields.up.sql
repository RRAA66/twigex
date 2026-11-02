CREATE TABLE IF NOT EXISTS workspace_app_section_fields (
    id              VARCHAR(36)  NOT NULL,
    section_id      VARCHAR(36)  NOT NULL,
    header_name     VARCHAR(255) NOT NULL DEFAULT '',
    label           VARCHAR(255) NOT NULL DEFAULT '',
    placeholder     VARCHAR(500) NOT NULL DEFAULT '',
    description     TEXT,
    required        TINYINT(1)   NOT NULL DEFAULT 0,
    visible         TINYINT(1)   NOT NULL DEFAULT 1,
    sort_order      INT          NOT NULL DEFAULT 0,
    column_position TINYINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_section_fields_section (section_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
