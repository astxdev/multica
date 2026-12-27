package ext

import (
	"encoding/json"
	"net/http"
)

// flowCosts answers GET /flow-costs?days=N with what each node of each flow
// used in the period, per execution, agent and model, plus the nodes and
// executions needed to name them. Money is not computed here, as in flowReport.
//
// A task counts on the node that opened its issue, except when a flow comment
// started it (comment_children): then on the node that commented. The comment
// carries the step in its "flow-step:" marker.
func (a *API) flowCosts(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var out []byte
	if err := a.DB.QueryRow(r.Context(), `
		WITH RECURSIVE `+periodCTE+`, `+flowIssuesCTE+`,
		used AS (
		  SELECT i.flow_id, i.run_id,
		         CASE WHEN s.id IS NULL THEN i.node_id ELSE ext_flow_root_node(s.run_id, s.node_id) END AS node_id,
		         COALESCE(g.name, '') AS agent, u.task_id, u.provider, u.model, u.input_tokens, u.output_tokens,
		         u.cache_read_tokens, u.cache_write_tokens, u.cost_usd_ticks
		  FROM issues i
		  JOIN agent_task_queue t ON t.issue_id = i.issue_id
		  JOIN task_usage u ON u.task_id = t.id
		  CROSS JOIN since
		  LEFT JOIN agent g ON g.id = t.agent_id AND g.workspace_id = $1
		  -- Only sub-issues: the issue of a step is that step's work.
		  LEFT JOIN comment c ON c.id = t.trigger_comment_id AND i.depth > 0
		  LEFT JOIN ext_flow_node_run s ON s.workspace_id = $1 AND s.id =
		    substring(c.content from 'flow-step:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})')::uuid
		  WHERE t.created_at >= since.at),
		steps AS (
		  SELECT flow_id, run_id, node_id, count(DISTINCT task_id) AS tasks FROM used GROUP BY flow_id, run_id, node_id),
		models AS (
		  SELECT flow_id, run_id, node_id, jsonb_agg(to_jsonb(m) - 'flow_id' - 'run_id' - 'node_id') AS usage FROM (
		    SELECT u.flow_id, u.run_id, u.node_id, u.agent, u.provider, u.model, `+usageSums+`
		    FROM used u GROUP BY u.flow_id, u.run_id, u.node_id, u.agent, u.provider, u.model) m
		  GROUP BY flow_id, run_id, node_id)
		SELECT jsonb_build_object('flows', COALESCE((
		  SELECT jsonb_agg(jsonb_build_object('flow_id', f.id, 'name', f.name,
		    'nodes', COALESCE((
		      SELECT jsonb_agg(jsonb_build_object('id', n.node->>'id', 'type', n.node->>'type', 'agent', COALESCE(g.name, '')) ORDER BY n.ord)
		      FROM jsonb_array_elements(CASE WHEN jsonb_typeof(f.draft->'nodes') = 'array' THEN f.draft->'nodes' ELSE '[]' END)
		           WITH ORDINALITY AS n(node, ord)
		      LEFT JOIN agent g ON g.workspace_id = $1 AND g.id::text = n.node->>'agent_id'), '[]'),
		    'runs', COALESCE((
		      SELECT jsonb_agg(jsonb_build_object('id', x.id, 'created_at', x.created_at) ORDER BY x.created_at DESC)
		      FROM ext_flow_run x WHERE x.workspace_id = $1 AND x.id IN (SELECT run_id FROM steps WHERE flow_id = f.id)), '[]'),
		    'steps', (
		      SELECT jsonb_agg(jsonb_build_object('run_id', s.run_id, 'node_id', s.node_id, 'tasks', s.tasks, 'usage', m.usage))
		      FROM steps s JOIN models m USING (flow_id, run_id, node_id) WHERE s.flow_id = f.id)
		  ) ORDER BY f.name)
		  FROM ext_flow f WHERE f.workspace_id = $1 AND f.id IN (SELECT flow_id FROM steps)), '[]'))`,
		ws, periodDays(r)).Scan(&out); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to build the cost report")
		return
	}
	respond(w, http.StatusOK, json.RawMessage(out))
}
