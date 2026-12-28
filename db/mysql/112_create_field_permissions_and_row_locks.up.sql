SET @wfp_role_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_roles' AND column_name = 'id'
);
SET @wfp_table_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_tables' AND column_name = 'id'
);

SET @wfp_ddl = CONCAT('CREATE TABLE IF NOT EXISTS workspace_field_permissions (
    id            VARCHAR(36)  NOT NULL,
    role_id       VARCHAR(36)  ', @wfp_role_type, ' NOT NULL,
    workspace_id  VARCHAR(36)  NOT NULL,
    table_id      VARCHAR(36)  ', @wfp_table_type, ' NOT NULL,
    field_name    VARCHAR(255) NOT NULL,
    access        VARCHAR(16)  NOT NULL,
    created_at    BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_role_table_field (role_id, table_id, field_name),
    KEY idx_wfp_table_id (table_id),
    CONSTRAINT fk_wfp_role FOREIGN KEY (role_id) REFERENCES workspace_roles (id) ON DELETE CASCADE,
    CONSTRAINT fk_wfp_table FOREIGN KEY (table_id) REFERENCES workspace_tables (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4');

PREPARE create_wfp FROM @wfp_ddl;
EXECUTE create_wfp;
DEALLOCATE PREPARE create_wfp;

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
