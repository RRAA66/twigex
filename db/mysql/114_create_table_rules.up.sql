CREATE TABLE IF NOT EXISTS workspace_field_sequences (
    table_id    VARCHAR(36)  NOT NULL,
    field_name  VARCHAR(100) NOT NULL,
    current_val BIGINT       NOT NULL DEFAULT 0,
    PRIMARY KEY (table_id, field_name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_table_rules (
    table_id          VARCHAR(36)  NOT NULL,
    workspace_id      VARCHAR(36)  NOT NULL,
    lines_of_table_id VARCHAR(36)  NOT NULL DEFAULT '',
    lines_link_field  VARCHAR(100) NOT NULL DEFAULT '',
    rules             JSON         NULL,
    converted_at      BIGINT       NOT NULL DEFAULT 0,
    conversion        JSON         NULL,
    updated_at        BIGINT       NOT NULL DEFAULT 0,
    PRIMARY KEY (table_id),
    KEY idx_table_rules_lines_of (lines_of_table_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_line_positions (
    row_id    VARCHAR(36) NOT NULL,
    table_id  VARCHAR(36) NOT NULL,
    parent_id VARCHAR(36) NOT NULL,
    position  INT         NOT NULL,
    parent_created_at BIGINT NULL,
    PRIMARY KEY (row_id),
    KEY idx_line_positions_parent (table_id, parent_id, position),
    KEY idx_line_positions_order (table_id, parent_created_at DESC, parent_id, position)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
