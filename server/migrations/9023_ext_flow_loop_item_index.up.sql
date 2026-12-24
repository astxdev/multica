CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ext_flow_run_item_idx ON ext_flow_run (parent_step_id, loop_index) WHERE parent_step_id IS NOT NULL;
