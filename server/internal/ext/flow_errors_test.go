// Tests for retries, the error output and sub-flows.
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func errorGraph(agent, retries string, catch bool) FlowGraph {
	g := FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "faz", Type: NodeAgent, AgentID: agent, Prompt: "A", Retries: retries},
			{ID: "fim", Type: NodeOutput, Prompt: "ok"},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "faz"}, {Source: "faz", Target: "fim"}},
	}
	if catch {
		g.Nodes = append(g.Nodes, FlowNode{ID: "avisa", Type: NodeOutput, Prompt: "deu errado: {{nos.faz.saida.erro}}"})
		g.Edges = append(g.Edges, FlowEdge{Source: "faz", Target: "avisa", Handle: "error"})
	}
	return g
}

func TestErrorHandlingValidate(t *testing.T) {
	agent := uuid.NewString()
	if err := errorGraph(agent, "2", true).Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*FlowGraph){
		"too many retries": func(g *FlowGraph) { g.Nodes[1].Retries = "4" },
		"error on a trigger": func(g *FlowGraph) {
			g.Edges = append(g.Edges, FlowEdge{Source: "inicio", Target: "avisa", Handle: "error"})
		},
		"only the error path": func(g *FlowGraph) {
			g.Edges = append(g.Edges[:1], g.Edges[2])
			g.Nodes = append(g.Nodes[:2], g.Nodes[3])
		},
		"bad subflow": func(g *FlowGraph) { g.Nodes[1] = FlowNode{ID: "faz", Type: NodeSubflow, Field: "x"} },
	} {
		g := errorGraph(agent, "", true)
		mutate(&g)
		if g.Validate() == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestFailedNodeTakesItsErrorOutput(t *testing.T) {
	for _, fails := range []bool{true, false} {
		agent := uuid.NewString()
		h := newParallelHarness(t, errorGraph(agent, "", true))
		h.outcomes[agent] = done("1")
		if fails {
			h.outcomes[agent] = TaskOutcome{Status: "failed", Error: "boom"}
		}
		h.advance(6)
		status, _, steps := h.state()
		want, taken, skipped := "ok", "fim", "avisa"
		if fails {
			want, taken, skipped = "deu errado: boom", "avisa", "fim"
		}
		if status != "completed" || steps[taken] != "completed" || steps[skipped] != "skipped" {
			t.Fatalf("fails=%v: %s %v %q", fails, status, steps, h.output("error"))
		}
		if got := h.output("output->>'texto'"); got != want {
			t.Fatalf("fails=%v: %q", fails, got)
		}
	}
}

func TestFailedNodeIsRetriedWithANewTask(t *testing.T) {
	agent := uuid.NewString()
	h := newParallelHarness(t, errorGraph(agent, "2", false))
	h.outcomes[agent] = TaskOutcome{Status: "failed", Error: "boom"}
	h.advance(10)
	if status, _, _ := h.state(); status != "failed" || len(h.created) != 3 {
		t.Fatalf("got %s with %d issues", status, len(h.created))
	}
}

// seedSubflow publishes a second flow in the workspace of the harness.
func seedSubflow(t *testing.T, h *flowHarness, graph FlowGraph) string {
	t.Helper()
	flow, version, user := uuid.New(), uuid.New(), uuid.New()
	raw, _ := json.Marshal(graph)
	h.seedRows(`INSERT INTO ext_flow (id, workspace_id, name, draft, created_by) VALUES ($1, $2, 'sub', '{}', $3)`, flow, h.ws, user)
	h.seedRows(`INSERT INTO ext_flow_version (id, workspace_id, flow_id, version, graph, created_by) VALUES ($1, $2, $3, 1, $4, $5)`, version, h.ws, flow, raw, user)
	h.seedRows(`INSERT INTO ext_service (flow_id, workspace_id, version_id, updated_by) VALUES ($1, $2, $3, $4)`, flow, h.ws, version, user)
	return flow.String()
}

func callerGraph(flow string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "sub", Type: NodeSubflow, Field: flow, Prompt: `{"nome": "{{entrada.texto}}"}`},
			{ID: "fim", Type: NodeOutput, Prompt: "{{nos.sub.saida.texto}}!"},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "sub"}, {Source: "sub", Target: "fim"}},
	}
}

