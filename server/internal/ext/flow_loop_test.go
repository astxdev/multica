// Tests for the "for each item" loop: graph validation, and against a real
// Postgres the child runs it creates and how the parent collects them.
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func loopGraph(agent, mode string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "cada", Type: NodeLoop, Field: "entrada.itens", Operator: mode},
			{ID: "faz", Type: NodeAgent, AgentID: agent, Prompt: "{{indice}}: {{item}} ({{entrada.texto}})"},
			{ID: "fim", Type: NodeOutput, Prompt: "{{nos.cada.saida}}"},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "cada"},
			{Source: "cada", Target: "faz", Handle: "item"},
			{Source: "cada", Target: "fim", Handle: "done"},
		},
	}
}

func TestLoopGraphValidate(t *testing.T) {
	agent := uuid.NewString()
	if err := loopGraph(agent, "").Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		mutate func(*FlowGraph)
		want   string
	}{
		"no list":        {func(g *FlowGraph) { g.Nodes[1].Field = "" }, "lista"},
		"limit too high": {func(g *FlowGraph) { g.Nodes[1].Value = "101" }, "limite"},
		"no item branch": {func(g *FlowGraph) {
			g.Edges = []FlowEdge{g.Edges[0], g.Edges[2]}
			g.Nodes = []FlowNode{g.Nodes[0], g.Nodes[1], g.Nodes[3]}
		}, "item"},
		"body leaks outside":  {func(g *FlowGraph) { g.Edges = append(g.Edges, FlowEdge{Source: "faz", Target: "fim"}) }, "trecho repetido"},
		"outside reads body":  {func(g *FlowGraph) { g.Nodes[3].Prompt = "{{nos.faz.saida}}" }, "não vem antes"},
		"body reads the loop": {func(g *FlowGraph) { g.Nodes[2].Prompt = "{{nos.cada.saida}}" }, "{{item}}"},
		"loop inside a loop": {func(g *FlowGraph) {
			g.Nodes = append(g.Nodes, FlowNode{ID: "outro", Type: NodeLoop, Field: "item"}, FlowNode{ID: "x", Type: NodeApproval})
			g.Edges = append(g.Edges, FlowEdge{Source: "faz", Target: "outro"}, FlowEdge{Source: "outro", Target: "x", Handle: "item"}, FlowEdge{Source: "outro", Target: "x", Handle: "done"})
		}, "dentro"},
	}
	for name, c := range cases {
		g := loopGraph(agent, "")
		c.mutate(&g)
		if err := g.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error containing %q, got %v", name, c.want, err)
		}
	}
}

// loopHarness adds the input list and the child runs to the parallel harness.
type loopHarness struct{ *parallelHarness }

func newLoopHarness(t *testing.T, graph FlowGraph, items ...any) loopHarness {
	t.Helper()
	h := loopHarness{newParallelHarness(t, graph)}
	input, _ := json.Marshal(map[string]any{"texto": "abc", "itens": append([]any{}, items...)})
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_run SET input = $2 WHERE id = $1`, h.run, input); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h loopHarness) children() []pgtype.UUID {
	h.t.Helper()
	rows, err := h.pool.Query(context.Background(), `SELECT id FROM ext_flow_run WHERE parent_run_id = $1 ORDER BY loop_index`, h.run)
	if err != nil {
		h.t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	if err != nil {
		h.t.Fatal(err)
	}
	return ids
}

// tick advances the parent and every child, n times.
func (h loopHarness) tick(n int) {
	h.t.Helper()
	for range n {
		h.advance(1)
		parent := h.run
		for _, child := range h.children() {
			h.run = child
			h.advance(1)
		}
		h.run = parent
	}
}

func TestLoopRunsItemsOneAtATimeAndCollectsThem(t *testing.T) {
	agent := uuid.NewString()
	h := newLoopHarness(t, loopGraph(agent, ""), "um", "dois")
	h.tick(4)
	if len(h.children()) != 1 || len(h.created) != 1 {
		t.Fatalf("sequential: one item at a time, got %d children and %d issues", len(h.children()), len(h.created))
	}
	if got := h.created[0].Description; !strings.HasPrefix(got, "1: um (abc)") {
		t.Fatalf("prompt: %q", got)
	}
	h.outcomes[agent] = done("ok")
	h.tick(10)
	status, _, steps := h.state()
	if status != "completed" || steps["cada"] != "completed" || steps["faz"] != "" {
		t.Fatalf("got %s %v", status, steps)
	}
	if got := h.output("output::text"); got != `{"itens": [{"v": "ok"}, {"v": "ok"}], "total": 2}` {
		t.Fatalf("output: %s", got)
	}
	if len(h.created) != 2 || !strings.HasPrefix(h.created[1].Description, "2: dois (abc)") {
		t.Fatalf("issues: %d", len(h.created))
	}
}

func TestLoopCanRunItemsTogether(t *testing.T) {
	h := newLoopHarness(t, loopGraph(uuid.NewString(), "parallel"), "um", "dois", "três")
	h.tick(4)
	if len(h.children()) != 3 || len(h.created) != 3 {
		t.Fatalf("got %d children and %d issues", len(h.children()), len(h.created))
	}
}

func TestLoopReadsAListAnsweredAsText(t *testing.T) {
	graph := loopGraph(uuid.NewString(), "parallel")
	graph.Nodes[1].Field = "entrada.texto"
	h := newLoopHarness(t, graph)
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_run SET input = jsonb_build_object('texto', $2::text) WHERE id = $1`, h.run, "```json\n[1,2]\n```"); err != nil {
		t.Fatal(err)
	}
	h.tick(3)
	if len(h.children()) != 2 {
		t.Fatalf("got %d children", len(h.children()))
	}
}

