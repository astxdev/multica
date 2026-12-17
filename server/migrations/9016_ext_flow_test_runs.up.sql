-- Step-by-step test runs of a flow draft. A test run carries its own graph
-- instead of pointing at a published version, and stops in 'paused' between nodes.
ALTER TABLE ext_flow_run
    ADD COLUMN graph JSONB,
    ADD COLUMN step_mode BOOLEAN NOT NULL DEFAULT FALSE,
    ALTER COLUMN version_id DROP NOT NULL,
    DROP CONSTRAINT ext_flow_run_status_check,
    ADD CONSTRAINT ext_flow_run_status_check
        CHECK (status IN ('running', 'paused', 'waiting_approval', 'completed', 'failed', 'cancelled'));
