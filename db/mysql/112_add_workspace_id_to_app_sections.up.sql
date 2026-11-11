ALTER TABLE workspace_app_sections ADD COLUMN workspace_id VARCHAR(36) NOT NULL DEFAULT '';
UPDATE workspace_app_sections s JOIN workspace_apps a ON s.app_id = a.id SET s.workspace_id = a.workspace_id WHERE s.workspace_id = '';