func TestLoopLimitAndEmptyList(t *testing.T) {
	graph := loopGraph(uuid.NewString(), "")
	graph.Nodes[1].Value = "1"
	h := newLoopHarness(t, graph, "um", "dois")
	h.tick(3)
	if status, _, _ := h.state(); status != "failed" || !strings.Contains(h.output("error"), "limite") || len(h.children()) != 0 {
		t.Fatalf("got %s %q", status, h.output("error"))
	}

	empty := newLoopHarness(t, loopGraph(uuid.NewString(), ""))
	empty.tick(4)
	if status, _, _ := empty.state(); status != "completed" || len(empty.children()) != 0 {
		t.Fatalf("an empty list finishes at once, got %s", status)
	}
}

func TestLoopFailureStopsTheOthersAndRetryKeepsFinishedItems(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	graph := loopGraph(a, "parallel")
	// Two steps per item, so that one item can finish while another fails.
	graph.Nodes = append(graph.Nodes, FlowNode{ID: "depois", Type: NodeAgent, AgentID: b, Prompt: "{{nos.faz.saida.v}}"})
	graph.Edges = append(graph.Edges, FlowEdge{Source: "faz", Target: "depois"})
	h := newLoopHarness(t, graph, "um", "dois")
	h.tick(3)
	children := h.children()
	parent := h.run
	h.outcomes[a] = done("1")
	h.outcomes[b] = done("2")
	h.run = children[0]
	h.advance(5)
	h.outcomes[b] = TaskOutcome{Status: "failed", Error: "boom"}
	h.run = children[1]
	h.advance(5)
	h.run = parent
	h.advance(1)
	if status, _, _ := h.state(); status != "failed" || !strings.Contains(h.output("error"), "item 2") {
		t.Fatalf("got %s %q", status, h.output("error"))
	}

	api := &API{DB: h.pool}
	router := chi.NewRouter()
	router.Post("/flow-runs/{id}/retry", api.retryFlowRun)
	tr := &testRunHarness{flowHarness: h.flowHarness, router: router}
	if code := tr.action("retry", map[string]any{}); code != http.StatusNoContent {
		t.Fatalf("retry: %d", code)
	}
	issues := len(h.created)
	h.outcomes[b] = done("2")
	h.tick(10)
	if status, _, _ := h.state(); status != "completed" {
		t.Fatalf("got %s %q", status, h.output("error"))
	}
	if len(h.created) != issues+1 || len(h.children()) != 2 {
		t.Fatalf("only the failed step runs again: %d new issues", len(h.created)-issues)
	}
}

