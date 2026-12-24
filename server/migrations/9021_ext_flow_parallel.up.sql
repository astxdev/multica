-- Parallel branches in flows (RF-31). A step can now be skipped (branch not
-- taken) or cancelled (another branch failed), and a run has several active nodes.
ALTER TABLE ext_flow_node_run
    DROP CONSTRAINT ext_flow_node_run_status_check,
    ADD CONSTRAINT ext_flow_node_run_status_check
        CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed', 'skipped', 'cancelled'));

ALTER TABLE ext_flow_run
    ADD COLUMN active_nodes TEXT[] NOT NULL DEFAULT '{}';
