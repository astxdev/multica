// Tests for step-by-step test runs: draft validation, and against a real
// Postgres the pause between nodes, resuming, re-running and cancelling.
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

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestValidateForTest(t *testing.T) {
	trigger := FlowNode{ID: "inicio", Type: NodeTrigger}
	agent := FlowNode{ID: "a", Type: NodeAgent, AgentID: "x", Prompt: "faça"}
	tests := []struct {
		name  string
		graph FlowGraph
		want  string
	}{
		{"unfinished flow is fine", FlowGraph{Nodes: []FlowNode{trigger, agent}, Edges: []FlowEdge{{Source: "inicio", Target: "a"}}}, ""},
		{"loose unconfigured node is ignored", FlowGraph{Nodes: []FlowNode{trigger, {ID: "solto", Type: NodeCondition}}}, ""},
		{"reachable agent needs an agent", FlowGraph{Nodes: []FlowNode{trigger, {ID: "a", Type: NodeAgent}}, Edges: []FlowEdge{{Source: "inicio", Target: "a"}}}, "escolha o agente"},
		{"reachable agent needs a prompt", FlowGraph{Nodes: []FlowNode{trigger, {ID: "a", Type: NodeAgent, AgentID: "x"}}, Edges: []FlowEdge{{Source: "inicio", Target: "a"}}}, "escreva a instrução"},
		{"cycle", FlowGraph{Nodes: []FlowNode{trigger, agent}, Edges: []FlowEdge{{Source: "inicio", Target: "a"}, {Source: "a", Target: "inicio"}}}, "ciclo"},
		{"parallel branches", FlowGraph{Nodes: []FlowNode{trigger, agent}, Edges: []FlowEdge{{Source: "inicio", Target: "a"}, {Source: "inicio", Target: "a"}}}, "duas conexões"},
		{"no trigger", FlowGraph{Nodes: []FlowNode{agent}}, "exatamente um gatilho"},
		{"dangling edge", FlowGraph{Nodes: []FlowNode{trigger}, Edges: []FlowEdge{{Source: "inicio", Target: "sumiu"}}}, "não existe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.graph.validateForTest()
			if tt.want == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

// testRunGraph has two steps that need no agent, so a whole run can be driven
// by the engine alone: a condition and an output.
func testRunGraph(output string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "checa", Type: NodeCondition, Field: "entrada.texto", Operator: "exists"},
			{ID: "fim", Type: NodeOutput, Prompt: output},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "checa"},
			{Source: "checa", Target: "fim", Handle: "true"},
		},
	}
}

type testRunHarness struct {
	*flowHarness
	router chi.Router
}

func newTestRunHarness(t *testing.T, graph FlowGraph) *testRunHarness {
	t.Helper()
	h := &testRunHarness{flowHarness: newFlowHarness(t), router: chi.NewRouter()}
	api := &API{DB: h.pool}
	h.router.Post("/flows/{id}/test-runs", api.startTestRun)
	h.router.Post("/flow-runs/{id}/step", api.stepTestRun)
	h.router.Post("/flow-runs/{id}/rerun", api.rerunTestNode)
	h.router.Post("/flow-runs/{id}/cancel", api.cancelFlowRun)

	var flow string
	if err := h.pool.QueryRow(context.Background(), `SELECT flow_id::text FROM ext_flow_run WHERE id = $1`, h.run).Scan(&flow); err != nil {
		t.Fatal(err)
	}
	// The base harness seeds a published run; these tests drive their own.
	if _, err := h.pool.Exec(context.Background(), `DELETE FROM ext_flow_run WHERE id = $1`, h.run); err != nil {
		t.Fatal(err)
	}
	code, body := h.post("/flows/"+flow+"/test-runs", map[string]any{"input": map[string]any{"texto": "abc"}, "graph": graph})
	if code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, body)
	}
	var created struct{ ID string }
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	id, err := util.ParseUUID(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.run = id
	return h
}

