SET @wrr_role_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_roles' AND column_name = 'id'
);
SET @wrr_table_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_tables' AND column_name = 'id'
);

SET @wrr_ddl = CONCAT('CREATE TABLE IF NOT EXISTS workspace_role_row_rules (
    id            VARCHAR(36)  NOT NULL,
    role_id       VARCHAR(36)  ', @wrr_role_type, ' NOT NULL,
    workspace_id  VARCHAR(36)  NOT NULL,
    table_id      VARCHAR(36)  ', @wrr_table_type, ' NOT NULL,
    field_name    VARCHAR(255) NOT NULL,
    record_id     VARCHAR(36)  NOT NULL,
    created_at    BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_role_table_field_record (role_id, table_id, field_name, record_id),
    KEY idx_wrr_table_id (table_id),
    CONSTRAINT fk_wrr_role FOREIGN KEY (role_id) REFERENCES workspace_roles (id) ON DELETE CASCADE,
    CONSTRAINT fk_wrr_table FOREIGN KEY (table_id) REFERENCES workspace_tables (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4');

PREPARE create_wrr FROM @wrr_ddl;
EXECUTE create_wrr;
DEALLOCATE PREPARE create_wrr;
