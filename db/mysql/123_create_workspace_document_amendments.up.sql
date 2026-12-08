CREATE TABLE IF NOT EXISTS workspace_document_amendments (
    row_id       VARCHAR(36) NOT NULL,
    table_id     VARCHAR(36) NOT NULL,
    amended_from VARCHAR(36) NOT NULL,
    created_by   VARCHAR(36) NOT NULL DEFAULT '',
    created_at   BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (row_id),
    KEY idx_document_amendments_from (amended_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
