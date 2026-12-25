package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// A failure stays in the report after the step is retried or removed.
func TestFlowReportKeepsFailuresOfRerunSteps(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	flow, run, step := uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		for _, table := range []string{"ext_flow_failure", "ext_flow_task_issue", "ext_flow_node_run", "ext_flow_run", "ext_flow"} {
			_, _ = s.pool.Exec(ctx, `DELETE FROM `+table+` WHERE workspace_id = $1`, s.ws)
		}
	})
	s.seedRows(`INSERT INTO ext_flow (id, workspace_id, name, draft, created_by) VALUES ($1, $2, 'Relatório', '{}', $1)`, flow, s.ws)
	s.seedRows(`INSERT INTO ext_flow_run (id, workspace_id, flow_id, version_id, status, trigger, current_node, input, created_by)
		VALUES ($1, $2, $3, $3, 'running', 'manual', 'a', '{}', $3)`, run, s.ws, flow)
	s.seedRows(`INSERT INTO ext_flow_node_run (id, workspace_id, run_id, node_id, status) VALUES ($1, $2, $3, 'a', 'running')`, step, s.ws, run)
	issue := s.child("step", "todo", "")
	// Not seedRows, which turns triggers off.
	exec := func(sql string, args ...any) {
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE ext_flow_node_run SET issue_id = $2 WHERE id = $1`, step, issue)
	// A retry gives the step a new id and drops the issue.
	next := uuid.New()
	exec(`UPDATE ext_flow_node_run SET id = $2, attempt = 1, error = 'caiu', issue_id = NULL WHERE id = $1`, step, next)
	exec(`UPDATE ext_flow_node_run SET status = 'failed', error = 'caiu de novo' WHERE id = $1`, next)
	s.seedRows(`DELETE FROM ext_flow_node_run WHERE run_id = $1`, run)

	res := s.request((&API{DB: s.pool}).flowReport, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("report: %d %s", res.Code, res.Body.String())
	}
	var out struct {
		Flows []struct {
			Name         string
			Runs, Errors int
		}
		ByDay []struct {
			Count int
		} `json:"errors_by_day"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	// The harness has a flow of its own in the workspace.
	found := false
	for _, f := range out.Flows {
		found = found || f.Name == "Relatório" && f.Runs == 1 && f.Errors == 2
	}
	if !found {
		t.Fatalf("flows: %s", res.Body.String())
	}
	if len(out.ByDay) != 7 || out.ByDay[6].Count != 2 {
		t.Fatalf("by day: %s", res.Body.String())
	}
	var issues int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM ext_flow_task_issue WHERE flow_id = $1 AND issue_id = $2`, flow, issue).Scan(&issues); err != nil || issues != 1 {
		t.Fatalf("issue kept: %d %v", issues, err)
	}
}
