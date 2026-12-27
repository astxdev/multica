CREATE OR REPLACE FUNCTION ext_flow_record_step() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    failed BOOLEAN := FALSE;
BEGIN
    IF NEW.issue_id IS NOT NULL THEN
        INSERT INTO ext_flow_task_issue (issue_id, workspace_id, flow_id, run_id)
        SELECT NEW.issue_id, NEW.workspace_id, root.flow_id, root.run_id FROM ext_flow_root_run(NEW.run_id) root
        ON CONFLICT (issue_id) DO NOTHING;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.error <> '' THEN
        -- A retry, a final failure, or a failure the flow handled.
        failed := NEW.attempt > OLD.attempt
            OR (NEW.status = 'failed' AND OLD.status <> 'failed')
            OR (NEW.status = 'completed' AND OLD.status <> 'completed');
    END IF;
    -- A loop or called flow that failed because of a step inside it is the
    -- same error, already recorded.
    IF failed AND NOT EXISTS (SELECT 1 FROM ext_flow_failure f WHERE f.parent_step_id = NEW.id) THEN
        INSERT INTO ext_flow_failure (workspace_id, flow_id, run_id, step_id, parent_step_id, node_id, error)
        SELECT NEW.workspace_id, root.flow_id, root.run_id, NEW.id, r.parent_step_id, NEW.node_id, NEW.error
        FROM ext_flow_root_run(NEW.run_id) root, ext_flow_run r WHERE r.id = NEW.run_id;
    END IF;
    RETURN NEW;
END $$;

DROP FUNCTION ext_flow_root_node(UUID, TEXT);
ALTER TABLE ext_flow_task_issue DROP COLUMN node_id;
