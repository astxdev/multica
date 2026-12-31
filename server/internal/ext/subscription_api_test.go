package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// Usage goes to the client of the issue's project, also through a parent issue;
// the rest keeps the agent's name, and other providers are left out.
func TestSubscriptionReportSplitsUsageByClient(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	client, project, agent := uuid.New(), uuid.New(), uuid.New()
	// Readings are global: keep the test's apart from any other.
	clear := func() { _, _ = s.pool.Exec(ctx, `DELETE FROM ext_claude_limit`) }
	clear()
	t.Cleanup(func() {
		clear()
		_, _ = s.pool.Exec(ctx, `DELETE FROM task_usage WHERE task_id IN (SELECT id FROM agent_task_queue WHERE agent_id = $1)`, agent)
		_, _ = s.pool.Exec(ctx, `DELETE FROM agent_task_queue WHERE agent_id = $1`, agent)
		_, _ = s.pool.Exec(ctx, `DELETE FROM agent WHERE id = $1`, agent)
		for _, table := range []string{"ext_client", "ext_subscription"} {
			_, _ = s.pool.Exec(ctx, `DELETE FROM `+table+` WHERE workspace_id = $1`, s.ws)
		}
	})

	s.seedRows(`INSERT INTO ext_client (id, workspace_id, project_id, name) VALUES ($1, $2, $3, 'Padaria Sol')`, client, s.ws, project)
	s.seedRows(`INSERT INTO agent (id, workspace_id, name, runtime_mode) VALUES ($1, $2, 'social-media-outro', 'local')`, agent, s.ws)
	owned := s.child("post", "todo", "")
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, owned, project)
	sub, loose := uuid.New(), s.child("solta", "todo", "")
	s.seedRows(`INSERT INTO issue (id, workspace_id, title, status, creator_type, creator_id, parent_issue_id, number) VALUES ($1, $2, 'sub', 'todo', 'member', $3, $4, 9001)`,
		sub, s.ws, uuid.New(), owned)
	use := func(issue any, provider, model string, output int) {
		task := uuid.New()
		s.seedRows(`INSERT INTO agent_task_queue (id, agent_id, issue_id, status, runtime_id) VALUES ($1, $2, $3, 'completed', $4)`, task, agent, issue, uuid.New())
		s.seedRows(`INSERT INTO task_usage (task_id, provider, model, output_tokens) VALUES ($1, $2, $3, $4)`, task, provider, model, output)
	}
	use(owned, "claude", "claude-opus-5", 10)
	use(sub, "claude", "claude-opus-5", 5)
	use(loose, "claude", "claude-opus-5", 7)
	use(owned, "codex", "gpt-5", 100)
	use(owned, "claude", "kimi-k2.6", 100)
	s.seedRows(`INSERT INTO ext_claude_limit (limit_window, measured_at, utilization, resets_at) VALUES
		('seven_day', now() - interval '1 hour', 0.1, now() + interval '1 day'),
		('seven_day', now() + interval '1 minute', 0.27, now() + interval '1 day'),
		('five_hour', now(), 0.03, now() + interval '2 hours')`)

	api := &API{DB: s.pool}
	if res := s.request(api.saveSubscription, http.MethodPut, `{"monthly_price":500,"outside_percent":96}`); res.Code != http.StatusBadRequest {
		t.Fatalf("share out of range: %d", res.Code)
	}
	if res := s.request(api.saveSubscription, http.MethodPut, `{"monthly_price":500,"outside_percent":25}`); res.Code != http.StatusNoContent {
		t.Fatalf("save: %d %s", res.Code, res.Body.String())
	}
	res := s.request(api.subscriptionReport, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("report: %d %s", res.Code, res.Body.String())
	}
	type row struct {
		ClientID *uuid.UUID `json:"client_id"`
		Agent    string     `json:"agent"`
		Model    string     `json:"model"`
		Output   int        `json:"output_tokens"`
	}
	var out struct {
		Setting struct {
			Price   float64 `json:"monthly_price"`
			Outside int     `json:"outside_percent"`
		} `json:"setting"`
		Limits []struct {
			Window      string  `json:"limit_window"`
			Utilization float64 `json:"utilization"`
		} `json:"limits"`
		Calibration struct {
			Utilization float64 `json:"utilization"`
		} `json:"calibration"`
		Usage []row `json:"usage"`
		Week  []row `json:"week_usage"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Setting.Price != 500 || out.Setting.Outside != 25 {
		t.Fatalf("setting: %+v", out.Setting)
	}
	// Only the newest reading of each window.
	if len(out.Limits) != 2 || out.Limits[1].Window != "seven_day" || out.Limits[1].Utilization < 0.269 {
		t.Fatalf("limits: %+v", out.Limits)
	}
	byClient := map[string]int{}
	for _, u := range out.Usage {
		key := u.Agent
		if u.ClientID != nil {
			key = u.ClientID.String()
		}
		byClient[key] += u.Output
	}
	if len(byClient) != 2 || byClient[client.String()] != 15 || byClient["social-media-outro"] != 7 {
		t.Fatalf("usage: %+v", byClient)
	}
	if len(out.Week) != 1 || out.Week[0].Output != 22 || out.Calibration.Utilization < 0.269 {
		t.Fatalf("week: %+v %+v", out.Week, out.Calibration)
	}
}
