// Tests for parallel branches and joins (RF-31): graph validation, and against
// a real Postgres the executor and the run API.
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

// parallelGraph runs two agents at once and joins them.
func parallelGraph(a, b string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "a", Type: NodeAgent, AgentID: a, Prompt: "A"},
			{ID: "b", Type: NodeAgent, AgentID: b, Prompt: "B"},
			{ID: "juncao", Type: NodeJoin},
			{ID: "fim", Type: NodeOutput, Prompt: "{{nos.juncao.saida.a.v}}-{{nos.juncao.saida.b.v}}"},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "a"}, {Source: "inicio", Target: "b"},
			{Source: "a", Target: "juncao"}, {Source: "b", Target: "juncao"},
			{Source: "juncao", Target: "fim"},
		},
	}
}

func TestParallelGraphValidate(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	if err := parallelGraph(a, b).Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		mutate func(*FlowGraph)
		want   string
	}{
		"repeated edge":                 {func(g *FlowGraph) { g.Edges = append(g.Edges, g.Edges[0]) }, "repetida"},
		"reference to a sibling branch": {func(g *FlowGraph) { g.Nodes[2].Prompt = "{{nos.a.saida}}" }, "não vem antes"},
		"reference to an unknown node":  {func(g *FlowGraph) { g.Nodes[2].Prompt = "{{nos.nada.saida}}" }, "não existe"},
	}
	for name, c := range cases {
		g := parallelGraph(a, b)
		c.mutate(&g)
		if err := g.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error containing %q, got %v", name, c.want, err)
		}
	}
}

// parallelHarness drives a run whose agents answer independently.
type parallelHarness struct {
	*flowHarness
	outcomes map[string]TaskOutcome // by agent id; absent means still running
	agents   map[pgtype.UUID]string // issue -> agent id
}

