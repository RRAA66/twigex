CREATE TABLE IF NOT EXISTS workspace_table_totals (
    table_id VARCHAR(36)    NOT NULL,
    field    VARCHAR(100)   NOT NULL,
    status   VARCHAR(50)    NOT NULL DEFAULT '',
    epoch    BIGINT         NOT NULL DEFAULT 0,
    total    DECIMAL(30,2)  NOT NULL DEFAULT 0,
    numbers  BIGINT         NOT NULL DEFAULT 0,
    others   BIGINT         NOT NULL DEFAULT 0,
    PRIMARY KEY (table_id, field, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_table_total_deltas (
    id       BIGINT         NOT NULL AUTO_INCREMENT PRIMARY KEY,
    table_id VARCHAR(36)    NOT NULL,
    epoch    BIGINT         NOT NULL,
    field    VARCHAR(100)   NOT NULL,
    status   VARCHAR(50)    NOT NULL DEFAULT '',
    total    DECIMAL(30,2)  NOT NULL DEFAULT 0,
    numbers  BIGINT         NOT NULL DEFAULT 0,
    others   BIGINT         NOT NULL DEFAULT 0,
    KEY idx_total_deltas_table (table_id, epoch, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_table_stats (
    table_id           VARCHAR(36)  NOT NULL PRIMARY KEY,
    epoch              BIGINT       NOT NULL DEFAULT 0,
    totals_state       VARCHAR(20)  NOT NULL DEFAULT 'none',
    totals_built_at    BIGINT       NOT NULL DEFAULT 0,
    row_count          BIGINT       NOT NULL DEFAULT 0,
    clock_mode         VARCHAR(10)  NOT NULL DEFAULT 'read',
    clock_refreshed_at BIGINT       NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
