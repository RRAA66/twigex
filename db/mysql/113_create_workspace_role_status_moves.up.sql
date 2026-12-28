SET @wrsm_role_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_roles' AND column_name = 'id'
);
SET @wrsm_table_type = (
    SELECT CONCAT('CHARACTER SET ', character_set_name, ' COLLATE ', collation_name)
    FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'workspace_tables' AND column_name = 'id'
);

SET @wrsm_ddl = CONCAT('CREATE TABLE IF NOT EXISTS workspace_role_status_moves (
    id            VARCHAR(36)  NOT NULL,
    role_id       VARCHAR(36)  ', @wrsm_role_type, ' NOT NULL,
    workspace_id  VARCHAR(36)  NOT NULL,
    table_id      VARCHAR(36)  ', @wrsm_table_type, ' NOT NULL,
    from_status   VARCHAR(36)  NOT NULL,
    to_status     VARCHAR(36)  NOT NULL,
    locks_row     TINYINT(1)   NOT NULL DEFAULT 0,
    created_at    BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_role_table_move (role_id, table_id, from_status, to_status),
    KEY idx_wrsm_table_id (table_id),
    CONSTRAINT fk_wrsm_role FOREIGN KEY (role_id) REFERENCES workspace_roles (id) ON DELETE CASCADE,
    CONSTRAINT fk_wrsm_table FOREIGN KEY (table_id) REFERENCES workspace_tables (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4');

PREPARE create_wrsm FROM @wrsm_ddl;
EXECUTE create_wrsm;
DEALLOCATE PREPARE create_wrsm;
