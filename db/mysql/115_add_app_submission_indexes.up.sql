CREATE INDEX IF NOT EXISTS idx_app_sessions_app_submitted ON workspace_app_sessions (app_id, submitted_at, id);

CREATE INDEX IF NOT EXISTS idx_app_submissions_task ON workspace_app_submissions (task_id);
