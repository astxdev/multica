// Tests for the flow graph and, against a real Postgres, the executor,
// including the restart acceptance criterion of RF-28.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func sampleGraph() FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "resumo", Type: NodeAgent, AgentID: uuid.NewString(), Prompt: "Resuma {{entrada.texto}}"},
			{ID: "longo", Type: NodeCondition, Field: "nos.resumo.saida.palavras", Operator: "greater_than", Value: "100"},
			{ID: "revisar", Type: NodeApproval, Prompt: "Aprovar {{nos.resumo.saida.titulo}}?"},
			{ID: "fim", Type: NodeOutput, Prompt: "{{nos.resumo.saida.titulo}}"},
		},
		Edges: []FlowEdge{
			{Source: "inicio", Target: "resumo"}, {Source: "resumo", Target: "longo"},
			{Source: "longo", Target: "revisar", Handle: "true"}, {Source: "longo", Target: "fim", Handle: "false"},
			{Source: "revisar", Target: "fim"},
		},
	}
}

func TestFlowGraphValidate(t *testing.T) {
	if err := sampleGraph().Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*FlowGraph){
		"sem gatilho":         func(g *FlowGraph) { g.Nodes[0].Type = NodeApproval },
		"sem agente":          func(g *FlowGraph) { g.Nodes[1].AgentID = "" },
		"condição incompleta": func(g *FlowGraph) { g.Edges = append(g.Edges[:3], g.Edges[4:]...) },
		"ciclo":               func(g *FlowGraph) { g.Edges[4].Target = "resumo" },
		"paralelo":            func(g *FlowGraph) { g.Edges = append(g.Edges, FlowEdge{Source: "inicio", Target: "fim"}) },
		"nó solto":            func(g *FlowGraph) { g.Nodes = append(g.Nodes, FlowNode{ID: "solto", Type: NodeOutput}) },
		"id inválido":         func(g *FlowGraph) { g.Nodes[4].ID = "Fim!" },
	}
	for name, mutate := range cases {
		g := sampleGraph()
		mutate(&g)
		if g.Validate() == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestFlowScope(t *testing.T) {
	s := flowScope{"nos": map[string]any{"a": map[string]any{"saida": map[string]any{"titulo": "Oi", "n": float64(7), "itens": []any{"x"}}}}}
	got, err := s.render("{{nos.a.saida.titulo}} / {{ nos.a.saida.itens.0 }} / {{nos.a.saida.n}}")
	if err != nil || got != "Oi / x / 7" {
		t.Fatalf("render: %q, %v", got, err)
	}
	if _, err := s.render("{{nos.a.saida.nada}}"); err == nil {
		t.Fatal("an unresolved path must be an error")
	}
	cases := []struct {
		op, value string
		want      bool
	}{{"equals", "7", true}, {"not_equals", "7", false}, {"greater_than", "5", true}, {"less_than", "5", false}, {"contains", "7", true}}
	for _, c := range cases {
		got, err := s.evaluate(FlowNode{Field: "nos.a.saida.n", Operator: c.op, Value: c.value})
		if err != nil || got != c.want {
			t.Errorf("%s %s: got %v, %v", c.op, c.value, got, err)
		}
	}
}

func TestParseAgentOutput(t *testing.T) {
	for _, in := range []string{`{"titulo":"x"}`, "```json\n{\"titulo\":\"x\"}\n```"} {
		if parseAgentOutput(in)["titulo"] != "x" {
			t.Errorf("did not parse %q", in)
		}
	}
	if parseAgentOutput("texto livre")["texto"] != "texto livre" {
		t.Error("plain text must be exposed as texto")
	}
}

type flowHarness struct {
	t       *testing.T
	pool    *pgxpool.Pool
	ws, run pgtype.UUID
	created []AgentIssue
	outcome TaskOutcome
}

func newFlowHarness(t *testing.T) *flowHarness {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	id := func() pgtype.UUID { return pgtype.UUID{Bytes: uuid.New(), Valid: true} }
	h := &flowHarness{t: t, pool: pool, ws: id(), outcome: TaskOutcome{Status: "running"}}
	flow, version, user := id(), id(), id()
	t.Cleanup(func() {
		for _, table := range []string{"ext_flow", "ext_flow_version", "ext_service", "ext_flow_run", "ext_flow_node_run"} {
			_, _ = pool.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", h.ws)
		}
		pool.Close()
	})
	raw, _ := json.Marshal(sampleGraph())
	if _, err := pool.Exec(ctx, `INSERT INTO ext_flow (id, workspace_id, name, draft, created_by) VALUES ($1, $2, 'teste', '{}', $3)`, flow, h.ws, user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ext_flow_version (id, workspace_id, flow_id, version, graph, created_by) VALUES ($1, $2, $3, 1, $4, $5)`, version, h.ws, flow, raw, user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO ext_flow_run (workspace_id, flow_id, version_id, status, trigger, current_node, input, created_by)
		VALUES ($1, $2, $3, 'running', 'manual', 'inicio', '{"texto":"abc"}', $4) RETURNING id`, h.ws, flow, version, user).Scan(&h.run); err != nil {
		t.Fatal(err)
	}
	return h
}

// engine returns a brand new executor, which is what a server restart produces.
func (h *flowHarness) engine() *FlowEngine {
	return &FlowEngine{
		Pool: h.pool,
		CreateIssue: func(_ context.Context, in AgentIssue) (pgtype.UUID, error) {
			h.created = append(h.created, in)
			return pgtype.UUID{Bytes: uuid.New(), Valid: true}, nil
		},
		TaskOutcome: func(context.Context, pgtype.UUID, pgtype.UUID) (TaskOutcome, error) { return h.outcome, nil },
	}
}

func (h *flowHarness) step(n int) (status, node string) {
	h.t.Helper()
	for range n {
		if err := h.engine().Advance(context.Background(), h.run); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT status, current_node FROM ext_flow_run WHERE id = $1`, h.run).Scan(&status, &node); err != nil {
		h.t.Fatal(err)
	}
	return status, node
}

func TestFlowSurvivesRestartAndFinishes(t *testing.T) {
	h := newFlowHarness(t)
	if status, node := h.step(2); status != "running" || node != "resumo" || len(h.created) != 1 {
		t.Fatalf("after start: %s at %s, %d issues", status, node, len(h.created))
	}
	if !strings.Contains(h.created[0].Description, "Resuma abc") {
		t.Fatalf("input was not mapped: %q", h.created[0].Description)
	}
	// Every step above and below uses a new engine: nothing lives in memory.
	if _, node := h.step(3); node != "resumo" || len(h.created) != 1 {
		t.Fatalf("a running task must not advance or be recreated: %s, %d issues", node, len(h.created))
	}
	h.outcome = TaskOutcome{Status: "completed", Output: `{"titulo":"Relatório","palavras":50}`}
	status, _ := h.step(3)
	if status != "completed" {
		t.Fatalf("short output must skip approval and finish, got %s", status)
	}
	var out string
	if err := h.pool.QueryRow(context.Background(), `SELECT output->>'texto' FROM ext_flow_run WHERE id = $1`, h.run).Scan(&out); err != nil || out != "Relatório" {
		t.Fatalf("run output: %q, %v", out, err)
	}
}

func TestFlowPausesForApproval(t *testing.T) {
	h := newFlowHarness(t)
	h.step(2)
	h.outcome = TaskOutcome{Status: "completed", Output: `{"titulo":"Relatório","palavras":500}`}
	if status, node := h.step(3); status != "waiting_approval" || node != "revisar" {
		t.Fatalf("expected a pause at revisar, got %s at %s", status, node)
	}
	ctx := context.Background()
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'completed' WHERE run_id = $1 AND node_id = 'revisar'`, h.run); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_run SET status = 'running' WHERE id = $1`, h.run); err != nil {
		t.Fatal(err)
	}
	if status, _ := h.step(2); status != "completed" {
		t.Fatalf("expected completion after approval, got %s", status)
	}
}

func TestFlowFailsWithTheTaskError(t *testing.T) {
	h := newFlowHarness(t)
	h.step(2)
	h.outcome = TaskOutcome{Status: "failed", Error: "provider exploded"}
	if status, _ := h.step(1); status != "failed" {
		t.Fatalf("expected failure, got %s", status)
	}
}

// seedTask gives the run's agent step an issue with one task in the given status.
func (h *flowHarness) seedTask(issue pgtype.UUID, status string) pgtype.UUID {
	h.t.Helper()
	ctx := context.Background()
	task := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		h.t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO agent_task_queue (id, agent_id, runtime_id, issue_id, status) VALUES ($1, $2, $3, $4, $5)`, task, uuid.New(), uuid.New(), issue, status); err != nil {
		h.t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() {
		pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
		if err == nil {
			_, _ = pool.Exec(ctx, `DELETE FROM agent_task_queue WHERE id = $1`, task)
			pool.Close()
		}
	})
	return task
}

