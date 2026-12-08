CREATE TABLE IF NOT EXISTS workspace_field_sequences (
    table_id    VARCHAR(36)  NOT NULL,
    field_name  VARCHAR(100) NOT NULL,
    current_val BIGINT       NOT NULL DEFAULT 0,
    PRIMARY KEY (table_id, field_name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
