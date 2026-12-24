-- "For each item" loops: every item is a run of the loop body, pointing at the
-- run and the step it belongs to.
ALTER TABLE ext_flow_run
    ADD COLUMN parent_run_id UUID,
    ADD COLUMN parent_step_id UUID,
    ADD COLUMN loop_index INTEGER;
