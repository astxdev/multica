CREATE INDEX CONCURRENTLY IF NOT EXISTS ext_guardrail_event_workspace_idx ON ext_guardrail_event (workspace_id, created_at DESC);
