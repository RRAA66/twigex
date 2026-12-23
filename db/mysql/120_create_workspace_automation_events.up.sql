CREATE TABLE IF NOT EXISTS workspace_automation_events (
    id             VARCHAR(36) NOT NULL,
    workspace_id   VARCHAR(36) NOT NULL,
    table_id       VARCHAR(36) NOT NULL,
    kind           VARCHAR(32) NOT NULL,
    row_ids        JSON        NULL,
    changes        JSON        NULL,
    source         JSON        NULL,
    actor_id       VARCHAR(36) NOT NULL DEFAULT '',
    origin_run_id  VARCHAR(36) NOT NULL DEFAULT '',
    depth          INT         NOT NULL DEFAULT 0,
    status         VARCHAR(16) NOT NULL DEFAULT 'pending',
    claimed_by     VARCHAR(64) NOT NULL DEFAULT '',
    claimed_at     BIGINT      NOT NULL DEFAULT 0,
    created_at     BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_automation_events_pending (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