func newParallelHarness(t *testing.T, graph FlowGraph) *parallelHarness {
	t.Helper()
	h := &parallelHarness{flowHarness: newFlowHarness(t), outcomes: map[string]TaskOutcome{}, agents: map[pgtype.UUID]string{}}
	raw, _ := json.Marshal(graph)
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_version SET graph = $2 WHERE workspace_id = $1`, h.ws, raw); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *parallelHarness) advance(n int) {
	h.t.Helper()
	for range n {
		e := h.engine()
		e.CreateIssue = func(_ context.Context, in AgentIssue) (pgtype.UUID, error) {
			h.created = append(h.created, in)
			id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
			h.agents[id] = util.UUIDToString(in.AgentID)
			return id, nil
		}
		e.TaskOutcome = func(_ context.Context, issue, _ pgtype.UUID) (TaskOutcome, error) {
			if o, ok := h.outcomes[h.agents[issue]]; ok {
				return o, nil
			}
			return TaskOutcome{Status: "running"}, nil
		}
		if err := e.Advance(context.Background(), h.run); err != nil {
			h.t.Fatal(err)
		}
	}
}

// state returns the run status, its sorted active nodes and each step's status.
func (h *parallelHarness) state() (string, []string, map[string]string) {
	h.t.Helper()
	ctx := context.Background()
	var status string
	var active []string
	if err := h.pool.QueryRow(ctx, `SELECT status, active_nodes FROM ext_flow_run WHERE id = $1`, h.run).Scan(&status, &active); err != nil {
		h.t.Fatal(err)
	}
	slices.Sort(active)
	rows, err := h.pool.Query(ctx, `SELECT node_id, status FROM ext_flow_node_run WHERE run_id = $1`, h.run)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	steps := map[string]string{}
	for rows.Next() {
		var id, s string
		if err := rows.Scan(&id, &s); err != nil {
			h.t.Fatal(err)
		}
		steps[id] = s
	}
	return status, active, steps
}

func (h *parallelHarness) output(column string) string {
	h.t.Helper()
	var out string
	if err := h.pool.QueryRow(context.Background(), `SELECT COALESCE(`+column+`, '') FROM ext_flow_run WHERE id = $1`, h.run).Scan(&out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

func done(v string) TaskOutcome { return TaskOutcome{Status: "completed", Output: `{"v":"` + v + `"}`} }

func TestFlowRunsBranchesTogetherAndJoinsThem(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	h := newParallelHarness(t, parallelGraph(a, b))
	h.advance(2)
	if status, active, _ := h.state(); status != "running" || !slices.Equal(active, []string{"a", "b"}) || len(h.created) != 2 {
		t.Fatalf("both branches must be running: %s %v, %d issues", status, active, len(h.created))
	}
	h.outcomes[a] = done("1")
	h.advance(3)
	if _, active, steps := h.state(); !slices.Equal(active, []string{"b"}) || steps["juncao"] != "" {
		t.Fatalf("the join must wait for b: %v %v", active, steps)
	}
	h.outcomes[b] = done("2")
	h.advance(4)
	if status, _, _ := h.state(); status != "completed" {
		t.Fatalf("expected completion, got %s", status)
	}
	if got := h.output("output->>'texto'"); got != "1-2" || len(h.created) != 2 {
		t.Fatalf("output %q, %d issues", got, len(h.created))
	}
}

func TestFlowSkipsTheBranchNotTakenAndStillJoins(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "checa", Type: NodeCondition, Field: "entrada.texto", Operator: "equals", Value: "abc"},
			{ID: "sim", Type: NodeOutput, Prompt: "s"},
			{ID: "nao", Type: NodeCondition, Field: "entrada.texto", Operator: "exists"},
			{ID: "depois", Type: NodeOutput, Prompt: "n"},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "checa"},
			{Source: "checa", Target: "sim", Handle: "true"}, {Source: "checa", Target: "nao", Handle: "false"},
			{Source: "nao", Target: "depois", Handle: "true"}, {Source: "nao", Target: "depois", Handle: "false"},
		},
	}
	h := newParallelHarness(t, graph)
	h.advance(3)
	status, _, steps := h.state()
	if status != "completed" || steps["sim"] != "completed" || steps["nao"] != "skipped" || steps["depois"] != "skipped" {
		t.Fatalf("got %s %v", status, steps)
	}
	if got := h.output("output->>'texto'"); got != "s" {
		t.Fatalf("a single reached output is the result, got %q", got)
	}
}

func TestFlowSeveralOutputsAreKeyedByNode(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "x", Type: NodeOutput, Prompt: "um"},
			{ID: "y", Type: NodeOutput, Prompt: "dois"},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "x"}, {Source: "inicio", Target: "y"}},
	}
	h := newParallelHarness(t, graph)
	h.advance(2)
	if got := h.output("(output->'x'->>'texto') || (output->'y'->>'texto')"); got != "umdois" {
		t.Fatalf("got %q", got)
	}
}

func TestFlowFailedBranchStopsTheOthersAndRetryKeepsWhatFinished(t *testing.T) {
	a, b, c := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := parallelGraph(a, b)
	graph.Nodes = append(graph.Nodes, FlowNode{ID: "c", Type: NodeAgent, AgentID: c, Prompt: "C"})
	graph.Edges = append(graph.Edges, FlowEdge{Source: "inicio", Target: "c"}, FlowEdge{Source: "c", Target: "juncao"})
	h := newParallelHarness(t, graph)
	h.advance(2)
	h.outcomes[a] = done("1")
	h.outcomes[b] = TaskOutcome{Status: "failed", Error: "boom"}
	h.advance(1)
	status, _, steps := h.state()
	if status != "failed" || steps["a"] != "completed" || steps["b"] != "failed" || steps["c"] != "running" {
		t.Fatalf("got %s %v", status, steps)
	}
	if got := h.output("current_node"); got != "b" {
		t.Fatalf("the run must point at the failed node, got %q", got)
	}

	api := &API{DB: h.pool}
	router := chi.NewRouter()
	router.Post("/flow-runs/{id}/retry", api.retryFlowRun)
	tr := &testRunHarness{flowHarness: h.flowHarness, router: router}
	if code := tr.action("retry", map[string]any{}); code != http.StatusConflict {
		t.Fatalf("retry must wait for the other branches to be stopped, got %d", code)
	}
	e := h.engine()
	e.CancelTask = func(context.Context, pgtype.UUID) error { return nil }
	if err := e.stopCancelledRun(context.Background(), h.run); err != nil {
		t.Fatal(err)
	}
	if _, _, steps := h.state(); steps["c"] != "cancelled" {
		t.Fatalf("the other branch must be cancelled: %v", steps)
	}
	if code := tr.action("retry", map[string]any{}); code != http.StatusNoContent {
		t.Fatalf("retry: %d", code)
	}
	if _, _, steps := h.state(); steps["a"] != "completed" || steps["b"] != "" || steps["c"] != "" {
		t.Fatalf("retry keeps finished steps only: %v", steps)
	}
}

func TestFlowSeveralApprovalsAreDecidedOneByOne(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "x", Type: NodeApproval, Prompt: "x?"},
			{ID: "y", Type: NodeApproval, Prompt: "y?"},
			{ID: "juncao", Type: NodeJoin},
			{ID: "fim", Type: NodeOutput},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "x"}, {Source: "inicio", Target: "y"},
			{Source: "x", Target: "juncao"}, {Source: "y", Target: "juncao"}, {Source: "juncao", Target: "fim"},
		},
	}
	h := newParallelHarness(t, graph)
	h.advance(2)
	if status, active, _ := h.state(); status != "waiting_approval" || !slices.Equal(active, []string{"x", "y"}) {
		t.Fatalf("got %s %v", status, active)
	}
	api := &API{DB: h.pool}
	router := chi.NewRouter()
	router.Post("/flow-runs/{id}/decision", api.decideFlowRun)
	tr := &testRunHarness{flowHarness: h.flowHarness, router: router}
	if code := tr.action("decision", map[string]any{"approve": true}); code != http.StatusConflict {
		t.Fatalf("with two approvals pending the node must be named, got %d", code)
	}
	if code := tr.action("decision", map[string]any{"approve": true, "node_id": "x"}); code != http.StatusNoContent {
		t.Fatalf("approve x: %d", code)
	}
	h.advance(2)
	if status, active, _ := h.state(); status != "waiting_approval" || !slices.Equal(active, []string{"y"}) {
		t.Fatalf("y is still pending: %s %v", status, active)
	}
	// A client that predates node_id still works while only one is pending.
	if code := tr.action("decision", map[string]any{"approve": true}); code != http.StatusNoContent {
		t.Fatalf("approve y: %d", code)
	}
	h.advance(3)
	if status, _, _ := h.state(); status != "completed" {
		t.Fatalf("got %s", status)
	}
}

func TestFlowTestRunStepRunsEveryReadyNode(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "x", Type: NodeCondition, Field: "entrada.texto", Operator: "exists"},
			{ID: "y", Type: NodeCondition, Field: "entrada.texto", Operator: "exists"},
			{ID: "depois", Type: NodeOutput},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "x"}, {Source: "inicio", Target: "y"}, {Source: "x", Target: "depois", Handle: "true"}},
	}
	h := newTestRunHarness(t, graph)
	h.advance()
	if code := h.action("step", map[string]any{"graph": graph}); code != http.StatusNoContent {
		t.Fatalf("step: %d", code)
	}
	h.advance()
	h.expect("paused", "depois", "inicio", "x", "y")
	if code := h.action("rerun", map[string]any{"graph": graph, "node_id": "x"}); code != http.StatusNoContent {
		t.Fatalf("rerun: %d", code)
	}
	// Only x and what comes after it are discarded; the sibling y stays.
	h.expect("running", "x", "inicio", "y")
}
