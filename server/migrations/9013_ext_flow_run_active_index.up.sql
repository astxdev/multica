CREATE INDEX CONCURRENTLY IF NOT EXISTS ext_flow_run_active_idx ON ext_flow_run (created_at) WHERE status = 'running';
