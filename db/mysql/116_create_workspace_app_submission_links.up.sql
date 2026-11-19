CREATE TABLE IF NOT EXISTS workspace_app_submission_links (
    id               VARCHAR(36)  NOT NULL,
    session_id       VARCHAR(36)  NOT NULL,
    app_id           VARCHAR(36)  NOT NULL DEFAULT '',
    section_id       VARCHAR(36)  NOT NULL DEFAULT '',
    workspace_id     VARCHAR(36)  NOT NULL DEFAULT '',
    table_id         VARCHAR(36)  NOT NULL DEFAULT '',
    record_id        VARCHAR(36)  NOT NULL DEFAULT '',
    created_at       BIGINT(20)   NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_app_sub_links_session (session_id),
    KEY idx_app_sub_links_app     (app_id),
    KEY idx_app_sub_links_record  (record_id),
    KEY idx_app_sub_links_section (section_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