func (h *flowHarness) stepIssue() pgtype.UUID {
	h.t.Helper()
	var issue pgtype.UUID
	if err := h.pool.QueryRow(context.Background(), `SELECT issue_id FROM ext_flow_node_run WHERE run_id = $1 AND node_id = 'resumo'`, h.run).Scan(&issue); err != nil {
		h.t.Fatal(err)
	}
	return issue
}

func (h *flowHarness) cancelRun() {
	h.t.Helper()
	if _, err := h.pool.Exec(context.Background(), `UPDATE ext_flow_run SET status = 'cancelled', completed_at = now() WHERE id = $1`, h.run); err != nil {
		h.t.Fatal(err)
	}
}

func (h *flowHarness) sweep(cancel func(context.Context, pgtype.UUID) error) error {
	e := h.engine()
	e.CancelTask = cancel
	return e.stopCancelledRun(context.Background(), h.run)
}

func TestFlowCancelStopsTheAgentTask(t *testing.T) {
	h := newFlowHarness(t)
	h.step(2)
	issue := h.stepIssue()
	running, done := h.seedTask(issue, "running"), h.seedTask(issue, "completed")
	var got []pgtype.UUID
	cancel := func(_ context.Context, id pgtype.UUID) error { got = append(got, id); return nil }

	if err := h.sweep(cancel); err != nil || len(got) != 0 {
		t.Fatalf("a run that was not cancelled must be left alone: %v, %v", got, err)
	}
	h.cancelRun()
	if err := h.sweep(cancel); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != running || got[0] == done {
		t.Fatalf("want only the running task cancelled, got %v", got)
	}
	// The step is settled, so a task someone starts on the issue later is theirs.
	h.seedTask(issue, "queued")
	if err := h.sweep(cancel); err != nil || len(got) != 1 {
		t.Fatalf("a settled step must not be swept again: %v, %v", got, err)
	}
}

