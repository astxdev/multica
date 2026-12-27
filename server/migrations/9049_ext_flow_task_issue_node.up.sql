-- Which node each issue of a flow belongs to, so its cost can be shown per
-- node. A step of a loop body keeps its own node; a step of a called flow
-- counts for the node that called it, which is the one in the flow's graph.
ALTER TABLE ext_flow_task_issue ADD COLUMN node_id TEXT NOT NULL DEFAULT '';

CREATE FUNCTION ext_flow_root_node(start_id UUID, own_node TEXT) RETURNS TEXT
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT r.flow_id, r.parent_run_id, r.parent_step_id, 0 AS depth FROM ext_flow_run r WHERE r.id = start_id
        UNION ALL
        SELECT p.flow_id, p.parent_run_id, p.parent_step_id, up.depth + 1 FROM ext_flow_run p JOIN up ON p.id = up.parent_run_id
    )
    -- The outermost run of another flow on the way up was started by the node
    -- of the flow someone ran.
    SELECT COALESCE((
        SELECT s.node_id FROM up JOIN ext_flow_node_run s ON s.id = up.parent_step_id
        WHERE up.flow_id <> (SELECT flow_id FROM up WHERE parent_run_id IS NULL)
        ORDER BY up.depth DESC LIMIT 1), own_node)
$$;

CREATE OR REPLACE FUNCTION ext_flow_record_step() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    failed BOOLEAN := FALSE;
BEGIN
    IF NEW.issue_id IS NOT NULL THEN
        INSERT INTO ext_flow_task_issue (issue_id, workspace_id, flow_id, run_id, node_id)
        SELECT NEW.issue_id, NEW.workspace_id, root.flow_id, root.run_id, ext_flow_root_node(NEW.run_id, NEW.node_id)
        FROM ext_flow_root_run(NEW.run_id) root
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

-- What still can be read of the past.
UPDATE ext_flow_task_issue x SET node_id = ext_flow_root_node(n.run_id, n.node_id)
FROM ext_flow_node_run n WHERE n.issue_id = x.issue_id;
