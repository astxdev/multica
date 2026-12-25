CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ext_flow_run_finished ON ext_flow_run (flow_id, completed_at) WHERE parent_run_id IS NULL AND status IN ('completed', 'failed');