func TestFlowCancelIsRetriedWhenTheTaskCannotBeStopped(t *testing.T) {
	h := newFlowHarness(t)
	h.step(2)
	h.seedTask(h.stepIssue(), "running")
	h.cancelRun()
	if err := h.sweep(func(context.Context, pgtype.UUID) error { return errors.New("db down") }); err == nil {
		t.Fatal("expected the failure to be reported")
	}
	calls := 0
	if err := h.sweep(func(context.Context, pgtype.UUID) error { calls++; return nil }); err != nil || calls != 1 {
		t.Fatalf("expected a second attempt, got %d calls, %v", calls, err)
	}
}

func TestFlowCancelWaitsForAnIssueStillBeingCreated(t *testing.T) {
	h := newFlowHarness(t)
	h.step(2)
	issue := h.stepIssue()
	ctx := context.Background()
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_node_run SET issue_id = NULL WHERE run_id = $1 AND node_id = 'resumo'`, h.run); err != nil {
		t.Fatal(err)
	}
	h.cancelRun()
	calls := 0
	cancel := func(context.Context, pgtype.UUID) error { calls++; return nil }
	if err := h.sweep(cancel); err != nil || calls != 0 {
		t.Fatalf("nothing to stop yet: %d calls, %v", calls, err)
	}
	// The executor links the issue after the cancellation landed.
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_node_run SET issue_id = $2 WHERE run_id = $1 AND node_id = 'resumo'`, h.run, issue); err != nil {
		t.Fatal(err)
	}
	h.seedTask(issue, "queued")
	if err := h.sweep(cancel); err != nil || calls != 1 {
		t.Fatalf("the late task must be stopped: %d calls, %v", calls, err)
	}
}

// commentGraph is a flow whose second step comments on the sub-issues of the first.
func commentGraph() FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "resumo", Type: NodeAgent, AgentID: uuid.NewString(), Prompt: "Planeje"},
			{ID: "agendar", Type: NodeCommentChildren, Field: "resumo", AgentID: uuid.NewString(), Prompt: "agende esse artigo"},
			{ID: "fim", Type: NodeOutput},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "resumo"}, {Source: "resumo", Target: "agendar"}, {Source: "agendar", Target: "fim"}},
	}
}

func TestCommentChildrenValidate(t *testing.T) {
	if err := commentGraph().Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*FlowGraph){
		"sem origem":         func(g *FlowGraph) { g.Nodes[2].Field = "" },
		"origem não agente":  func(g *FlowGraph) { g.Nodes[2].Field = "inicio" },
		"origem inexistente": func(g *FlowGraph) { g.Nodes[2].Field = "nada" },
		"sem agente":         func(g *FlowGraph) { g.Nodes[2].AgentID = "" },
		"sem texto":          func(g *FlowGraph) { g.Nodes[2].Prompt = " " },
	}
	for name, mutate := range cases {
		g := commentGraph()
		mutate(&g)
		if g.Validate() == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

// seedRows inserts rows that reference a workspace that does not exist, which
// the foreign keys would refuse, and removes them when the test ends.
func (h *flowHarness) seedRows(sql string, args ...any) {
	h.t.Helper()
	ctx := context.Background()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		h.t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		h.t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		h.t.Fatal(err)
	}
}

