package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// Each node pays for its issue and what agents opened under it: a loop body node
// for itself, a called flow for the node that called it.
func TestFlowCostsPerNode(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	flow, called, run, item, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	loopStep, callStep := uuid.New(), uuid.New()
	var issues []any
	t.Cleanup(func() {
		for _, table := range []string{"ext_flow_task_issue", "ext_flow_node_run", "ext_flow_run", "ext_flow"} {
			_, _ = s.pool.Exec(ctx, `DELETE FROM `+table+` WHERE workspace_id = $1`, s.ws)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM task_usage WHERE task_id IN (SELECT id FROM agent_task_queue WHERE issue_id = ANY($1))`, issues)
		_, _ = s.pool.Exec(ctx, `DELETE FROM agent_task_queue WHERE issue_id = ANY($1)`, issues)
	})

	draft := `{"nodes":[{"id":"a","type":"agent"},{"id":"laco","type":"loop"},{"id":"corpo","type":"agent"},{"id":"chama","type":"subflow"},{"id":"agenda","type":"comment_children"}]}`
	s.seedRows(`INSERT INTO ext_flow (id, workspace_id, name, draft, created_by) VALUES ($1, $2, 'Custos', $3, $1)`, flow, s.ws, draft)
	s.seedRows(`INSERT INTO ext_flow (id, workspace_id, name, draft, created_by) VALUES ($1, $2, 'Chamado', '{}', $1)`, called, s.ws)
	s.seedRows(`INSERT INTO ext_flow_run (id, workspace_id, flow_id, status, trigger, current_node, input, created_by, graph)
		VALUES ($1, $2, $3, 'running', 'manual', 'a', '{}', $3, '{}')`, run, s.ws, flow)
	// Steps, then the runs they start: a loop item and a called flow.
	exec := func(sql string, args ...any) {
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	step := func(id, runID uuid.UUID, node string, issue any) {
		exec(`INSERT INTO ext_flow_node_run (id, workspace_id, run_id, node_id, status, issue_id) VALUES ($1, $2, $3, $4, 'running', $5)`, id, s.ws, runID, node, issue)
	}
	child := func(id, flowID, parentStep uuid.UUID) {
		s.seedRows(`INSERT INTO ext_flow_run (id, workspace_id, flow_id, status, trigger, current_node, input, created_by, graph, parent_run_id, parent_step_id, loop_index)
			VALUES ($1, $2, $3, 'running', 'loop', 'x', '{}', $3, '{}', $4, $5, 1)`, id, s.ws, flowID, run, parentStep)
	}
	// An issue with one task, which used two models.
	work := func(issue any, output int) {
		issues = append(issues, issue)
		task := uuid.New()
		s.seedRows(`INSERT INTO agent_task_queue (id, agent_id, runtime_id, issue_id, status) VALUES ($1, $1, $1, $2, 'completed')`, task, issue)
		s.seedRows(`INSERT INTO task_usage (task_id, provider, model, output_tokens) VALUES ($1, 'claude', 'grande', $2), ($1, 'claude', 'pequeno', 1)`, task, output)
	}

	own := s.child("passo", "todo", "")
	step(uuid.New(), run, "a", own)
	// Opened by the agent under the issue of the step.
	s.parent = own
	article := s.child("artigo", "todo", "")

	step(loopStep, run, "laco", nil)
	child(item, flow, loopStep)
	body := s.child("corpo", "todo", "")
	step(uuid.New(), item, "corpo", body)

	step(callStep, run, "chama", nil)
	child(sub, called, callStep)
	inCalled := s.child("chamado", "todo", "")
	step(uuid.New(), sub, "interno", inCalled)

	work(own, 100)
	work(article, 1000)
	work(body, 10)
	work(inCalled, 7)

	// Tasks a comment started on the article: the flow's comment counts on the
	// node that commented, a person's stays on the node that opened the issue.
	scheduleStep, writer := uuid.New(), uuid.New()
	step(scheduleStep, run, "agenda", nil)
	s.seedRows(`INSERT INTO agent (id, workspace_id, name, runtime_mode, owner_id) VALUES ($1, $2, 'redator', 'local', $1)`, writer, s.ws)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM comment WHERE workspace_id = $1`, s.ws)
		_, _ = s.pool.Exec(ctx, `DELETE FROM agent WHERE id = $1`, writer)
	})
	commented := func(content string, output int) {
		comment, task := uuid.New(), uuid.New()
		s.seedRows(`INSERT INTO comment (id, workspace_id, issue_id, author_type, author_id, content) VALUES ($1, $2, $3, 'member', $1, $4)`, comment, s.ws, article, content)
		s.seedRows(`INSERT INTO agent_task_queue (id, agent_id, runtime_id, issue_id, status, trigger_comment_id) VALUES ($1, $2, $2, $3, 'completed', $4)`, task, writer, article, comment)
		s.seedRows(`INSERT INTO task_usage (task_id, provider, model, output_tokens) VALUES ($1, 'claude', 'grande', $2)`, task, output)
	}
	commented("agende este artigo\n\n<!-- flow-step:"+scheduleStep.String()+" -->", 500)
	commented("ajuste o título", 3)

	res := s.request((&API{DB: s.pool}).flowCosts, http.MethodGet, "")
	if res.Code != http.StatusOK {
		t.Fatalf("costs: %d %s", res.Code, res.Body.String())
	}
	var out struct {
		Flows []struct {
			Name  string
			Nodes []struct{ ID, Type string }
			Runs  []struct{ ID string }
			Steps []struct {
				Node  string `json:"node_id"`
				Tasks int
				Usage []struct {
					Agent  string
					Model  string
					Output int `json:"output_tokens"`
				}
			}
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Flows) != 1 || out.Flows[0].Name != "Custos" || len(out.Flows[0].Nodes) != 5 || len(out.Flows[0].Runs) != 1 {
		t.Fatalf("flows: %s", res.Body.String())
	}
	got := map[string][2]int{}
	byWriter := map[string]int{}
	for _, st := range out.Flows[0].Steps {
		total := 0
		for _, u := range st.Usage {
			total += u.Output
			if u.Agent == "redator" {
				byWriter[st.Node] += u.Output
			}
		}
		got[st.Node] = [2]int{st.Tasks, total}
	}
	// Tasks and output tokens per node.
	want := map[string][2]int{"a": {3, 1105}, "corpo": {1, 11}, "chama": {1, 8}, "agenda": {1, 500}}
	if len(got) != len(want) {
		t.Fatalf("nodes: %v", got)
	}
	for node, w := range want {
		if got[node] != w {
			t.Fatalf("node %s: %v, want %v", node, got[node], w)
		}
	}

	if len(byWriter) != 2 || byWriter["agenda"] != 500 || byWriter["a"] != 3 {
		t.Fatalf("by agent: %v", byWriter)
	}

	// The report of the flow counts the same tasks.
	res = s.request((&API{DB: s.pool}).flowReport, http.MethodGet, "")
	var report struct {
		Flows []struct {
			Name  string
			Usage []struct {
				Output int `json:"output_tokens"`
			}
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &report); err != nil {
		t.Fatalf("report: %d %s", res.Code, res.Body.String())
	}
	total := 0
	for _, f := range report.Flows {
		if f.Name == "Custos" {
			for _, u := range f.Usage {
				total += u.Output
			}
		}
	}
	if total != 1624 {
		t.Fatalf("report total %d: %s", total, res.Body.String())
	}
}
