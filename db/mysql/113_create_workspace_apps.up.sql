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
    active          TINYINT(1)   NOT NULL DEFAULT 1,
    success_message TEXT         NULL,
    created_by      VARCHAR(36)  NOT NULL DEFAULT '',
    created_at      BIGINT(20)   NOT NULL DEFAULT 0,
    updated_at      BIGINT(20)   NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_apps_workspace (workspace_id),
    KEY idx_apps_token (public_token)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_app_sections (
    id                   VARCHAR(36)  NOT NULL,
    app_id               VARCHAR(36)  NOT NULL,
    table_id             VARCHAR(36)  NOT NULL,
    name                 VARCHAR(255) NOT NULL DEFAULT '',
    section_type         VARCHAR(32)  NOT NULL DEFAULT 'form',
    sort_order           INT          NOT NULL DEFAULT 0,
    allow_create         TINYINT(1)   NOT NULL DEFAULT 1,
    allow_edit           TINYINT(1)   NOT NULL DEFAULT 0,
    allow_delete         TINYINT(1)   NOT NULL DEFAULT 0,
    columns              TINYINT      NOT NULL DEFAULT 1,
    created_at           BIGINT(20)   NOT NULL DEFAULT 0,
    workspace_id         VARCHAR(36)  NOT NULL DEFAULT '',
    perm_level           TINYINT      NOT NULL DEFAULT 0,
    name_fill_section_id VARCHAR(36)  NOT NULL DEFAULT '',
    name_fill_field      VARCHAR(100) NOT NULL DEFAULT '',
    aggregation_rules    LONGTEXT     NULL,
    auto_number_field    VARCHAR(100) NOT NULL DEFAULT '',
    auto_number_prefix   VARCHAR(50)  NOT NULL DEFAULT '',
    auto_number_padding  TINYINT      NOT NULL DEFAULT 4,
    auto_number_enabled  TINYINT(1)   NOT NULL DEFAULT 0,
    display_mode         VARCHAR(20)  NOT NULL DEFAULT 'vertical',
    PRIMARY KEY (id),
    KEY idx_app_sections_app (app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_app_section_fields (
    id               VARCHAR(36)  NOT NULL,
    section_id       VARCHAR(36)  NOT NULL,
    header_name      VARCHAR(255) NOT NULL DEFAULT '',
    label            VARCHAR(255) NOT NULL DEFAULT '',
    placeholder      VARCHAR(500) NOT NULL DEFAULT '',
    description      TEXT,
    required         TINYINT(1)   NOT NULL DEFAULT 0,
    visible          TINYINT(1)   NOT NULL DEFAULT 1,
    sort_order       INT          NOT NULL DEFAULT 0,
    column_position  TINYINT      NOT NULL DEFAULT 0,
    fetch_from_field VARCHAR(100) NOT NULL DEFAULT '',
    fetch_from_col   VARCHAR(100) NOT NULL DEFAULT '',
    table_column     TINYINT(1)   NOT NULL DEFAULT 1,
    visibility_rule  LONGTEXT     NULL,
    column_width     INT          NULL,
    PRIMARY KEY (id),
    KEY idx_section_fields_section (section_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_app_sequences (
    section_id  VARCHAR(36) NOT NULL PRIMARY KEY,
    current_val BIGINT      NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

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

CREATE TABLE IF NOT EXISTS workspace_app_sessions (
    id             VARCHAR(36)  NOT NULL,
    app_id         VARCHAR(36)  NOT NULL,
    submitted_by   VARCHAR(36)  NOT NULL DEFAULT '',
    submitted_at   BIGINT(20)   NOT NULL DEFAULT 0,
    submitter_info JSON,
    PRIMARY KEY (id),
    KEY idx_app_sessions_app (app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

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
