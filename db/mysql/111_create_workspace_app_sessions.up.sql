CREATE TABLE IF NOT EXISTS workspace_app_sessions (
    id             VARCHAR(36)  NOT NULL,
    app_id         VARCHAR(36)  NOT NULL,
    submitted_by   VARCHAR(36)  NOT NULL DEFAULT '',
    submitted_at   BIGINT(20)   NOT NULL DEFAULT 0,
    submitter_info JSON,
    PRIMARY KEY (id),
    KEY idx_app_sessions_app (app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
