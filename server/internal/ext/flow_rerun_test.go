// Tests for stopping a node and running it again, against a real Postgres
// (skipped without DATABASE_URL).
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func rerunHarness(h *flowHarness) *testRunHarness {
	api := &API{DB: h.pool}
	router := chi.NewRouter()
	router.Post("/flow-runs/{id}/retry", api.retryFlowRun)
	router.Post("/flow-runs/{id}/stop", api.stopFlowNode)
	return &testRunHarness{flowHarness: h, router: router}
}

// publish makes graph the published version of the harness flow.
func publish(t *testing.T, h *flowHarness, graph FlowGraph) {
	t.Helper()
	raw, _ := json.Marshal(graph)
	version := uuid.New()
	var flow pgtype.UUID
	if err := h.pool.QueryRow(context.Background(), `SELECT flow_id FROM ext_flow_run WHERE id = $1`, h.run).Scan(&flow); err != nil {
		t.Fatal(err)
	}
	h.seedRows(`INSERT INTO ext_flow_version (id, workspace_id, flow_id, version, graph, created_by)
		SELECT $1, $2, $3, max(version) + 1, $4, $5 FROM ext_flow_version WHERE flow_id = $3`, version, h.ws, flow, raw, uuid.New())
	h.seedRows(`INSERT INTO ext_service (flow_id, workspace_id, version_id, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (flow_id) DO UPDATE SET version_id = EXCLUDED.version_id`, flow, h.ws, version, uuid.New())
}

func settle(t *testing.T, h *parallelHarness) {
	t.Helper()
	if err := h.engine().stopCancelledRun(context.Background(), h.run); err != nil {
		t.Fatal(err)
	}
}

func chainGraph(a, b, promptB string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "a", Type: NodeAgent, AgentID: a, Prompt: "A"},
			{ID: "b", Type: NodeAgent, AgentID: b, Prompt: promptB},
			{ID: "fim", Type: NodeOutput, Prompt: "ok"},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "a"}, {Source: "a", Target: "b"}, {Source: "b", Target: "fim"}},
	}
}

func TestStopNodeThenRunItAgainWithTheFixedFlow(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	h := newParallelHarness(t, chainGraph(a, b, "endereço errado"))
	h.outcomes[a] = done("1")
	h.advance(4)
	api := rerunHarness(h.flowHarness)

	if code := api.action("stop", map[string]any{"node_id": "a"}); code != http.StatusConflict {
		t.Fatalf("a finished node cannot be stopped, got %d", code)
	}
	if code := api.action("stop", map[string]any{"node_id": "b"}); code != http.StatusNoContent {
		t.Fatalf("stop: %d", code)
	}
	if got := h.output("error"); got != "parado por você no nó b" {
		t.Fatalf("got %q", got)
	}
	var silenced bool
	if err := h.pool.QueryRow(context.Background(), `SELECT notify_done AND notify_for = completed_at FROM ext_flow_run WHERE id = $1`, h.run).Scan(&silenced); err != nil || !silenced {
		t.Fatalf("stopping must not send a failure e-mail: %v %v", silenced, err)
	}
	if code := api.action("retry", map[string]any{"node_id": "b"}); code != http.StatusConflict {
		t.Fatalf("retry must wait for the step to be settled, got %d", code)
	}
	settle(t, h)
	var reason string
	if err := h.pool.QueryRow(context.Background(), `SELECT error FROM ext_flow_node_run WHERE run_id = $1 AND node_id = 'b'`, h.run).Scan(&reason); err != nil || reason != stoppedByUser {
		t.Fatalf("got %q %v", reason, err)
	}

	publish(t, h.flowHarness, chainGraph(a, b, "endereço certo"))
	if code := api.action("retry", map[string]any{"node_id": "b"}); code != http.StatusNoContent {
		t.Fatalf("retry: %d", code)
	}
	h.outcomes[b] = done("2")
	h.advance(4)
	if status, _, _ := h.state(); status != "completed" || len(h.created) != 3 {
		t.Fatalf("got %s with %d issues", status, len(h.created))
	}
	if got := h.created[2].Description; !strings.HasPrefix(got, "endereço certo") {
		t.Fatalf("the fixed version must be used, got %q", got)
	}
}

func TestRunCompletedNodeAgain(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	h := newParallelHarness(t, chainGraph(a, b, "B"))
	h.outcomes[a], h.outcomes[b] = done("1"), done("2")
	h.advance(6)
	if status, _, _ := h.state(); status != "completed" {
		t.Fatalf("got %s", status)
	}
	api := rerunHarness(h.flowHarness)
	if code := api.action("retry", map[string]any{}); code != http.StatusConflict {
		t.Fatalf("a completed run needs a node, got %d", code)
	}

	renamed := chainGraph(a, b, "B")
	renamed.Nodes[1].ID, renamed.Edges[0].Target, renamed.Edges[1].Source = "z", "z", "z"
	publish(t, h.flowHarness, renamed)
	if code := api.action("retry", map[string]any{"node_id": "b"}); code != http.StatusConflict {
		t.Fatalf("a renamed node must be refused, got %d", code)
	}

	publish(t, h.flowHarness, chainGraph(a, b, "B2"))
	if code := api.action("retry", map[string]any{"node_id": "b"}); code != http.StatusNoContent {
		t.Fatalf("retry: %d", code)
	}
	h.advance(5)
	if status, _, _ := h.state(); status != "completed" || len(h.created) != 3 || !strings.HasPrefix(h.created[2].Description, "B2") {
		t.Fatalf("only b and what follows run again: %s, %d issues", status, len(h.created))
	}
}

func TestStopLoopThenRetryKeepsDoneItemsAndUsesTheFixedBody(t *testing.T) {
	agent := uuid.NewString()
	h := newLoopHarness(t, loopGraph(agent, ""), "x", "y")
	h.outcomes[agent] = done("1")
	for range 10 {
		if len(h.children()) == 2 {
			break
		}
		tickAll(h.parallelHarness, 1)
	}
	delete(h.outcomes, agent) // the second item hangs
	tickAll(h.parallelHarness, 4)
	api := rerunHarness(h.flowHarness)
	if code := api.action("stop", map[string]any{"node_id": "cada"}); code != http.StatusNoContent {
		t.Fatalf("stop: %d", code)
	}
	e := h.engine()
	if err := e.stopChildRuns(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range append(h.children(), h.run) {
		if err := e.stopCancelledRun(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	before := len(h.created)
	fixed := loopGraph(agent, "")
	fixed.Nodes[2].Prompt = "novo {{item}}"
	publish(t, h.flowHarness, fixed)
	if code := api.action("retry", map[string]any{"node_id": "cada"}); code != http.StatusNoContent {
		t.Fatalf("retry: %d", code)
	}
	h.outcomes[agent] = done("2")
	tickAll(h.parallelHarness, 6)
	if status, _, _ := h.state(); status != "completed" || len(h.created) != before+1 {
		t.Fatalf("got %s %q with %d new issues", status, h.output("error"), len(h.created)-before)
	}
	if got := h.created[before].Description; !strings.HasPrefix(got, "novo y") {
		t.Fatalf("got %q", got)
	}
}
