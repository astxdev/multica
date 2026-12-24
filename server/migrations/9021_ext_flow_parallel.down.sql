ALTER TABLE ext_flow_run DROP COLUMN active_nodes;

DELETE FROM ext_flow_node_run WHERE status = 'skipped';
UPDATE ext_flow_node_run SET status = 'failed' WHERE status = 'cancelled';
ALTER TABLE ext_flow_node_run
    DROP CONSTRAINT ext_flow_node_run_status_check,
    ADD CONSTRAINT ext_flow_node_run_status_check
        CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed'));