// tickAll advances the harness run and every descendant, n times.
func tickAll(h *parallelHarness, n int) {
	h.t.Helper()
	for range n {
		rows, err := h.pool.Query(context.Background(), `SELECT id FROM ext_flow_run WHERE workspace_id = $1 ORDER BY created_at`, h.ws)
		if err != nil {
			h.t.Fatal(err)
		}
		var ids []pgtype.UUID
		for rows.Next() {
			var id pgtype.UUID
			if err := rows.Scan(&id); err != nil {
				h.t.Fatal(err)
			}
			ids = append(ids, id)
		}
		root := h.run
		for _, id := range ids {
			h.run = id
			h.advance(1)
		}
		h.run = root
	}
}

func TestSubflowRunsThePublishedFlow(t *testing.T) {
	h := newParallelHarness(t, callerGraph(uuid.NewString()))
	sub := seedSubflow(t, h.flowHarness, FlowGraph{
		Nodes: []FlowNode{{ID: "inicio", Type: NodeTrigger}, {ID: "fim", Type: NodeOutput, Prompt: "oi {{entrada.nome}}"}},
		Edges: []FlowEdge{{Source: "inicio", Target: "fim"}},
	})
	raw, _ := json.Marshal(callerGraph(sub))
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_version SET graph = $2 WHERE id = (SELECT version_id FROM ext_flow_run WHERE id = $1)`, h.run, raw); err != nil {
		t.Fatal(err)
	}
	tickAll(h, 8)
	if status, _, _ := h.state(); status != "completed" || h.output("output->>'texto'") != "oi abc!" {
		t.Fatalf("got %s %q %s", status, h.output("error"), h.output("output::text"))
	}
}

func TestSubflowThatCallsItselfStops(t *testing.T) {
	h := newParallelHarness(t, callerGraph(uuid.NewString()))
	self := seedSubflow(t, h.flowHarness, FlowGraph{})
	graph := callerGraph(self)
	graph.Nodes[1].Prompt = "" // pass the input on unchanged
	raw, _ := json.Marshal(graph)
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_version SET graph = $2 WHERE workspace_id = $1`, h.ws, raw); err != nil {
		t.Fatal(err)
	}
	tickAll(h, 20)
	var runs int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM ext_flow_run WHERE workspace_id = $1`, h.ws).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := h.state(); status != "failed" || runs > 5 || !strings.Contains(h.output("error"), "fluxos dentro de fluxos") {
		t.Fatalf("got %s, %d runs, %q", status, runs, h.output("error"))
	}
}

// Retrying a run that failed two sub-flows down reopens that path only: what
// had finished down there is not done again.
func TestRetryKeepsFinishedWorkInNestedSubflows(t *testing.T) {
	first, second := uuid.NewString(), uuid.NewString()
	h := newParallelHarness(t, callerGraph(uuid.NewString()))
	inner := seedSubflow(t, h.flowHarness, FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "um", Type: NodeAgent, AgentID: first, Prompt: "A"},
			{ID: "dois", Type: NodeAgent, AgentID: second, Prompt: "B"},
			{ID: "fim", Type: NodeOutput, Prompt: "ok"},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "um"}, {Source: "um", Target: "dois"}, {Source: "dois", Target: "fim"}},
	})
	middle := seedSubflow(t, h.flowHarness, callerGraph(inner))
	raw, _ := json.Marshal(callerGraph(middle))
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_version SET graph = $2 WHERE id = (SELECT version_id FROM ext_flow_run WHERE id = $1)`, h.run, raw); err != nil {
		t.Fatal(err)
	}
	// The middle flow passes its input on under the same name.
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_version SET graph = jsonb_set(graph, '{nodes,1,prompt}', '""') WHERE flow_id = $1`, middle); err != nil {
		t.Fatal(err)
	}
	h.outcomes[first] = done("1")
	h.outcomes[second] = TaskOutcome{Status: "failed", Error: "boom"}
	tickAll(h, 12)
	if status, _, _ := h.state(); status != "failed" || !strings.Contains(h.output("error"), "boom") {
		t.Fatalf("got %s %q", status, h.output("error"))
	}
	router := chi.NewRouter()
	api := &API{DB: h.pool}
	router.Post("/flow-runs/{id}/retry", api.retryFlowRun)
	router.Delete("/flows/{id}", api.deleteFlow)
	tr := &testRunHarness{flowHarness: h.flowHarness, router: router}
	if code := tr.action("retry", map[string]any{}); code != http.StatusNoContent {
		t.Fatalf("retry: %d", code)
	}
	h.outcomes[second] = done("2")
	tickAll(h, 12)
	if status, _, _ := h.state(); status != "completed" || len(h.created) != 3 {
		t.Fatalf("got %s %q with %d issues", status, h.output("error"), len(h.created))
	}

	// Deleting the flow that was started takes the runs it created with it.
	var flow string
	if err := h.pool.QueryRow(context.Background(), `SELECT flow_id::text FROM ext_flow_run WHERE id = $1`, h.run).Scan(&flow); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/flows/"+flow, nil)
	req = req.WithContext(middleware.SetMemberContext(req.Context(), util.UUIDToString(h.ws), db.Member{}))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	var left int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM ext_flow_run WHERE workspace_id = $1`, h.ws).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusNoContent || left != 0 {
		t.Fatalf("delete: %d, %d runs left", res.Code, left)
	}
}

