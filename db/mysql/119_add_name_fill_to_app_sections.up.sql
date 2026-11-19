ALTER TABLE workspace_app_sections
    ADD COLUMN name_fill_section_id VARCHAR(36) NOT NULL DEFAULT '',
    ADD COLUMN name_fill_field      VARCHAR(100) NOT NULL DEFAULT '';
