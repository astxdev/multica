// Tests for the switch, set and wait nodes.
package ext

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func switchGraph() FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "rota", Type: NodeSwitch, Field: "entrada.texto", Value: "xyz\nabc"},
			{ID: "x", Type: NodeSet, Prompt: `{"r": "x"}`},
			{ID: "a", Type: NodeSet, Prompt: `{"r": "a", "texto": "veio {{entrada.texto}}", "lista": "{{entrada.lista}}", "n": 2}`},
			{ID: "outro", Type: NodeSet, Prompt: `{"r": "outro"}`},
			{ID: "junta", Type: NodeJoin},
			{ID: "fim", Type: NodeOutput, Prompt: "{{nos.junta.saida}}"},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "rota"},
			{Source: "rota", Target: "x", Handle: "xyz"}, {Source: "rota", Target: "a", Handle: "abc"}, {Source: "rota", Target: "outro", Handle: "default"},
			{Source: "x", Target: "junta"}, {Source: "a", Target: "junta"}, {Source: "outro", Target: "junta"},
			{Source: "junta", Target: "fim"},
		},
	}
}

func TestSwitchSetAndWaitValidate(t *testing.T) {
	if err := switchGraph().Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		mutate func(*FlowGraph)
		want   string
	}{
		"no case":          {func(g *FlowGraph) { g.Nodes[1].Value = " \n" }, "caso"},
		"repeated case":    {func(g *FlowGraph) { g.Nodes[1].Value = "abc\nabc" }, "repetido"},
		"reserved case":    {func(g *FlowGraph) { g.Nodes[1].Value = "default" }, "default"},
		"unconnected case": {func(g *FlowGraph) { g.Nodes[1].Value = "xyz\nabc\nnovo" }, "saídas"},
		"unknown handle":   {func(g *FlowGraph) { g.Edges[1].Handle = "nada" }, "saída"},
		"invalid json":     {func(g *FlowGraph) { g.Nodes[2].Prompt = `{"r": {{entrada.texto}}}` }, "JSON"},
		"wait without time": {func(g *FlowGraph) {
			g.Nodes[2] = FlowNode{ID: "x", Type: NodeWait, Operator: "minutes"}
		}, "espera"},
		"wait too long": {func(g *FlowGraph) {
			g.Nodes[2] = FlowNode{ID: "x", Type: NodeWait, Operator: "days", Value: "31"}
		}, "30 dias"},
	}
	for name, c := range cases {
		g := switchGraph()
		c.mutate(&g)
		if err := g.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error containing %q, got %v", name, c.want, err)
		}
	}
}

func TestSwitchTakesTheMatchingCaseAndSetKeepsTypes(t *testing.T) {
	h := newParallelHarness(t, switchGraph())
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_run SET input = '{"texto":"abc","lista":[1,2]}' WHERE id = $1`, h.run); err != nil {
		t.Fatal(err)
	}
	h.advance(6)
	status, _, steps := h.state()
	if status != "completed" || steps["a"] != "completed" || steps["x"] != "skipped" || steps["outro"] != "skipped" {
		t.Fatalf("got %s %v %q", status, steps, h.output("error"))
	}
	want := `{"a": {"n": 2, "r": "a", "lista": [1, 2], "texto": "veio abc"}}`
	if got := h.output("output::text"); got != want {
		t.Fatalf("output: %s", got)
	}
}

func TestSwitchFallsBackToTheDefaultCase(t *testing.T) {
	graph := switchGraph()
	graph.Nodes[3].Prompt = `{"r": "a"}`
	h := newParallelHarness(t, graph)
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_run SET input = '{"texto":"zzz"}' WHERE id = $1`, h.run); err != nil {
		t.Fatal(err)
	}
	h.advance(6)
	if _, _, steps := h.state(); steps["outro"] != "completed" || steps["a"] != "skipped" {
		t.Fatalf("got %v %q", steps, h.output("error"))
	}
}

func TestWaitHoldsTheRunUntilItsTime(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{{ID: "inicio", Type: NodeTrigger}, {ID: "pausa", Type: NodeWait, Operator: "hours", Value: "2"}, {ID: "fim", Type: NodeOutput}},
		Edges: []FlowEdge{{Source: "inicio", Target: "pausa"}, {Source: "pausa", Target: "fim"}},
	}
	h := newParallelHarness(t, graph)
	now := time.Now()
	advance := func(at time.Time) string {
		for range 3 {
			e := h.engine()
			e.Now = func() time.Time { return at }
			if err := e.Advance(context.Background(), h.run); err != nil {
				t.Fatal(err)
			}
		}
		status, _, _ := h.state()
		return status
	}
	if got := advance(now); got != "running" {
		t.Fatalf("got %s", got)
	}
	if got := advance(now.Add(time.Hour)); got != "running" {
		t.Fatalf("too early: got %s", got)
	}
	if got := advance(now.Add(3 * time.Hour)); got != "completed" {
		t.Fatalf("got %s", got)
	}
}

func TestCancellingAWaitStopsItAtOnce(t *testing.T) {
	graph := FlowGraph{
		Nodes: []FlowNode{{ID: "inicio", Type: NodeTrigger}, {ID: "pausa", Type: NodeWait, Operator: "days", Value: "1"}, {ID: "fim", Type: NodeOutput}},
		Edges: []FlowEdge{{Source: "inicio", Target: "pausa"}, {Source: "pausa", Target: "fim"}},
	}
	h := newParallelHarness(t, graph)
	h.advance(2)
	h.cancelRun()
	if err := h.sweep(func(context.Context, pgtype.UUID) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, steps := h.state(); steps["pausa"] != "cancelled" {
		t.Fatalf("got %v", steps)
	}
}

func TestNeedsSubIssues(t *testing.T) {
	g := FlowGraph{Nodes: []FlowNode{
		{ID: "posts", Type: NodeAgent},
		{ID: "review", Type: NodeAgent},
		{ID: "publish", Type: NodePublishSocial, Field: " posts "},
		{ID: "check", Type: NodeCondition, Field: "review"},
	}}
	if !g.needsSubIssues("posts") {
		t.Error("posts feeds a publish node: the prompt must ask for sub-issues")
	}
	if g.needsSubIssues("review") {
		t.Error("review is only read by a condition")
	}
}
