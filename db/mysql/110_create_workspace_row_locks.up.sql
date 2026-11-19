CREATE TABLE workspace_row_locks (
    id VARCHAR(36) NOT NULL,
    workspace_id VARCHAR(36) NOT NULL,
    table_id VARCHAR(36) NOT NULL,
    row_id VARCHAR(36) NOT NULL,
    field_name VARCHAR(255) NOT NULL,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY idx_table_row_field (table_id, row_id, field_name),
    KEY idx_workspace_id (workspace_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
