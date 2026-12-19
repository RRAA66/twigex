CREATE TABLE IF NOT EXISTS workspace_table_stats (
    table_id           VARCHAR(36)  NOT NULL PRIMARY KEY,
    epoch              BIGINT       NOT NULL DEFAULT 0,
    totals_state       VARCHAR(20)  NOT NULL DEFAULT 'none',
    totals_built_at    BIGINT       NOT NULL DEFAULT 0,
    row_count          BIGINT       NOT NULL DEFAULT 0,
    clock_mode         VARCHAR(10)  NOT NULL DEFAULT 'read',
    clock_refreshed_at BIGINT       NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