// An approval two levels down has to reach the run a person is watching.
func TestNestedApprovalIsReportedOnTheStartedRun(t *testing.T) {
	h := newParallelHarness(t, callerGraph(uuid.NewString()))
	inner := seedSubflow(t, h.flowHarness, FlowGraph{
		Nodes: []FlowNode{{ID: "inicio", Type: NodeTrigger}, {ID: "ok", Type: NodeApproval, Prompt: "?"}, {ID: "fim", Type: NodeOutput, Prompt: "ok"}},
		Edges: []FlowEdge{{Source: "inicio", Target: "ok"}, {Source: "ok", Target: "fim"}},
	})
	graph := callerGraph(inner)
	graph.Nodes[1].Prompt = ""
	middle := seedSubflow(t, h.flowHarness, graph)
	raw, _ := json.Marshal(callerGraph(middle))
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_version SET graph = $2 WHERE id = (SELECT version_id FROM ext_flow_run WHERE id = $1)`, h.run, raw); err != nil {
		t.Fatal(err)
	}
	tickAll(h, 8)
	router := chi.NewRouter()
	router.Get("/flow-runs/{id}", (&API{DB: h.pool}).getFlowRun)
	req := httptest.NewRequest(http.MethodGet, "/flow-runs/"+util.UUIDToString(h.run), nil)
	req = req.WithContext(middleware.SetMemberContext(req.Context(), util.UUIDToString(h.ws), db.Member{}))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if !strings.Contains(strings.ReplaceAll(res.Body.String(), " ", ""), `"node_id":"ok"}]`) {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
}

// A loop inside a sub-flow is two levels below the run a person started: whether
// that run is a test has to reach all the way down.
func TestNestedRunsOfATestAreStillATest(t *testing.T) {
	h := newParallelHarness(t, callerGraph(uuid.NewString()))
	ctx := context.Background()
	child, grandchild := uuid.New(), uuid.New()
	var flow, version pgtype.UUID
	if err := h.pool.QueryRow(ctx, `SELECT flow_id, version_id FROM ext_flow_run WHERE id = $1`, h.run).Scan(&flow, &version); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ id, parent any }{{child, h.run}, {grandchild, child}} {
		h.seedRows(`INSERT INTO ext_flow_run (id, workspace_id, flow_id, version_id, status, trigger, current_node, input, created_by, parent_run_id)
			VALUES ($1, $2, $3, $4, 'running', 'subflow', 'inicio', '{}', $5, $6)`, r.id, h.ws, flow, version, uuid.New(), r.parent)
	}
	for _, testRun := range []bool{false, true} {
		if testRun {
			if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_run SET graph = '{}' WHERE id = $1`, h.run); err != nil {
				t.Fatal(err)
			}
		}
		var got bool
		var depth int
		if err := h.pool.QueryRow(ctx, lineageSQL, grandchild).Scan(&depth, &got); err != nil {
			t.Fatal(err)
		}
		if got != testRun || depth != 2 {
			t.Fatalf("test=%v: got %v at depth %d", testRun, got, depth)
		}
	}
}
