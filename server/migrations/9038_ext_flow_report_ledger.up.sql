-- History the flow reports read. Retrying or rerunning a step drops its issue
-- and error from ext_flow_node_run, so both are copied here as they happen.
-- flow_id and run_id are those of the run someone started: loop items and
-- called flows count for it.
CREATE TABLE ext_flow_task_issue (
    issue_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    flow_id UUID NOT NULL,
    run_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE ext_flow_failure (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    flow_id UUID NOT NULL,
    run_id UUID NOT NULL,
    step_id UUID NOT NULL,
    -- Set when the step belongs to a loop item or a called flow.
    parent_step_id UUID,
    node_id TEXT NOT NULL,
    error TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE FUNCTION ext_flow_root_run(start_id UUID) RETURNS TABLE (run_id UUID, flow_id UUID)
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT r.id, r.flow_id, r.parent_run_id FROM ext_flow_run r WHERE r.id = start_id
        UNION ALL
        SELECT p.id, p.flow_id, p.parent_run_id FROM ext_flow_run p JOIN up ON p.id = up.parent_run_id
    )
    SELECT up.id, up.flow_id FROM up WHERE up.parent_run_id IS NULL
$$;

CREATE FUNCTION ext_flow_record_step() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER ext_flow_node_run_history AFTER INSERT OR UPDATE ON ext_flow_node_run
    FOR EACH ROW EXECUTE FUNCTION ext_flow_record_step();

-- What still can be read of the past.
INSERT INTO ext_flow_task_issue (issue_id, workspace_id, flow_id, run_id, created_at)
SELECT n.issue_id, n.workspace_id, root.flow_id, root.run_id, n.started_at
FROM ext_flow_node_run n, LATERAL ext_flow_root_run(n.run_id) root
WHERE n.issue_id IS NOT NULL
ON CONFLICT (issue_id) DO NOTHING;

INSERT INTO ext_flow_failure (workspace_id, flow_id, run_id, step_id, parent_step_id, node_id, error, created_at)
SELECT n.workspace_id, root.flow_id, root.run_id, n.id, r.parent_step_id, n.node_id, n.error, COALESCE(n.completed_at, n.started_at)
FROM ext_flow_node_run n
JOIN ext_flow_run r ON r.id = n.run_id, LATERAL ext_flow_root_run(n.run_id) root
WHERE n.error <> '' AND n.status IN ('failed', 'completed')
  AND NOT EXISTS (
    SELECT 1 FROM ext_flow_run c JOIN ext_flow_node_run cn ON cn.run_id = c.id
    WHERE c.parent_step_id = n.id AND cn.status = 'failed');
