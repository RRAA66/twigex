ALTER TABLE workspace_app_section_fields
    DROP COLUMN autofill_rules,
    ADD COLUMN fetch_from_field VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN fetch_from_col   VARCHAR(100) NOT NULL DEFAULT '';
