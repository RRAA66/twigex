CREATE TABLE IF NOT EXISTS workspace_field_sequences (
    table_id    VARCHAR(36)  NOT NULL,
    field_name  VARCHAR(100) NOT NULL,
    current_val BIGINT       NOT NULL DEFAULT 0,
    PRIMARY KEY (table_id, field_name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

INSERT INTO workspace_field_sequences (table_id, field_name, current_val)
SELECT s.table_id, s.auto_number_field, MAX(q.current_val)
FROM workspace_app_sequences q
INNER JOIN workspace_app_sections s ON s.id = q.section_id
WHERE s.auto_number_field <> ''
GROUP BY s.table_id, s.auto_number_field;
