ALTER TABLE workspace_app_sections
    ADD COLUMN auto_number_field   VARCHAR(100)  NOT NULL DEFAULT '',
    ADD COLUMN auto_number_prefix  VARCHAR(50)   NOT NULL DEFAULT '',
    ADD COLUMN auto_number_padding TINYINT       NOT NULL DEFAULT 4,
    ADD COLUMN auto_number_enabled TINYINT(1)    NOT NULL DEFAULT 0,
    ADD COLUMN display_mode        VARCHAR(20)   NOT NULL DEFAULT 'vertical';

ALTER TABLE workspace_app_section_fields
    ADD COLUMN table_column TINYINT(1) NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS workspace_app_sequences (
    section_id  VARCHAR(36) NOT NULL PRIMARY KEY,
    current_val BIGINT      NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
