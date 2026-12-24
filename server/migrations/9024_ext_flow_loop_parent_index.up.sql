CREATE INDEX CONCURRENTLY IF NOT EXISTS ext_flow_run_parent_idx ON ext_flow_run (parent_run_id) WHERE parent_run_id IS NOT NULL;
