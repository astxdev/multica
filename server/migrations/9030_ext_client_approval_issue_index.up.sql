CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ext_client_approval_issue ON ext_client_approval (workspace_id, issue_id, created_at DESC);
