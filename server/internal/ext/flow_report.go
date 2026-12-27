package ext

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// periodCTE is the start of the last $2 days. It starts at midnight in São
// Paulo, so the days of the chart are whole ones.
const periodCTE = `since AS (
	SELECT (date_trunc('day', now() AT TIME ZONE 'America/Sao_Paulo') - make_interval(days => $2 - 1))
	       AT TIME ZONE 'America/Sao_Paulo' AS at)`

// flowIssuesCTE lists the issues each flow of workspace $1 paid for: the one of
// every step and the ones agents opened under it, unless those are steps of
// their own. The query using it must start with WITH RECURSIVE.
const flowIssuesCTE = `issues AS (
	SELECT issue_id, flow_id, run_id, node_id, 0 AS depth FROM ext_flow_task_issue WHERE workspace_id = $1
	UNION ALL
	SELECT c.id, i.flow_id, i.run_id, i.node_id, i.depth + 1
	FROM issues i JOIN issue c ON c.parent_issue_id = i.issue_id AND c.workspace_id = $1
	WHERE i.depth < 5 AND NOT EXISTS (SELECT 1 FROM ext_flow_task_issue x WHERE x.issue_id = c.id))`

// usageSums adds up task_usage rows aliased u. The uncosted columns are the
// tokens without a price from the provider: only they are estimated.
const usageSums = `sum(u.input_tokens) AS input_tokens, sum(u.output_tokens) AS output_tokens,
	sum(u.cache_read_tokens) AS cache_read_tokens, sum(u.cache_write_tokens) AS cache_write_tokens,
	COALESCE(sum(u.cost_usd_ticks), 0) AS cost_usd_ticks,
	COALESCE(sum(u.input_tokens) FILTER (WHERE u.cost_usd_ticks IS NULL), 0) AS uncosted_input_tokens,
	COALESCE(sum(u.output_tokens) FILTER (WHERE u.cost_usd_ticks IS NULL), 0) AS uncosted_output_tokens,
	COALESCE(sum(u.cache_read_tokens) FILTER (WHERE u.cost_usd_ticks IS NULL), 0) AS uncosted_cache_read_tokens,
	COALESCE(sum(u.cache_write_tokens) FILTER (WHERE u.cost_usd_ticks IS NULL), 0) AS uncosted_cache_write_tokens`

// periodDays reads ?days=, which defaults to a week and goes up to a year.
func periodDays(r *http.Request) int {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 365 {
		return 7
	}
	return days
}

// flowReport answers GET /flow-reports?days=N with what each flow of the
// workspace ran, spent and got wrong in the period. Money is not computed
// here: the app prices token usage with its own table, so usage goes out per
// provider and model.
func (a *API) flowReport(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	days := periodDays(r)
	var out []byte
	if err := a.DB.QueryRow(r.Context(), `
		WITH RECURSIVE `+periodCTE+`, `+flowIssuesCTE+`,
		runs AS (
		  SELECT flow_id, count(*) AS runs,
		         count(*) FILTER (WHERE status = 'completed') AS completed,
		         count(*) FILTER (WHERE status = 'failed') AS failed,
		         COALESCE(avg(EXTRACT(EPOCH FROM completed_at - created_at)) FILTER (WHERE status = 'completed'), 0) AS avg_seconds
		  FROM ext_flow_run, since
		  WHERE workspace_id = $1 AND parent_run_id IS NULL AND created_at >= since.at
		  GROUP BY flow_id),
		tasks AS (
		  SELECT i.flow_id, t.id, t.started_at, t.completed_at
		  FROM issues i
		  JOIN agent_task_queue t ON t.issue_id = i.issue_id, since
		  WHERE t.created_at >= since.at),
		time AS (
		  SELECT flow_id, COALESCE(sum(EXTRACT(EPOCH FROM completed_at - started_at)), 0) AS agent_seconds
		  FROM tasks GROUP BY flow_id),
		usage AS (
		  SELECT flow_id, jsonb_agg(to_jsonb(m) - 'flow_id') AS usage FROM (
		    SELECT t.flow_id, u.provider, u.model, `+usageSums+`
		    FROM tasks t JOIN task_usage u ON u.task_id = t.id
		    GROUP BY t.flow_id, u.provider, u.model) m
		  GROUP BY flow_id),
		failures AS (
		  SELECT f.* FROM ext_flow_failure f, since WHERE f.workspace_id = $1 AND f.created_at >= since.at)
		SELECT jsonb_build_object(
		  'flows', COALESCE((
		    SELECT jsonb_agg(jsonb_build_object('flow_id', f.id, 'name', f.name,
		      'runs', COALESCE(r.runs, 0), 'completed', COALESCE(r.completed, 0), 'failed', COALESCE(r.failed, 0),
		      'avg_seconds', COALESCE(r.avg_seconds, 0), 'agent_seconds', COALESCE(t.agent_seconds, 0),
		      'errors', (SELECT count(*) FROM failures x WHERE x.flow_id = f.id),
		      'usage', COALESCE(u.usage, '[]')) ORDER BY f.name)
		    FROM ext_flow f
		    LEFT JOIN runs r ON r.flow_id = f.id
		    LEFT JOIN time t ON t.flow_id = f.id
		    LEFT JOIN usage u ON u.flow_id = f.id
		    WHERE f.workspace_id = $1 AND (r.runs IS NOT NULL OR t.flow_id IS NOT NULL
		      OR EXISTS (SELECT 1 FROM failures x WHERE x.flow_id = f.id))), '[]'),
		  'errors_by_day', (
		    SELECT jsonb_agg(jsonb_build_object('day', to_char(d, 'YYYY-MM-DD'), 'count', (
		      SELECT count(*) FROM failures x WHERE (x.created_at AT TIME ZONE 'America/Sao_Paulo')::date = d::date)) ORDER BY d)
		    FROM since, generate_series(since.at AT TIME ZONE 'America/Sao_Paulo', now() AT TIME ZONE 'America/Sao_Paulo', interval '1 day') d),
		  'recent_errors', COALESCE((
		    SELECT jsonb_agg(jsonb_build_object('flow_name', f.name, 'node_id', x.node_id, 'error', left(x.error, 500), 'at', x.created_at) ORDER BY x.created_at DESC)
		    FROM (SELECT * FROM failures ORDER BY created_at DESC LIMIT 20) x JOIN ext_flow f ON f.id = x.flow_id), '[]'))`,
		ws, days).Scan(&out); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to build the report")
		return
	}
	respond(w, http.StatusOK, json.RawMessage(out))
}
