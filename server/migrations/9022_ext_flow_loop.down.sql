DELETE FROM ext_flow_node_run WHERE run_id IN (SELECT id FROM ext_flow_run WHERE parent_run_id IS NOT NULL);
DELETE FROM ext_flow_run WHERE parent_run_id IS NOT NULL;
ALTER TABLE ext_flow_run
    DROP COLUMN parent_run_id,
    DROP COLUMN parent_step_id,
    DROP COLUMN loop_index;
