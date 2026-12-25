CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ext_flow_failure_parent ON ext_flow_failure (parent_step_id) WHERE parent_step_id IS NOT NULL;
