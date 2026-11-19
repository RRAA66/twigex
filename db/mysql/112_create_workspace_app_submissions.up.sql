CREATE TABLE IF NOT EXISTS workspace_app_submissions (
    id               VARCHAR(36) NOT NULL,
    session_id       VARCHAR(36) NOT NULL,
    app_id           VARCHAR(36) NOT NULL,
    section_id       VARCHAR(36) NOT NULL,
    task_id          VARCHAR(36) NOT NULL DEFAULT '',
    parent_task_id   VARCHAR(36) NOT NULL DEFAULT '',
    submitted_by     VARCHAR(36) NOT NULL DEFAULT '',
    submitted_at     BIGINT(20)  NOT NULL DEFAULT 0,
    submitter_info   JSON,
    PRIMARY KEY (id),
    KEY idx_app_submissions_session (session_id),
    KEY idx_app_submissions_app (app_id),
    KEY idx_app_submissions_section (section_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
