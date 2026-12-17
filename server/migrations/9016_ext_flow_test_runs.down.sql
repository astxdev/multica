-- Test runs cannot be represented in the previous schema, so they are removed.
WITH r AS (DELETE FROM ext_flow_run WHERE version_id IS NULL RETURNING id)
DELETE FROM ext_flow_node_run WHERE run_id IN (SELECT id FROM r);

ALTER TABLE ext_flow_run
    DROP COLUMN graph,
    DROP COLUMN step_mode,
    ALTER COLUMN version_id SET NOT NULL,
    DROP CONSTRAINT ext_flow_run_status_check,
    ADD CONSTRAINT ext_flow_run_status_check
        CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed', 'cancelled'));
