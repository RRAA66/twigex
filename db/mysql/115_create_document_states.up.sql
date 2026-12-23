CREATE TABLE IF NOT EXISTS workspace_document_states (
    row_id     VARCHAR(36) NOT NULL,
    table_id   VARCHAR(36) NOT NULL,
    state      VARCHAR(16) NOT NULL,
    changed_by VARCHAR(36) NOT NULL DEFAULT '',
    changed_at BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (row_id),
    KEY idx_document_states_table (table_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS workspace_document_amendments (
    row_id       VARCHAR(36) NOT NULL,
    table_id     VARCHAR(36) NOT NULL,
    amended_from VARCHAR(36) NOT NULL,
    created_by   VARCHAR(36) NOT NULL DEFAULT '',
    created_at   BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (row_id),
    KEY idx_document_amendments_from (amended_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