func TestLoopCancelReachesTheItems(t *testing.T) {
	h := newLoopHarness(t, loopGraph(uuid.NewString(), "parallel"), "um", "dois")
	h.tick(3)
	h.cancelRun()
	e := h.engine()
	e.CancelTask = func(context.Context, pgtype.UUID) error { return nil }
	for range 2 {
		if err := e.stopChildRuns(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var open int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM ext_flow_run WHERE parent_run_id = $1 AND status <> 'cancelled'`, h.run).Scan(&open); err != nil || open != 0 {
		t.Fatalf("%d items still open (%v)", open, err)
	}
}

func TestLoopItemsOfATestRunNeverPublish(t *testing.T) {
	for _, testRun := range []bool{true, false} {
		conn := pgtype.UUID{Bytes: uuid.New(), Valid: true}
		graph := loopGraph(uuid.NewString(), "")
		graph.Nodes = append(graph.Nodes, FlowNode{ID: "publica", Type: NodePublishSocial, Field: "faz", Value: uuid.UUID(conn.Bytes).String()})
		graph.Edges = append(graph.Edges, FlowEdge{Source: "faz", Target: "publica"})
		h := newLoopHarness(t, graph, "um")
		ctx := context.Background()
		t.Cleanup(func() {
			for _, table := range []string{"ext_social_connection", "ext_social_post", "issue"} {
				_, _ = h.pool.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", h.ws)
			}
		})
		h.seedRows(`INSERT INTO ext_social_connection (id, workspace_id, name, page_id, ig_user_id, token_enc, created_by) VALUES ($1, $2, 'C', 'PAGE', '', '\x00', $3)`, conn, h.ws, uuid.New())
		if testRun {
			raw, _ := json.Marshal(graph)
			if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_run SET graph = $2 WHERE id = $1`, h.run, raw); err != nil {
				t.Fatal(err)
			}
		}
		h.tick(3)
		var issue pgtype.UUID
		if err := h.pool.QueryRow(ctx, `SELECT issue_id FROM ext_flow_node_run WHERE run_id = $1 AND node_id = 'faz'`, h.children()[0]).Scan(&issue); err != nil {
			t.Fatal(err)
		}
		h.seedRows(`INSERT INTO issue (id, workspace_id, title, status, description, creator_type, creator_id, parent_issue_id, number) VALUES ($1, $2, 'post', 'done', $3, 'member', $4, $5, 1)`,
			uuid.New(), h.ws, postBlock(time.Now().Add(48*time.Hour), ""), uuid.New(), issue)
		h.outcomes[graph.Nodes[2].AgentID] = done("ok")
		h.tick(6)
		var queued int
		if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM ext_social_post WHERE workspace_id = $1`, h.ws).Scan(&queued); err != nil {
			t.Fatal(err)
		}
		if status, _, _ := h.state(); status != "completed" || (queued == 0) != testRun {
			t.Fatalf("test=%v: status %s, %d queued, %q", testRun, status, queued, h.output("error"))
		}
	}
}

func TestLoopApprovalIsDecidedPerItem(t *testing.T) {
	graph := loopGraph("", "parallel")
	graph.Nodes[2] = FlowNode{ID: "faz", Type: NodeApproval, Prompt: "{{item}}?"}
	h := newLoopHarness(t, graph, "um", "dois")
	h.tick(3)
	api := &API{DB: h.pool}
	router := chi.NewRouter()
	router.Post("/flow-runs/{id}/decision", api.decideFlowRun)
	router.Get("/flow-runs/{id}", api.getFlowRun)
	req := httptest.NewRequest(http.MethodGet, "/flow-runs/"+util.UUIDToString(h.run), nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req.WithContext(middleware.SetMemberContext(req.Context(), util.UUIDToString(h.ws), db.Member{})))
	if body := rec.Body.String(); !strings.Contains(body, `"waiting":["faz"]`) && !strings.Contains(body, `"waiting": ["faz"]`) {
		t.Fatalf("the parent run must list the pending approvals of its items: %d %s", rec.Code, body)
	}
	parent := h.run
	for _, child := range h.children() {
		h.run = child
		tr := &testRunHarness{flowHarness: h.flowHarness, router: router}
		if code := tr.action("decision", map[string]any{"approve": true}); code != http.StatusNoContent {
			t.Fatalf("approve: %d", code)
		}
	}
	h.run = parent
	h.tick(6)
	if status, _, _ := h.state(); status != "completed" {
		t.Fatalf("got %s %q", status, h.output("error"))
	}
}