func (h *testRunHarness) post(path string, body any) (int, string) {
	h.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		h.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req = req.WithContext(middleware.SetMemberContext(req.Context(), util.UUIDToString(h.ws), db.Member{}))
	req.Header.Set("X-User-ID", uuid.NewString())
	rec := httptest.NewRecorder()
	h.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (h *testRunHarness) action(name string, body any) int {
	h.t.Helper()
	code, _ := h.post("/flow-runs/"+util.UUIDToString(h.run)+"/"+name, body)
	return code
}

func (h *testRunHarness) advance() {
	h.t.Helper()
	if err := h.engine().Advance(context.Background(), h.run); err != nil {
		h.t.Fatal(err)
	}
}

func (h *testRunHarness) expect(status, current string, ran ...string) {
	h.t.Helper()
	var gotStatus, gotCurrent string
	var gotRan []string
	if err := h.pool.QueryRow(context.Background(), `
		SELECT r.status, r.current_node,
		  ARRAY(SELECT node_id FROM ext_flow_node_run WHERE run_id = r.id ORDER BY started_at)
		FROM ext_flow_run r WHERE r.id = $1`, h.run).Scan(&gotStatus, &gotCurrent, &gotRan); err != nil {
		h.t.Fatal(err)
	}
	if gotStatus != status || (current != "" && gotCurrent != current) || strings.Join(gotRan, ",") != strings.Join(ran, ",") {
		h.t.Fatalf("want %s at %q after %v, got %s at %q after %v", status, current, ran, gotStatus, gotCurrent, gotRan)
	}
}

func TestFlowTestRunPausesAfterEachNode(t *testing.T) {
	graph := testRunGraph("primeira")
	h := newTestRunHarness(t, graph)

	h.advance()
	h.expect("paused", "checa", "inicio")
	h.advance() // the engine leaves a paused run alone
	h.expect("paused", "checa", "inicio")

	if code := h.action("step", map[string]any{"graph": graph}); code != http.StatusNoContent {
		t.Fatalf("step: %d", code)
	}
	if code := h.action("step", map[string]any{"graph": graph}); code != http.StatusConflict {
		t.Fatalf("a second click while running must conflict, got %d", code)
	}
	h.advance()
	h.expect("paused", "fim", "inicio", "checa")

	if code := h.action("step", map[string]any{"graph": graph}); code != http.StatusNoContent {
		t.Fatalf("last step: %d", code)
	}
	h.advance()
	h.expect("completed", "", "inicio", "checa", "fim")
}

func TestFlowTestRunUntilEnd(t *testing.T) {
	graph := testRunGraph("fim")
	h := newTestRunHarness(t, graph)
	h.advance()
	if code := h.action("step", map[string]any{"graph": graph, "until_end": true}); code != http.StatusNoContent {
		t.Fatalf("step: %d", code)
	}
	h.advance()
	h.expect("running", "fim", "inicio", "checa")
	h.advance()
	h.expect("completed", "", "inicio", "checa", "fim")
}

func TestFlowTestRunEndsAtAnUnconnectedNode(t *testing.T) {
	graph := testRunGraph("")
	graph.Edges = graph.Edges[:1]
	h := newTestRunHarness(t, graph)
	h.advance()
	if code := h.action("step", map[string]any{"graph": graph}); code != http.StatusNoContent {
		t.Fatalf("step: %d", code)
	}
	h.advance()
	h.expect("completed", "", "inicio", "checa")
}

func TestFlowTestRunRerunUsesTheEditedNode(t *testing.T) {
	graph := testRunGraph("antes")
	h := newTestRunHarness(t, graph)
	h.advance()
	h.action("step", map[string]any{"graph": graph, "until_end": true})
	h.advance()
	h.advance()
	h.expect("completed", "", "inicio", "checa", "fim")

	edited := testRunGraph("depois")
	if code := h.action("rerun", map[string]any{"graph": edited, "node_id": "checa"}); code != http.StatusNoContent {
		t.Fatalf("rerun: %d", code)
	}
	// checa and everything after it are gone; the trigger's result is kept.
	h.expect("running", "checa", "inicio")
	h.advance()
	h.expect("paused", "fim", "inicio", "checa")
	h.action("step", map[string]any{"graph": edited})
	h.advance()
	var output string
	if err := h.pool.QueryRow(context.Background(), `SELECT output->>'texto' FROM ext_flow_run WHERE id = $1`, h.run).Scan(&output); err != nil || output != "depois" {
		t.Fatalf("want the edited output, got %q, %v", output, err)
	}
}

func TestFlowTestRunRejectsRerunOfANodeThatDidNotRun(t *testing.T) {
	graph := testRunGraph("x")
	h := newTestRunHarness(t, graph)
	h.advance()
	if code := h.action("rerun", map[string]any{"graph": graph, "node_id": "fim"}); code != http.StatusConflict {
		t.Fatalf("got %d", code)
	}
	h.expect("paused", "checa", "inicio")
}

func TestFlowTestRunRejectsAgentsFromOutsideTheWorkspace(t *testing.T) {
	graph := testRunGraph("x")
	h := newTestRunHarness(t, graph)
	h.advance()
	graph.Nodes = append(graph.Nodes, FlowNode{ID: "intruso", Type: NodeAgent, AgentID: uuid.NewString(), Prompt: "oi"})
	if code := h.action("step", map[string]any{"graph": graph}); code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d", code)
	}
	h.expect("paused", "checa", "inicio")
}

func TestFlowTestRunCanBeCancelledWhilePaused(t *testing.T) {
	h := newTestRunHarness(t, testRunGraph("x"))
	h.advance()
	if code := h.action("cancel", map[string]any{}); code != http.StatusNoContent {
		t.Fatalf("cancel: %d", code)
	}
	h.expect("cancelled", "checa", "inicio")
}