func TestCommentChildrenWaitsThenCommentsOnceEach(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	graph := commentGraph()
	agent := uuid.New()
	graph.Nodes[2].AgentID = agent.String()
	raw, _ := json.Marshal(graph)
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_version SET graph = $2 WHERE workspace_id = $1`, h.ws, raw); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.pool.Exec(ctx, `DELETE FROM issue WHERE workspace_id = $1`, h.ws)
		_, _ = h.pool.Exec(ctx, `DELETE FROM agent WHERE id = $1`, agent)
	})
	h.seedRows(`INSERT INTO agent (id, workspace_id, name, runtime_mode) VALUES ($1, $2, 'SEO Writer', 'local')`, agent, h.ws)

	var comments []IssueComment
	h.outcome = TaskOutcome{Status: "completed", Output: `{"ok":true}`}
	engine := func() *FlowEngine {
		e := h.engine()
		e.CommentOnIssue = func(_ context.Context, in IssueComment) error {
			comments = append(comments, in)
			return nil
		}
		return e
	}
	advance := func(n int) {
		t.Helper()
		for range n {
			if err := engine().Advance(ctx, h.run); err != nil {
				t.Fatal(err)
			}
		}
	}
	current := func() string {
		var node string
		if err := h.pool.QueryRow(ctx, `SELECT current_node FROM ext_flow_run WHERE id = $1`, h.run).Scan(&node); err != nil {
			t.Fatal(err)
		}
		return node
	}

	advance(4) // trigger, start the agent, agent completes, reach the comment node
	if got := current(); got != "agendar" {
		t.Fatalf("expected to reach agendar, at %q", got)
	}
	parent := h.stepIssue()
	number := 1000 // the step's own issue took a low number; sub-issues need distinct ones
	child := func(status string) pgtype.UUID {
		id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
		number++
		h.seedRows(`INSERT INTO issue (id, workspace_id, title, status, creator_type, creator_id, parent_issue_id, number) VALUES ($1, $2, 'artigo', $3, 'member', $4, $5, $6)`, id, h.ws, status, uuid.New(), parent, number)
		return id
	}

	// No sub-issues at all is a configuration mistake, not something to wait for.
	advance(1)
	var status string
	if err := h.pool.QueryRow(ctx, `SELECT status FROM ext_flow_run WHERE id = $1`, h.run).Scan(&status); err != nil || status != "failed" {
		t.Fatalf("expected the run to fail without sub-issues, got %q, %v", status, err)
	}
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_run SET status = 'running', error = '' WHERE id = $1`, h.run); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'running', error = '' WHERE run_id = $1 AND node_id = 'agendar'`, h.run); err != nil {
		t.Fatal(err)
	}

	doneA, open, cancelled := child("in_review_internal"), child("in_progress"), child("cancelled")
	advance(3)
	if len(comments) != 0 || current() != "agendar" {
		t.Fatalf("must wait while a sub-issue is open: %d comments at %q", len(comments), current())
	}
	if _, err := h.pool.Exec(ctx, `UPDATE issue SET status = 'in_review_internal' WHERE id = $1`, open); err != nil {
		t.Fatal(err)
	}
	advance(2)
	if len(comments) != 2 {
		t.Fatalf("expected one comment per finished sub-issue (the cancelled one is skipped), got %d", len(comments))
	}
	got := map[pgtype.UUID]bool{}
	for _, c := range comments {
		got[c.IssueID] = true
		if c.AgentID != (pgtype.UUID{Bytes: agent, Valid: true}) || !strings.Contains(c.Content, "[@SEO Writer](mention://agent/"+agent.String()+") agende esse artigo") || !strings.Contains(c.Content, c.Marker) {
			t.Fatalf("unexpected comment: %+v", c)
		}
	}
	if !got[doneA] || !got[open] || got[cancelled] {
		t.Fatalf("commented on the wrong issues: %v", got)
	}
	if current() != "fim" && current() != "" {
		t.Fatalf("expected the flow to move on, at %q", current())
	}
	advance(3)
	if len(comments) != 2 {
		t.Fatalf("a finished node must not comment again, got %d", len(comments))
	}
}
