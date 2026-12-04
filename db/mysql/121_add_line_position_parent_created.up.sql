ALTER TABLE workspace_line_positions
    ADD COLUMN parent_created_at BIGINT NULL,
    ADD KEY idx_line_positions_order (table_id, parent_created_at DESC, parent_id, position);
