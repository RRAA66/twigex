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
