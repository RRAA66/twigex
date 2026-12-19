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
