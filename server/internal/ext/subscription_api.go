package ext

import (
	"encoding/json"
	"net/http"
)

// subscriptionReport answers GET /claude-subscription?days=N with what the app
// needs to split a Claude subscription between clients: the last reading of
// each limit window, the workspace's setting, its clients and the Claude usage
// per client and agent. Money is not computed here, as in flowReport.
//
// A task belongs to the client whose project its issue is in, looking up the
// parents when the issue has none. The app places the rest by the agent's name.
// The capacity of the subscription is estimated from "calibration", the newest
// weekly reading with at least 10% used (less is mostly rounding), and
// week_usage, what the workspace used in that window up to the reading.
func (a *API) subscriptionReport(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var out []byte
	if err := a.DB.QueryRow(r.Context(), `
		WITH RECURSIVE `+periodCTE+`,
		claude AS NOT MATERIALIZED (
		  SELECT t.issue_id, t.created_at AS task_at, g.name AS agent, u.created_at, u.provider, u.model,
		         u.input_tokens, u.output_tokens, u.cache_read_tokens, u.cache_write_tokens, u.cost_usd_ticks
		  FROM task_usage u
		  JOIN agent_task_queue t ON t.id = u.task_id
		  JOIN agent g ON g.id = t.agent_id AND g.workspace_id = $1
		  -- Other runtimes and models do not spend the Claude subscription.
		  WHERE u.provider = 'claude' AND u.model LIKE 'claude%'),
		used AS (SELECT c.* FROM claude c, since WHERE c.task_at >= since.at),
		up AS (
		  SELECT i.id AS leaf, i.parent_issue_id, i.project_id, 0 AS depth
		  FROM issue i WHERE i.workspace_id = $1 AND i.id IN (SELECT issue_id FROM used)
		  UNION ALL
		  SELECT up.leaf, p.parent_issue_id, p.project_id, up.depth + 1
		  FROM up JOIN issue p ON p.id = up.parent_issue_id AND p.workspace_id = $1
		  WHERE up.project_id IS NULL AND up.depth < 5),
		owner AS (
		  SELECT DISTINCT ON (up.leaf) up.leaf, c.id AS client_id
		  FROM up JOIN ext_client c ON c.project_id = up.project_id AND c.workspace_id = $1
		  ORDER BY up.leaf, c.created_at),
		latest AS (
		  SELECT DISTINCT ON (limit_window) limit_window, utilization, resets_at, measured_at
		  FROM ext_claude_limit ORDER BY limit_window, measured_at DESC),
		calibration AS (
		  SELECT utilization, resets_at, measured_at FROM ext_claude_limit
		  WHERE limit_window = 'seven_day' AND utilization >= 0.1 ORDER BY measured_at DESC LIMIT 1)
		SELECT jsonb_build_object(
		  'setting', (SELECT jsonb_build_object('monthly_price', monthly_price, 'outside_percent', outside_percent)
		    FROM ext_subscription WHERE workspace_id = $1),
		  'limits', COALESCE((SELECT jsonb_agg(to_jsonb(latest)) FROM latest), '[]'),
		  'calibration', (SELECT jsonb_build_object('utilization', utilization) FROM calibration),
		  'clients', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name) ORDER BY name)
		    FROM ext_client WHERE workspace_id = $1), '[]'),
		  'usage', COALESCE((SELECT jsonb_agg(to_jsonb(m)) FROM (
		    SELECT o.client_id, u.agent, u.provider, u.model, `+usageSums+`
		    FROM used u LEFT JOIN owner o ON o.leaf = u.issue_id
		    GROUP BY o.client_id, u.agent, u.provider, u.model) m), '[]'),
		  'week_usage', COALESCE((SELECT jsonb_agg(to_jsonb(m)) FROM (
		    SELECT u.provider, u.model, `+usageSums+`
		    FROM claude u JOIN calibration c
		      ON u.created_at >= c.resets_at - interval '7 days' AND u.created_at <= c.measured_at
		    GROUP BY u.provider, u.model) m), '[]'))`,
		ws, periodDays(r)).Scan(&out); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to build the subscription report")
		return
	}
	respond(w, http.StatusOK, json.RawMessage(out))
}

// saveSubscription answers PUT /claude-subscription with the monthly price of
// the subscription and the share of it used outside Multica.
func (a *API) saveSubscription(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var in struct {
		MonthlyPrice   float64 `json:"monthly_price"`
		OutsidePercent int     `json:"outside_percent"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid body")
		return
	}
	// 100% outside would leave nothing to split and divide by zero in the app.
	if in.MonthlyPrice < 0 || in.MonthlyPrice > 1_000_000 || in.OutsidePercent < 0 || in.OutsidePercent > 95 {
		respondError(w, http.StatusBadRequest, "price or share out of range")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_subscription (workspace_id, monthly_price, outside_percent) VALUES ($1, $2, $3)
		ON CONFLICT (workspace_id) DO UPDATE SET monthly_price = EXCLUDED.monthly_price,
		  outside_percent = EXCLUDED.outside_percent, updated_at = now()`,
		ws, in.MonthlyPrice, in.OutsidePercent); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
